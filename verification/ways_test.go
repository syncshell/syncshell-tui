// Copyright (C) 2026 The Syncshell Authors.
// SPDX-License-Identifier: MPL-2.0

package verification

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// offered is what the TUI can do, read from its source.
type offered struct {
	ways   map[string][]place  // "menu actionLogs", "key updateItems p", "click clickRow"
	labels map[string][]string // of the menu entries of an action
	calls  map[string]bool     // everything the TUI can ask of Syncthing
	bodies map[string]place    // of the functions
}

// place is code that runs when somebody goes that way.
type place struct {
	file        string
	first, last int
}

func readOffered(t *testing.T) offered {
	t.Helper()
	paths, err := filepath.Glob("../internal/tui/*.go")
	if err != nil {
		t.Fatal(err)
	}
	paths = append(paths, "../internal/conflicts/conflicts.go", "../internal/localfiles/localfiles.go") // parts of Client
	found := offered{ways: map[string][]place{}, labels: map[string][]string{}, calls: map[string]bool{}, bodies: map[string]place{}}
	files := token.NewFileSet()
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(files, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		at := func(body []ast.Stmt) place {
			return place{filepath.Base(path), files.Position(body[0].Pos()).Line, files.Position(body[len(body)-1].End()).Line}
		}
		ast.Inspect(file, func(node ast.Node) bool {
			if entry, ok := node.(*ast.CompositeLit); ok {
				found.addLabel(entry)
			}
			return true
		})
		for _, declaration := range file.Decls {
			switch declaration := declaration.(type) {
			case *ast.GenDecl:
				for _, spec := range declaration.Specs {
					if spec, ok := spec.(*ast.TypeSpec); ok && (spec.Name.Name == "Client" || spec.Name.Name == "Instance") {
						found.addCalls(spec)
					}
				}
			case *ast.FuncDecl:
				if len(declaration.Body.List) > 0 {
					found.addFunction(declaration, at)
				}
			}
		}
	}
	return found
}

func (o offered) addCalls(spec *ast.TypeSpec) {
	for _, method := range spec.Type.(*ast.InterfaceType).Methods.List {
		for _, name := range method.Names {
			o.calls[name.Name] = true
		}
	}
}

func (o offered) addFunction(function *ast.FuncDecl, at func([]ast.Stmt) place) {
	name := functionName(function)
	o.bodies[name] = at(function.Body.List)
	message := messageOf(function)
	if message == "MouseClickMsg" || strings.HasPrefix(function.Name.Name, "click") {
		o.ways["click "+name] = []place{o.bodies[name]}
	}
	takesKeys := message == "KeyPressMsg" || strings.HasSuffix(name, "Key")
	ast.Inspect(function.Body, func(node ast.Node) bool {
		switch node := node.(type) {
		case *ast.CaseClause:
			for _, value := range node.List {
				if len(node.Body) == 0 {
					continue
				}
				if key, ok := text(value); ok && takesKeys {
					o.ways["key "+name+" "+key] = append(o.ways["key "+name+" "+key], at(node.Body))
				}
				if action, ok := value.(*ast.Ident); ok && strings.HasPrefix(action.Name, "action") && strings.HasPrefix(name, "dispatch") {
					o.ways["menu "+action.Name] = append(o.ways["menu "+action.Name], at(node.Body))
				}
			}
		case *ast.IfStmt:
			ast.Inspect(node.Cond, func(part ast.Node) bool {
				compared, ok := part.(*ast.BinaryExpr)
				if !ok || !takesKeys {
					return true
				}
				if key, ok := text(compared.Y); ok && compared.Op == token.EQL {
					o.ways["key "+name+" "+key] = append(o.ways["key "+name+" "+key], at(node.Body.List))
				} else if ok && compared.Op == token.NEQ { // the key is what goes on behind
					o.ways["key "+name+" "+key] = append(o.ways["key "+name+" "+key], at(function.Body.List[len(function.Body.List)-1:]))
				}
				return true
			})
		}
		return true
	})
}

// addLabel notes the fixed first part of a menu entry's label.
func (o offered) addLabel(entry *ast.CompositeLit) {
	var label, action string
	for _, element := range entry.Elts {
		field, ok := element.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		name, _ := field.Key.(*ast.Ident)
		value := field.Value
		for name != nil && name.Name == "label" {
			sum, ok := value.(*ast.BinaryExpr)
			if !ok {
				label, _ = text(value)
				break
			}
			value = sum.X
		}
		if ident, ok := value.(*ast.Ident); ok && name != nil && name.Name == "kind" {
			action = ident.Name
		}
	}
	if label != "" && strings.HasPrefix(action, "action") {
		o.labels[action] = append(o.labels[action], label)
	}
}

func text(node ast.Expr) (string, bool) {
	literal, ok := node.(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING {
		return "", false
	}
	value, err := strconv.Unquote(literal.Value)
	return value, err == nil && value != ""
}

// messageOf names the Bubble Tea message that the function takes.
func messageOf(function *ast.FuncDecl) string {
	for _, field := range function.Type.Params.List {
		if message, ok := field.Type.(*ast.SelectorExpr); ok && strings.HasSuffix(message.Sel.Name, "Msg") {
			return message.Sel.Name
		}
	}
	return ""
}
