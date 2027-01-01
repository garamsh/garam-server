package integration_test

import (
	"context"
	"maps"
	"regexp"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The parts of a company's download (ADR-0479 decision 5).
const (
	partDocuments    = "documents"
	partTasks        = "tasks"
	partOrganization = "organization"
	partRecords      = "records"
	partEmail        = "email"
)

// companyData is what an organization's download has of a table: the part
// of the file it is in, or why it is out.
type companyData struct {
	// part is empty for a table that is out, and reason says why.
	part, reason string
	// only says which rows are in, naming first the column that tells
	// them apart, where one table holds both kinds.
	only string
	// kept is the bytea columns that are in the file, and left the
	// columns that are not, each with why. A column of neither is in,
	// unless it is bytea or its name says it is a secret.
	kept []string
	left map[string]string
}

func in(part string) companyData    { return companyData{part: part} }
func out(reason string) companyData { return companyData{reason: reason} }
func (d companyData) of(only string) companyData {
	d.only = only
	return d
}

func (d companyData) keeping(columns ...string) companyData {
	d.kept = columns
	return d
}

func (d companyData) leaving(columns map[string]string) companyData {
	d.left = columns
	return d
}

// secretColumn is the end of a name that says a column holds a key, a
// token, a digest, a hash or another secret.
var secretColumn = regexp.MustCompile(`(^|_)(key|token|secret|hash|digest|sha256|password|verifier)$`)

type column struct {
	name  string
	bytea bool
}

func columnsOf(t *testing.T) map[string][]column {
	t.Helper()
	rows, err := pool(t).Query(context.Background(), `
		SELECT table_name::text, column_name::text, data_type = 'bytea'
		FROM information_schema.columns WHERE table_schema = 'public' ORDER BY table_name, ordinal_position`)
	require.NoError(t, err)
	out := map[string][]column{}
	var table string
	var c column
	_, err = pgx.ForEachRow(rows, []any{&table, &c.name, &c.bytea}, func() error {
		out[table] = append(out[table], c)
		return nil
	})
	require.NoError(t, err)
	return out
}

// unsaid is what a list says wrongly of one table, whose columns are
// given: every line is what to write.
func unsaid(table string, d companyData, columns []column) []string {
	var wrong []string
	say := func(s string) { wrong = append(wrong, table+": "+s) }
	switch {
	case (d.part == "") == (d.reason == ""):
		say("write in(part) or out(reason)")
	case d.part == "" && (d.only != "" || d.kept != nil || d.left != nil):
		say("an out table has no of, keeping or leaving")
	case d.part != "" && !slices.Contains([]string{partDocuments, partTasks, partOrganization, partRecords, partEmail}, d.part):
		say(d.part + " is no part of the file")
	}
	if d.part == "" {
		return wrong
	}
	has := func(name string) bool {
		return slices.ContainsFunc(columns, func(c column) bool { return c.name == name })
	}
	if name := regexp.MustCompile(`^[a-z0-9_]+`).FindString(d.only); d.only != "" && !has(name) {
		say("of begins with the column that tells the rows apart, and " + name + " is none")
	}
	for _, name := range slices.Concat(d.kept, slices.Collect(maps.Keys(d.left))) {
		if !has(name) {
			say("the column " + name + " is gone: take it out of the list")
		}
	}
	for _, c := range columns {
		kept := slices.Contains(d.kept, c.name)
		reason, left := d.left[c.name]
		switch {
		case kept && left:
			say("the column " + c.name + " is both in keeping and in leaving")
		case left && reason == "":
			say("leaving gives " + c.name + " no reason")
		case !kept && !left && c.bytea:
			say("name the bytea column " + c.name + " in keeping(...), or in leaving(...) with why it is out")
		case !kept && !left && secretColumn.MatchString(c.name):
			say("the column " + c.name + " reads as a secret: name it in leaving(...) with why it is out, or in keeping(...)")
		}
	}
	return wrong
}

func TestEveryTableSaysWhetherACompanysDataHasIt(t *testing.T) {
	columns := columnsOf(t)
	var wrong []string
	for _, tables := range tableOwners {
		for table, d := range tables {
			wrong = append(wrong, unsaid(table, d, columns[table])...)
		}
	}
	slices.Sort(wrong)
	assert.Empty(t, wrong, "platform/tests/integration/table_owners_list_test.go (ADR-0479 decision 3)")
}

func TestCompanyData_SaysWhatToWrite(t *testing.T) {
	columns := []column{{name: "org_grn"}, {name: "said", bytea: true}, {name: "token_hash"}}
	for name, test := range map[string]struct {
		line companyData
		want []string
	}{
		"nothing": {companyData{}, []string{"write in(part) or out(reason)"}},
		"a bytea column and a secret not named": {in(partTasks), []string{
			"name the bytea column said", "the column token_hash reads as a secret",
		}},
		"a column that is gone": {
			in(partTasks).keeping("said", "text").leaving(map[string]string{"token_hash": "a secret"}),
			[]string{"the column text is gone"},
		},
		"rows told apart by no column": {
			in(partTasks).of("copy_id: a copy").keeping("said").leaving(map[string]string{"token_hash": "a secret"}),
			[]string{"copy_id is none"},
		},
		"a column left out with no reason": {
			in(partTasks).keeping("said").leaving(map[string]string{"token_hash": ""}),
			[]string{"leaving gives token_hash no reason"},
		},
		"no such part": {in("chats"), []string{
			"chats is no part of the file", "name the bytea column said", "the column token_hash reads as a secret",
		}},
	} {
		got := unsaid("t", test.line, columns)
		require.Len(t, got, len(test.want), "%s: %v", name, got)
		for i, want := range test.want {
			assert.Contains(t, got[i], want, name)
		}
	}
	assert.Empty(t, unsaid("t", out("a secret"), columns))
	assert.Empty(t, unsaid("t",
		in(partTasks).of("org_grn: one of two").keeping("said").leaving(map[string]string{"token_hash": "a secret"}), columns))
}
