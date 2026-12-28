package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/format"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sivchari/go-quint"
)

func writeScaffold(dir string, spec *quint.Spec, module quint.Module) error {
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, file := range files {
		if !file.IsDir() && strings.HasSuffix(file.Name(), ".go") {
			return fmt.Errorf("quintetto init requires a directory without Go sources: %s", file.Name())
		}
	}
	if err := spec.TypeCheck(); err != nil {
		return err
	}
	data, err := scaffold(module)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "quintetto_"+strings.ToLower(module.Name)+".go")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(data)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}

func scaffold(module quint.Module) ([]byte, error) {
	pkg := strings.ToLower(module.Name)
	if !token.IsIdentifier(pkg) || pkg == "_" {
		return nil, fmt.Errorf("module %q cannot be a Go package name", module.Name)
	}
	receiver, err := exported(module.Name)
	if err != nil {
		return nil, err
	}
	var fields, methods bytes.Buffer
	names := make(map[string]string)
	var hasInit, hasStep bool
	for _, decl := range module.Declarations {
		if decl.Kind == "var" && decl.Name == resultVariable {
			continue
		}
		if decl.Kind != "var" && (decl.Kind != "def" || decl.Qualifier != "action") {
			continue
		}
		var expr struct {
			Kind   string
			Opcode string
			Params []struct {
				Name           string
				TypeAnnotation json.RawMessage
			}
		}
		if len(decl.Expr) > 0 {
			if err := json.Unmarshal(decl.Expr, &expr); err != nil {
				return nil, fmt.Errorf("declaration %q: %w", decl.Name, err)
			}
		}
		if decl.Qualifier == "action" {
			hasInit = hasInit || decl.Name == "init"
			hasStep = hasStep || decl.Name == "step"
		}
		if decl.Name == "step" && expr.Opcode == "actionAny" {
			continue
		}
		name, err := exported(decl.Name)
		if err != nil {
			return nil, err
		}
		if previous, exists := names[name]; exists {
			return nil, fmt.Errorf("declarations %q and %q both map to %s", previous, decl.Name, name)
		}
		names[name] = decl.Name
		if decl.Kind == "var" {
			typ, err := scaffoldType(decl.TypeAnnotation)
			if err != nil {
				return nil, fmt.Errorf("variable %q: %w", decl.Name, err)
			}
			fmt.Fprintf(&fields, "%s %s\n", name, typ)
			continue
		}
		if decl.Name == "init" && len(expr.Params) != 0 {
			return nil, fmt.Errorf("action %q must take no parameters", decl.Name)
		}
		parameters := make([]string, 0, len(expr.Params))
		parameterNames := make([]string, 0, len(expr.Params))
		for _, param := range expr.Params {
			if !token.IsIdentifier(param.Name) || param.Name == "_" || param.Name == "panic" {
				return nil, fmt.Errorf("action %q: unsupported Go parameter name %q", decl.Name, param.Name)
			}
			typ, err := scaffoldType(param.TypeAnnotation)
			if err != nil {
				return nil, fmt.Errorf("action %q parameter %q: %w", decl.Name, param.Name, err)
			}
			parameters = append(parameters, param.Name+" "+typ)
			parameterNames = append(parameterNames, param.Name)
		}
		self := "state"
		for slices.Contains(parameterNames, self) {
			self += "_"
		}
		fmt.Fprintf(&methods, "func (%s *%s) %s(%s) {\n\tpanic(%q)\n}\n\n",
			self, receiver, name, strings.Join(parameters, ", "), "implement Quint action "+decl.Name)
	}
	if !hasInit || !hasStep {
		return nil, fmt.Errorf("module %q must declare actions init and step", module.Name)
	}
	return format.Source(fmt.Appendf(nil,
		"// Implement the generated method bodies to match the Quint specification.\npackage %s\n\ntype %s struct {\n%s}\n\n%s",
		pkg, receiver, fields.String(), methods.String()))
}

type quintType struct {
	Kind   string
	Elem   *quintType
	Arg    *quintType
	Res    *quintType
	Fields struct {
		Fields []struct {
			FieldName string
			FieldType *quintType
		}
		Other struct{ Kind string }
	}
}

func scaffoldType(annotation json.RawMessage) (string, error) {
	var typ *quintType
	if len(annotation) > 0 {
		if err := json.Unmarshal(annotation, &typ); err != nil {
			return "", err
		}
	}
	return goType(typ)
}

func goType(typ *quintType) (string, error) {
	if typ == nil {
		return "", fmt.Errorf("missing Quint type annotation")
	}
	switch typ.Kind {
	case "int", "bool":
		return typ.Kind, nil
	case "str":
		return "string", nil
	case "list", "set":
		elem, err := goType(typ.Elem)
		return "[]" + elem, err
	case "fun":
		key, err := goType(typ.Arg)
		if err != nil {
			return "", err
		}
		value, err := goType(typ.Res)
		if err != nil {
			return "", err
		}
		switch key {
		case "int", "bool", "string":
			return "map[" + key + "]" + value, nil
		default:
			return "", fmt.Errorf("unsupported scaffold map key %s", key)
		}
	case "rec":
		if typ.Fields.Other.Kind != "empty" {
			return "", fmt.Errorf("cannot scaffold a record with an open row")
		}
		var fields []string
		seen := make(map[string]bool)
		for _, field := range typ.Fields.Fields {
			name, err := exported(field.FieldName)
			if err != nil {
				return "", err
			}
			if seen[name] {
				return "", fmt.Errorf("ambiguous Go record field %s", name)
			}
			seen[name] = true
			value, err := goType(field.FieldType)
			if err != nil {
				return "", err
			}
			fields = append(fields, name+" "+value)
		}
		return "struct { " + strings.Join(fields, "; ") + " }", nil
	default:
		return "", fmt.Errorf("unsupported scaffold type %q", typ.Kind)
	}
}
