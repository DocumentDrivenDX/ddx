package cmd

// routinglint_test.go: AST guard ensuring ResolveRoute is not called from
// execution-path functions in run.go, try.go, or work.go. Fails if someone
// re-introduces a ResolveRoute call inside one of the top-level execution
// entry points (CONTRACT-003 / ddx-da19756a).

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"
)

// TestRoutinglintNonStatusFilesDoNotCallResolveRoute verifies that non-test
// cmd/ source files other than status/introspection surfaces do not call
// .ResolveRoute().
func TestRoutinglintNonStatusFilesDoNotCallResolveRoute(t *testing.T) {
	// agent_route_status.go hosts the status/introspection surface.
	// All other non-test .go files in cmd/ must not call ResolveRoute.
	allowedFiles := map[string]bool{
		"agent_route_status.go": true,
	}

	fset := token.NewFileSet()
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("routinglint: glob cmd dir: %v", err)
	}
	for _, path := range paths {
		base := filepath.Base(path)
		if len(base) > 8 && base[len(base)-8:] == "_test.go" {
			continue
		}
		if allowedFiles[base] {
			continue
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("routinglint: parse %s: %v", path, err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if sel.Sel.Name == "ResolveRoute" {
				t.Errorf("routinglint: %s calls .ResolveRoute() at %s — only status/debug surfaces may call ResolveRoute; add to allowedFiles if intentional",
					base, fset.Position(call.Pos()))
			}
			return true
		})
	}
}
