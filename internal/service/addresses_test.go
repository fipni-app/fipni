package service

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// Windows is given the address of a thing as a number. Go keeps the thing where it is only
// when that number is made between the brackets of the call. One that is made before, and put
// in a variable, may lead to where the thing was. Nothing else says so: the program builds,
// go vet is content, and it goes wrong once in a while. So this reads the source, on every
// system.
func TestAddressesAreMadeInTheCall(t *testing.T) {
	names, err := filepath.Glob("*_windows.go")
	if err != nil || len(names) < 3 {
		t.Fatalf("the source of what only Windows has: %q, %v", names, err)
	}
	files, made := token.NewFileSet(), 0
	for _, name := range append(names, "windows.go") {
		file, err := parser.ParseFile(files, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		inCall := map[ast.Expr]bool{}
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				// The one that does it for the others. What it makes a number of is Windows' own.
				if n.Name.Name == "call" {
					return false
				}
			case *ast.CallExpr:
				if number, isAddress := addressOf(n); isAddress {
					if made++; !inCall[number] {
						t.Errorf("%s: this address is made outside of the call that it is for", files.Position(n.Pos()))
					}
					return true
				}
				for _, arg := range n.Args {
					inCall[arg] = true
				}
			}
			return true
		})
	}
	if made < 20 {
		t.Errorf("only %d addresses were found, so this test looks for the wrong thing", made)
	}
}

// addressOf says whether a call is uintptr(unsafe.Pointer(...)).
func addressOf(call *ast.CallExpr) (ast.Expr, bool) {
	name, ok := call.Fun.(*ast.Ident)
	if !ok || name.Name != "uintptr" || len(call.Args) != 1 {
		return nil, false
	}
	inner, ok := call.Args[0].(*ast.CallExpr)
	if !ok {
		return nil, false
	}
	of, ok := inner.Fun.(*ast.SelectorExpr)
	return call, ok && of.Sel.Name == "Pointer"
}

// The same for the number of a thing that is used twice: each function gets one of its own.
func TestEachValueIsItsOwn(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "task_windows.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if v, ok := n.(*ast.ValueSpec); ok {
			if kind, ok := v.Type.(*ast.Ident); ok && kind.Name == "variant" {
				t.Errorf("%s is a value with a name, which two calls could be given", strings.TrimSpace(v.Names[0].Name))
			}
		}
		return true
	})
}
