package postgres_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// rerun are the functions that run what they are given again from its
// start, in another transaction, where a key had to be fetched first
// (internal/seal/postgres).
var rerun = map[string]bool{"Transact": true, "WithSpaceKeys": true, "WithPages": true}

// calledName is the last name of what a call calls, and whether that is
// orgfencepg's or this package's own. A query of sqlc's, which stores
// call q, holds nothing, though a store's function may have its name.
func calledName(call *ast.CallExpr) (name string, fence, own bool) {
	switch f := call.Fun.(type) {
	case *ast.Ident:
		return f.Name, false, true
	case *ast.SelectorExpr:
		if x, ok := f.X.(*ast.Ident); ok {
			return f.Sel.Name, x.Name == "orgfencepg", x.Name != "orgfencepg" && x.Name != "q"
		}
		return f.Sel.Name, false, true
	}
	return "", false, false
}

// holdsDirectly answers the names of the package's functions that take
// the organization by orgfencepg.Hold, themselves or by one another.
func holdsDirectly(files []*ast.File) map[string]bool {
	holds := map[string]bool{}
	for grew := true; grew; {
		grew = false
		for _, file := range files {
			for _, d := range file.Decls {
				f, ok := d.(*ast.FuncDecl)
				if !ok || f.Body == nil || holds[f.Name.Name] {
					continue
				}
				if callsHold(f.Body, holds) {
					holds[f.Name.Name], grew = true, true
				}
			}
		}
	}
	return holds
}

// callsHold is whether body calls orgfencepg.Hold or one of holds. A name
// the body declares itself, as the one Holding answered, is another.
func callsHold(body ast.Node, holds map[string]bool) bool {
	local := map[string]bool{}
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			for _, l := range n.Lhs {
				if id, ok := l.(*ast.Ident); ok && n.Tok == token.DEFINE {
					local[id.Name] = true
				}
			}
		case *ast.CallExpr:
			name, fence, own := calledName(n)
			_, plain := n.Fun.(*ast.Ident)
			if fence && name == "Hold" || own && holds[name] && !(plain && local[name]) {
				found = true
			}
		}
		return true
	})
	return found
}

// TestHold_IsNotTakenDirectlyByWhatIsRunAgain reads every package. What
// is run again takes the organization by Holding, or its second run is
// held to nothing that was asked.
func TestHold_IsNotTakenDirectlyByWhatIsRunAgain(t *testing.T) {
	packages := map[string][]*ast.File{}
	set := token.NewFileSet()
	require.NoError(t, filepath.WalkDir("../..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(set, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		packages[filepath.Dir(path)] = append(packages[filepath.Dir(path)], file)
		return nil
	}))
	read := 0
	for _, files := range packages {
		holds := holdsDirectly(files)
		for _, file := range files {
			for _, d := range file.Decls {
				f, ok := d.(*ast.FuncDecl)
				if !ok || f.Body == nil {
					continue
				}
				// What the function around it declares is known to it.
				outer := map[string]bool{}
				for name := range holds {
					outer[name] = true
				}
				ast.Inspect(f.Body, func(n ast.Node) bool {
					if a, ok := n.(*ast.AssignStmt); ok && a.Tok == token.DEFINE {
						for _, l := range a.Lhs {
							if id, ok := l.(*ast.Ident); ok {
								delete(outer, id.Name)
							}
						}
					}
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					if name, _, _ := calledName(call); !rerun[name] {
						return true
					}
					for _, arg := range call.Args {
						if run, ok := arg.(*ast.FuncLit); ok {
							read++
							assert.False(t, callsHold(run.Body, outer), "%s takes the organization by Hold and is run again",
								set.Position(run.Pos()))
						}
					}
					return true
				})
			}
		}
	}
	assert.Greater(t, read, 10, "the functions that are run again are not found")
}
