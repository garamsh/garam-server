package integration_test

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The line these tests hold is the one between the base and a service
// (ADR-0467 decisions 1 and 2): document, Cowork, is the one service.
const serviceDir = "document"

func ofService(pkg string) bool { return pkg == serviceDir || strings.HasPrefix(pkg, serviceDir+"/") }

func internalDir(t testing.TB) string {
	t.Helper()
	return filepath.Join(filepath.Dir(migrationsDir(t)), "internal")
}

func names(t testing.TB, query string) []string {
	t.Helper()
	rows, err := pool(t).Query(context.Background(), query)
	require.NoError(t, err)
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return out
}

func TestEveryTableHasOneOwner(t *testing.T) {
	listed := map[string]string{}
	for owner, tables := range tableOwners {
		assert.DirExists(t, filepath.Join(internalDir(t), owner), "owner %s", owner)
		for table := range tables {
			assert.NotContains(t, listed, table, "%s has two owners", table)
			listed[table] = owner
		}
	}
	schema := names(t, `SELECT tablename::text FROM pg_tables WHERE schemaname = 'public' AND tablename <> 'schema_migrations'`)
	assert.ElementsMatch(t, schema, slices.Collect(maps.Keys(listed)),
		"every table of the schema has one owner in tableOwners, and no owner has a table that is gone. "+
			"A new table is written there under the package that owns it, as in(part) or out(reason)")
}

// sqlTexts answers, by package under internal, what its queries say: the
// SQL files and the string literals of the Go files, without comments,
// the generated code and the tests.
func sqlTexts(t testing.TB) map[string]string {
	t.Helper()
	root := internalDir(t)
	out := map[string]string{}
	lineComment := regexp.MustCompile(`--[^\n]*`)
	require.NoError(t, filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			if d != nil && d.IsDir() && d.Name() == "db" {
				return filepath.SkipDir
			}
			return err
		}
		pkg, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		switch {
		case strings.HasSuffix(path, ".sql"):
			text, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			out[pkg] += lineComment.ReplaceAllString(string(text), "") + "\n"
		case strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go"):
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(file, func(n ast.Node) bool {
				if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if s, err := strconv.Unquote(lit.Value); err == nil {
						out[pkg] += s + "\n"
					}
				}
				return true
			})
		}
		return nil
	}))
	return out
}

// clauseWord is a word after which a statement names tables, and
// tableList what it then names, with the list a comma goes on.
var (
	clauseWord = regexp.MustCompile(`(?i)\b(?:FROM|JOIN|INTO|UPDATE|TABLE|USING)\s+`)
	tableList  = regexp.MustCompile(`(?i)^(?:ONLY\s+)?[a-z_]+(?:\s+(?:AS\s+)?[a-z_]+)?(?:\s*,\s*[a-z_]+(?:\s+[a-z_]+)?)*`)
)

var word = regexp.MustCompile(`[a-z_][a-z0-9_]*`)

// namedByClauses is the words a statement's clauses name tables with,
// their aliases among them. Each clause word is read by itself, since a
// list reads the word after a name as its alias.
func namedByClauses(text string) []string {
	var out []string
	for _, at := range clauseWord.FindAllStringIndex(text, -1) {
		out = append(out, word.FindAllString(tableList.FindString(text[at[1]:]), -1)...)
	}
	return out
}

func TestNamedByClauses(t *testing.T) {
	for _, statement := range []string{
		"SELECT 1 FROM wanted",
		"SELECT 1 FROM first JOIN wanted ON true",
		"SELECT 1 FROM first f, wanted w",
		"DELETE FROM first USING wanted w WHERE true",
		"DELETE FROM ONLY first f USING other, wanted",
		"UPDATE first SET a = 1 FROM wanted",
		"INSERT INTO wanted (a) VALUES (1)",
		"LOCK TABLE wanted IN SHARE MODE",
	} {
		assert.Contains(t, namedByClauses(statement), "wanted", statement)
	}
}

