package integration_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// scan matches what a function holds that reads the database's catalog
// or the tree's sources.
var scan = regexp.MustCompile(`information_schema|pg_catalog|pg_class|pg_attribute|pg_trigger|pg_proc\b|pg_constraint|pg_index|pg_tables|pg_views|WalkDir|ReadDir|filepath\.Glob|parser\.ParseFile|source\.Open|"-deps"`)

// migrationTest is the name of a test of one migration, which reads the
// catalog to say what that migration left.
var migrationTest = regexp.MustCompile(`^Test(Migration\d|Migrate_)`)

// notRuleTests are the tests and the helpers that match scan and hold no
// rule over the whole, each with why. A helper named here passes nothing
// on to its callers.
var notRuleTests = map[string]string{
	"rowsWith": "reads the rows a test wrote, to say where a name of its own lies",
	"TestOrgDeletion_IsNotUndoneOverAnOrderItKept": "finds the migrations the test steps back over",
	"TestOrgExport_GoesOnPastEachPageOfRows":       "reads the columns to fill the rows of its own export",
	"alone":                                        "one table's constraints and columns, for one migration's test",
	"beforeMigration":                              "finds the migrations a test steps back over",
	"countedBytes":                                 "asks whether one table is there",
	"downOf":                                       "finds one migration's file",
	"holding":                                      "reads the rows a test wrote, to say where a text of its own lies",
	"remoteRows":                                   "counts the rows of the remote tables a test wrote",
	"rowCounts":                                    "counts rows before a dump and after its restore",
	"writeCompanyRows":                             "fills one table's columns as it finds them",
	"TestAgentEmailHeld_ItsMigrationGoesDownAndUp":           "asks whether one migration's index is there",
	"TestBotSeat_ADeclinedApplicationLeavesNoText":           "reads what one request left",
	"TestDirectMessage_KeepsItsWordsSealed":                  "reads the rows a test wrote, to say where its words lie",
	"TestOrgDeletionPreview_CertificateAuthorityTableIsGone": "one table",
	"TestOrgDeletion_HoldsWhatIsInFlightBeforeItForgets":     "the triggers of one table",
	"TestSendAudit_NoEventCarriesABody":                      "one table's columns",
}

// A rule of the whole that is not listed waits for the merge queue to
// fail, so each function that scans is listed or excused, and a test
// calling a helper that scans is read as scanning too.
func TestRuleTests_EachScanIsListed(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "rule-tests.txt"))
	require.NoError(t, err)
	var listed []string
	for line := range strings.Lines(string(raw)) {
		if name := strings.TrimSpace(line); name != "" && !strings.HasPrefix(name, "#") {
			listed = append(listed, name)
		}
	}

	files, err := filepath.Glob("*_test.go")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	calls := map[string]map[string]bool{}
	scans := map[string]bool{}
	for _, name := range files {
		src, err := os.ReadFile(name)
		require.NoError(t, err)
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, name, src, parser.ParseComments)
		require.NoError(t, err)
		// The suites of the policy service are another target's.
		if strings.Contains(string(src[:fset.Position(file.Package).Offset]), "//go:build") {
			continue
		}
		for _, decl := range file.Decls {
			f, ok := decl.(*ast.FuncDecl)
			if !ok || f.Recv != nil || f.Body == nil {
				continue
			}
			scans[f.Name.Name] = scan.Match(src[fset.Position(f.Body.Pos()).Offset:fset.Position(f.Body.End()).Offset])
			calls[f.Name.Name] = map[string]bool{}
			ast.Inspect(f.Body, func(n ast.Node) bool {
				// Calls alone: a local often shares a helper's name.
				if call, ok := n.(*ast.CallExpr); ok {
					if id, ok := call.Fun.(*ast.Ident); ok {
						calls[f.Name.Name][id.Name] = true
					}
				}
				return true
			})
		}
	}
	for again := true; again; {
		again = false
		for name, called := range calls {
			if scans[name] {
				continue
			}
			for other := range called {
				if _, excused := notRuleTests[other]; scans[other] && !excused && !strings.HasPrefix(other, "Test") {
					scans[name], again = true, true
					break
				}
			}
		}
	}

	var unlisted []string
	for _, name := range slices.Sorted(maps.Keys(scans)) {
		_, excused := notRuleTests[name]
		if scans[name] && strings.HasPrefix(name, "Test") && !migrationTest.MatchString(name) && !excused && !slices.Contains(listed, name) {
			unlisted = append(unlisted, name)
		}
	}
	assert.Empty(t, unlisted, "list each in tests/rule-tests.txt, or say in notRuleTests why it holds no rule over the whole")
	for _, name := range listed {
		assert.Contains(t, calls, name, "tests/rule-tests.txt names a test that is not there, which -run passes over in silence")
		assert.NotContains(t, notRuleTests, name)
	}
	for name, why := range notRuleTests {
		assert.Contains(t, calls, name, "excused and not there")
		assert.NotEmpty(t, why, name)
	}
}
