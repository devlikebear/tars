package agentruntimetest_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devlikebear/tars/internal/agentruntime/agentruntimetest"
)

func TestAllowAllSessionsAllows(t *testing.T) {
	if err := agentruntimetest.AllowAllSessions(t)(nil, "any"); err != nil {
		t.Fatal(err)
	}
}

// TestEveryRuntimeOutsideTestsIsKnown lists every place outside tests that
// makes a runtime, with its session check. A new place must be added here
// with a reason. Only the server's runs in sessions people use.
func TestEveryRuntimeOutsideTestsIsKnown(t *testing.T) {
	want := map[string]string{
		"internal/tarsserver/main_serve_api.go": "checkSessionTurn",
		// Allows every session: each scenario makes its own in a temporary
		// folder, and none has a focus task.
		"internal/agentharness/evalpack/native_executor.go": "its own function",
	}
	got := map[string]string{}
	root := filepath.Join("..", "..", "..")
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if name := entry.Name(); path != root && (strings.HasPrefix(name, ".") || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		for _, imported := range file.Imports {
			if strings.HasSuffix(imported.Path.Value, `/agentruntimetest"`) {
				t.Errorf("%s is not a test and imports the test helper", relative)
			}
		}
		ast.Inspect(file, func(node ast.Node) bool {
			if literal, ok := node.(*ast.CompositeLit); ok && nameOf(literal.Type) == "RuntimeOptions" {
				got[relative] += checkIn(literal)
			}
			// Options built some other way would not be seen above.
			if call, ok := node.(*ast.CallExpr); ok && nameOf(call.Fun) == "NewRuntime" && len(call.Args) == 1 {
				if selector, ok := call.Fun.(*ast.SelectorExpr); ok && nameOf(selector.X) == "agentruntime" {
					if _, ok := call.Args[0].(*ast.CompositeLit); !ok {
						t.Errorf("%s makes a runtime from options this test cannot read", relative)
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(got, want) {
		t.Fatalf("runtimes outside tests = %v, want %v", got, want)
	}
}

// nameOf is the last part of a name such as agentruntime.RuntimeOptions.
func nameOf(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return e.Sel.Name
	}
	return ""
}

func checkIn(options *ast.CompositeLit) string {
	for _, element := range options.Elts {
		field, ok := element.(*ast.KeyValueExpr)
		if !ok || nameOf(field.Key) != "CheckSession" {
			continue
		}
		if _, ok := field.Value.(*ast.FuncLit); ok {
			return "its own function"
		}
		return nameOf(field.Value)
	}
	return "none"
}