// readingCowork is the views and functions of the schema that name one
// of Cowork's tables, directly or through another of them.
func readingCowork(t testing.TB, cowork map[string]bool) []string {
	t.Helper()
	rows, err := pool(t).Query(context.Background(), `
		SELECT viewname::text, definition FROM pg_views WHERE schemaname = 'public'
		UNION ALL
		SELECT p.proname::text, p.prosrc FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
		WHERE n.nspname = 'public'`)
	require.NoError(t, err)
	type body struct{ Name, Text string }
	bodies, err := pgx.CollectRows(rows, pgx.RowToStructByPos[body])
	require.NoError(t, err)

	theirs := maps.Clone(cowork)
	var out []string
	for found := true; found; {
		found = false
		for _, b := range bodies {
			if !theirs[b.Name] && slices.ContainsFunc(word.FindAllString(b.Text, -1), func(w string) bool { return theirs[w] }) {
				theirs[b.Name], found = true, true
				out = append(out, b.Name)
			}
		}
	}
	return out
}

func TestNoQueryCrossesTheLineBetweenBaseAndService(t *testing.T) {
	cowork := map[string]bool{}
	base := map[string]bool{}
	for owner, tables := range tableOwners {
		for table := range tables {
			if ofService(owner) {
				cowork[table] = true
			} else {
				base[table] = true
			}
		}
	}
	// A view or a function that reads a service's table is the
	// service's, so that naming it is no way round.
	for _, name := range readingCowork(t, cowork) {
		cowork[name] = true
	}
	for _, view := range names(t, `SELECT viewname::text FROM pg_views WHERE schemaname = 'public'`) {
		base[view] = !cowork[view]
	}

	crossed := map[string][]string{}
	for pkg, text := range sqlTexts(t) {
		found := map[string]bool{}
		if ofService(pkg) {
			// The base's names are words of prose too, so a statement's
			// own clauses name them.
			for _, name := range namedByClauses(text) {
				if base[name] {
					found[name] = true
				}
			}
		} else {
			for _, name := range word.FindAllString(text, -1) {
				if cowork[name] {
					found[name] = true
				}
			}
		}
		if len(found) > 0 {
			crossed[pkg] = slices.Sorted(maps.Keys(found))
		}
	}

	excepted := map[string][]string{}
	for pkg, reasons := range tableExceptions {
		for reason, list := range reasons {
			require.NotEmpty(t, reason)
			excepted[pkg] = append(excepted[pkg], list...)
		}
		slices.Sort(excepted[pkg])
	}
	assert.Equal(t, excepted, crossed,
		"a package names a table of the other side only where tableExceptions gives it with a reason, "+
			"and an entry nothing names any more is taken out: the list only gets shorter")
}

func TestTheBaseImportsNoService(t *testing.T) {
	const module = "github.com/garamsh/garam-server/platform/internal/"
	cmd := exec.Command("go", "list", "-deps", "-f", `{{$p := .ImportPath}}{{range .Imports}}{{$p}} {{.}}{{"\n"}}{{end}}`, "./...")
	cmd.Dir = filepath.Dir(migrationsDir(t))
	listed, err := cmd.Output()
	require.NoError(t, err)

	found := map[string][]string{}
	for line := range strings.Lines(string(listed)) {
		from, to, ok := strings.Cut(strings.TrimSpace(line), " ")
		from, fromOurs := strings.CutPrefix(from, module)
		to, toOurs := strings.CutPrefix(to, module)
		// api composes both, and cli does.
		if !ok || !fromOurs || !toOurs || ofService(from) || !ofService(to) || from == "api" || from == "cli" {
			continue
		}
		found[from] = append(found[from], to)
	}
	for _, list := range found {
		slices.Sort(list)
	}
	assert.Equal(t, importExceptions, found,
		"a package of the base imports a service only where importExceptions gives it, and the list only gets shorter")
}
