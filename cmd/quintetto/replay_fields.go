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
	Name      string
	Field     string
	Receiver  string
	Path      string
	Label     string
	Type      string
	SetMethod string
	Children  []fieldBinding
}

func (field fieldBinding) Raw() bool {
	return field.Type == "" && len(field.Children) == 0
}

func (field fieldBinding) usesSet() bool {
	return field.SetMethod != "" || len(field.Children) > 0
}

func (field fieldBinding) needsDecoder() bool {
	return field.Raw() || slices.ContainsFunc(field.Children, fieldBinding.needsDecoder)
}

func (b receiverBindings) bindField(field fieldBinding, expr ast.Expr, value json.RawMessage) fieldBinding {
	if id, ok := expr.(*ast.Ident); ok && b.scalar(id.Name) {
		field.Type = id.Name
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
		field.Type, field.SetMethod = b.setBinding(expr)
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
	if slices.ContainsFunc(children, fieldBinding.usesSet) {
		field.Children = children
	}
	return field
}

func (b receiverBindings) setBinding(expr ast.Expr) (string, string) {
	var elem ast.Expr
	method := "Equal"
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
		elem, method = typ.Key, "EqualMap"
	default:
		return "", ""
	}
	id, ok := elem.(*ast.Ident)
	if !ok || !b.scalar(id.Name) {
		return "", ""
	}
	// JSON v2 treats byte slices as binary values. Keep the original decoder
	// for these bindings, which expect a sequence of Quint integers.
	if underlying := b.resolve(id).(*ast.Ident).Name; underlying == "byte" || underlying == "uint8" {
		return "", ""
	}
	return "quintetto.Set[" + id.Name + "]", method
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

func (field fieldBinding) fixture(value json.RawMessage) (json.RawMessage, error) {
	if !field.usesSet() {
		return fixtureValue(value)
	}
	var record map[string]json.RawMessage
	if err := json.Unmarshal(value, &record); err != nil {
		return nil, err
	}
	if field.SetMethod != "" {
		items, ok := record["#set"]
		if !ok || len(record) != 1 {
			return nil, fmt.Errorf("expected a Quint set")
		}
		return fixtureSet(items)
	}
	for _, child := range field.Children {
		entry, err := child.fixture(record[child.Name])
		if err != nil {
			return nil, fmt.Errorf("record field %q: %w", child.Name, err)
		}
		record[child.Name] = entry
	}
	return json.Marshal(record)
}
