package api

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
)

// Internal: the routes are mounted from a table of this package, which a
// path that is refused as if it were not there does not show.

// The routes staff read by are those of staffRoutes, and there only where
// staff are served. Each takes every method, so that one that is not GET
// is refused by staffMay and not told which are.
func TestMountStaff_TheTableIsEveryRoute(t *testing.T) {
	pattern := func(srv *Server, method, path string) string {
		mux := http.NewServeMux()
		srv.MountStaff(mux)
		_, found := mux.Handler(httptest.NewRequest(method, path, nil))
		return found
	}
	for _, route := range staffRoutes {
		assert.Empty(t, pattern(&Server{}, http.MethodGet, route.path), "no staff, no route")
		served := (&Server{}).WithStaffReading(StaffReading{})
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
			assert.Equal(t, route.path, pattern(served, method, route.path), method)
		}
		assert.NotNil(t, route.want, route.path)
		assert.NotNil(t, route.read, route.path)
	}
}

// Nobody else writes a path of theirs: a route mounted beside the table
// would not be decided by staffMay.
func TestStaffRoutes_AreNamedInTheTableAlone(t *testing.T) {
	var named []string
	require.NoError(t, filepath.WalkDir(filepath.Join("..", ".."), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if text, ok := n.(*ast.BasicLit); ok && text.Kind == token.STRING {
				if said, err := strconv.Unquote(text.Value); err == nil && strings.Contains(said, "v1/staff") {
					named = append(named, said)
				}
			}
			return true
		})
		return nil
	}))
	var table []string
	for _, route := range staffRoutes {
		table = append(table, route.path)
	}
	slices.Sort(named)
	slices.Sort(table)
	assert.Equal(t, table, named)
}

// Who has no session is refused before anything is asked, on each route:
// this server has nothing to ask.
func TestStaffRoutes_AskNothingForNobody(t *testing.T) {
	mux := http.NewServeMux()
	NewServer(nil, nil, nil, nil, nil, struct{ authn.SessionStore }{}, nil, nil, nil, nil, nil, nil, Config{}).WithStaffReading(StaffReading{}).MountStaff(mux)
	for _, route := range staffRoutes {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, route.path, nil))
		assert.Equal(t, http.StatusNotFound, rec.Code, route.path)
		assert.Equal(t, "404 page not found\n", rec.Body.String(), route.path)
	}
}
