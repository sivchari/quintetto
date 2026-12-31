package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

type fieldBinding struct {
	Name     string
	Field    string
	Receiver string
	Path     string
	Label    string
	Type     string
	Compare  string
	Children []fieldBinding
}

func collectFieldImports(plan *replayPlan, field fieldBinding) {
	switch field.Compare {
	case "set":
		plan.UsesSet = true
	case "mapSet":
		plan.UsesSet, plan.UsesMaps, plan.UsesSlices = true, true, true
	case "slice":
		plan.UsesSlices = true
	case "stringMap", "intMap":
		plan.UsesMaps = true
	}
	if field.Type == "" && len(field.Children) == 0 {
		plan.Compound = true
	}
	for _, child := range field.Children {
		collectFieldImports(plan, child)
	}
}

func (b receiverBindings) bindField(field fieldBinding, expr ast.Expr, value json.RawMessage) fieldBinding {
	if id, ok := expr.(*ast.Ident); ok && b.scalar(id.Name) {
		field.Type = id.Name
		return field
	}
	if bytes.HasPrefix(value, []byte("[")) {
		field.Type = b.scalarSlice(expr)
		if field.Type != "" {
			field.Compare = "slice"
		}
		return field
	}
	if !bytes.HasPrefix(value, []byte("{")) {
		return field
	}
	var record map[string]json.RawMessage
	if err := json.Unmarshal(value, &record); err != nil {
		return field
	}
	if _, ok := record["#set"]; ok && len(record) == 1 {
		field.Type, field.Compare = b.setBinding(expr)
		return field
	}
	if _, ok := record["#map"]; ok && len(record) == 1 {
		field.Type, field.Compare = b.mapBinding(expr)
		return field
	}
	if _, ok := record["#tup"]; ok && len(record) == 1 {
		field.Type = b.scalarSlice(expr)
		if field.Type != "" {
			field.Compare = "slice"
		}
		return field
	}
	recordType, ok := b.resolve(expr).(*ast.StructType)
	if !ok {
		return field
	}
	children := make([]fieldBinding, 0, len(record))
	fields := make(map[string]bool, len(record))
	for _, name := range slices.Sorted(maps.Keys(record)) {
		goName, childExpr := recordField(recordType, name)
		if goName == "" || fields[goName] {
			return field
		}
		fields[goName] = true
		child := fieldBinding{
			Name:     name,
			Field:    goName,
			Receiver: field.Receiver,
			Path:     field.Path + "." + goName,
			Label:    field.Label + ": record field " + name,
		}
		children = append(children, b.bindField(child, childExpr, record[name]))
	}
	if slices.ContainsFunc(children, func(child fieldBinding) bool {
		return child.Type != "" || len(child.Children) > 0
	}) {
		field.Children = children
	}
	return field
}

func (b receiverBindings) setBinding(expr ast.Expr) (string, string) {
	var elem ast.Expr
	comparison := "set"
	switch typ := b.resolve(expr).(type) {
	case *ast.ArrayType:
		if typ.Len != nil {
			return "", ""
		}
		elem = typ.Elt
	case *ast.MapType:
		value, ok := typ.Value.(*ast.StructType)
		if !ok || len(value.Fields.List) != 0 {
			return "", ""
		}
		elem, comparison = typ.Key, "mapSet"
	default:
		return "", ""
	}
	id, ok := elem.(*ast.Ident)
	if !ok || scalarSliceElement(b, id) == "" {
		return "", ""
	}
	return "quintetto.Set[" + id.Name + "]", comparison
}

func (b receiverBindings) scalarSlice(expr ast.Expr) string {
	typ, ok := b.resolve(expr).(*ast.ArrayType)
	if !ok || typ.Len != nil {
		return ""
	}
	id, ok := typ.Elt.(*ast.Ident)
	if !ok {
		return ""
	}
	if elem := scalarSliceElement(b, id); elem != "" {
		return "[]" + elem
	}
	return ""
}

func scalarSliceElement(b receiverBindings, id *ast.Ident) string {
	if !b.scalar(id.Name) {
		return ""
	}
	// JSON v2 treats byte slices as binary values. Keep the original decoder
	// for these bindings, which expect a sequence of Quint integers.
	if underlying := b.resolve(id).(*ast.Ident).Name; underlying == "byte" || underlying == "uint8" {
		return ""
	}
	return id.Name
}

func (b receiverBindings) mapBinding(expr ast.Expr) (string, string) {
	typ, ok := b.resolve(expr).(*ast.MapType)
	if !ok {
		return "", ""
	}
	key, keyOK := typ.Key.(*ast.Ident)
	value, valueOK := typ.Value.(*ast.Ident)
	if !keyOK || !valueOK || !b.scalar(value.Name) || b.types[key.Name] != nil {
		return "", ""
	}
	goType := "map[" + key.Name + "]" + value.Name
	switch key.Name {
	case "string":
		return goType, "stringMap"
	case "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64", "uintptr", "byte", "rune":
		return goType, "intMap"
	default:
		return "", ""
	}
}

func recordField(typ *ast.StructType, name string) (string, ast.Expr) {
	var fieldName string
	var expr ast.Expr
	for _, field := range typ.Fields.List {
		if len(field.Names) == 0 {
			return "", nil // Promoted fields are handled by the existing decoder.
		}
		tag := ""
		if field.Tag != nil {
			raw, err := strconv.Unquote(field.Tag.Value)
			if err != nil {
				return "", nil
			}
			tag, _, _ = strings.Cut(reflect.StructTag(raw).Get("json"), ",")
		}
		for _, id := range field.Names {
			if !id.IsExported() || tag == "-" {
				continue
			}
			if (tag != "" && tag == name) || (tag == "" && strings.EqualFold(id.Name, name)) {
				if fieldName != "" {
					return "", nil
				}
				fieldName, expr = id.Name, field.Type
			}
		}
	}
	return fieldName, expr
}

func fixtureField(field fieldBinding, value json.RawMessage) (json.RawMessage, error) {
	if len(field.Children) == 0 && (field.Compare == "" || field.Compare == "slice") {
		return fixtureValue(value)
	}
	var record map[string]json.RawMessage
	if err := json.Unmarshal(value, &record); err != nil {
		return nil, err
	}
	switch field.Compare {
	case "set", "mapSet":
		items, ok := record["#set"]
		if !ok || len(record) != 1 {
			return nil, fmt.Errorf("expected a Quint set")
		}
		return fixtureSet(items)
	case "stringMap", "intMap":
		pairs, ok := record["#map"]
		if !ok || len(record) != 1 {
			return nil, fmt.Errorf("expected a Quint map")
		}
		return fixtureMapObject(pairs, field.Compare == "intMap")
	}
	for _, child := range field.Children {
		entry, err := fixtureField(child, record[child.Name])
		if err != nil {
			return nil, fmt.Errorf("record field %q: %w", child.Name, err)
		}
		record[child.Name] = entry
	}
	return json.Marshal(record)
}
