package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/scanner"

	"github.com/sivchari/go-quint"
)

// loadSources supplies only the files reachable through Quint's from clause.
// Quint resolves names and validates imports after we supply the file contents.
func loadSources(dir, entry string) (map[string]string, []string, error) {
	files := make(map[string]string)
	var entryModules []string
	var visit func(string) error
	visit = func(name string) error {
		if _, seen := files[name]; seen {
			return nil
		}
		source, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			return err
		}
		files[name] = string(source)
		modules, imports := sourceDirectives(string(source))
		if name == entry {
			entryModules = modules
		}
		for _, imported := range imports {
			filename := filepath.Join(filepath.Dir(filepath.FromSlash(name)), filepath.FromSlash(imported+".qnt"))
			if err := visit(filepath.ToSlash(filename)); err != nil {
				return fmt.Errorf("%s imports %s: %w", name, imported, err)
			}
		}
		return nil
	}
	if err := visit(entry); err != nil {
		return nil, nil, err
	}
	return files, entryModules, nil
}

func sourceDirectives(source string) (modules, imports []string) {
	var scan scanner.Scanner
	scan.Init(strings.NewReader(source))
	scan.Mode = scanner.ScanIdents | scanner.ScanStrings | scanner.ScanComments | scanner.SkipComments
	scan.Error = func(*scanner.Scanner, string) {} // Quint reports source syntax errors.
	var previous string
	for tok := scan.Scan(); tok != scanner.EOF; tok = scan.Scan() {
		text := scan.TokenText()
		switch {
		case previous == "module" && tok == scanner.Ident:
			modules = append(modules, text)
		case previous == "from" && tok == scanner.String:
			if filename, err := strconv.Unquote(text); err == nil {
				imports = append(imports, filename)
			}
		}
		previous = text
	}
	return modules, imports
}

func entryModule(spec *quint.Spec, entry, main string, names []string) (quint.Module, error) {
	if main == "" {
		if len(names) == 1 {
			main = names[0]
		} else {
			main = strings.TrimSuffix(entry, ".qnt")
		}
	}
	if slices.Contains(names, main) {
		for _, module := range spec.Modules {
			if module.Name == main {
				return module, nil
			}
		}
	}
	return quint.Module{}, fmt.Errorf("entry module %q not found in %s (available: %s); use --main", main, entry, strings.Join(names, ", "))
}
