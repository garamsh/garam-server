package integration_test

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/cli"
)

// letsIn are the tables whose rows let somebody in: who is signed in, who
// is of what and in which role, and what staff are allowed.
var letsIn = []string{
	"sessions", "sign_in_grants", "device_authorizations", "password_credentials", "invitations",
	"org_members", "group_members", "project_members", "group_grants", "bot_seat_rights", "bot_seat_roles", "staff_grants", "staff_grant_scopes",
}

// rowsLettingIn are the rows of letsIn.
func rowsLettingIn(t *testing.T, p *pgxpool.Pool) []string {
	t.Helper()
	all := make([]string, len(letsIn))
	for i, table := range letsIn {
		all[i] = fmt.Sprintf(`SELECT '%[1]s ' || x::text FROM %[1]s x`, table)
	}
	rows, err := p.Query(context.Background(), strings.Join(all, " UNION ALL "))
	require.NoError(t, err)
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return out
}

// garam's staff read nothing by a command, and get nowhere by one
// (ADR-0479 decision 13). Each command of garam is one of these: run
// here, over an organization whose every word is secret; a server; or one
// that gives an owner, whose every run another person approves.
func TestStaff_NoCommandShowsContentOrLetsAnybodyIn(t *testing.T) {
	servers := []string{"garam adapter", "garam serve api", "garam serve machine"}
	givesAnOwner := []string{"garam account-deletion restore", "garam bootstrap-owner"}

	w := newSealedWorld(t, "staffcommands")
	tool, other := "grn:"+w.org.Identifier+"/iam/app/tool", "grn:"+w.org.Identifier+"/iam/app/other"
	installed := "grn:" + w.org.Identifier + "/iam/installation/tool"
	for _, slug := range []string{"tool", "other"} {
		execSQL(t, w.pool, `INSERT INTO apps (grn, slug, org_grn, name, description, visibility, instances, delivery, review_number, review_actions, review_bot_hosting)
			VALUES ('grn:' || $1::text || '/iam/app/' || $2::text, $2, $3, $4, $4, 'private', 'one', 'pull', 1, '{}', false)`,
			w.org.Identifier, slug, w.org.String(), secret+" "+slug)
	}
	execSQL(t, w.pool, `INSERT INTO installations (grn, org_grn, app_grn, scope, created_by, created_at) VALUES ($1, $2, $3, 'organization', $4, now())`,
		installed, w.org.String(), tool, w.owner.String())
	t.Setenv("GARAM_MIGRATIONS_DIR", filepath.Join("..", "..", "migrations"))
	// In this order, since one takes away what another needs: what takes
	// the sealing away goes last.
	runs := []struct {
		command string
		args    []string
		stdin   string
		// refused is one that says no here: what it names is not there,
		// or it asks the policy service, which this has none of.
		refused bool
	}{
		{"garam account-deletion save", []string{filepath.Join(t.TempDir(), "deletions.json")}, "", false},
		{"garam app approve", []string{tool, "1"}, "", true},
		{"garam app reject", []string{other, "1", "--reason", "No"}, "", false},
		{"garam installation revoke", []string{installed}, "", true},
		{"garam installation reissue", []string{installed}, "", true},
		{"garam app unpublish", []string{tool}, "", false},
		{"garam app delete", []string{tool}, "", true},
		{"garam cowork check", nil, "", false},
		{"garam cowork files sweep", nil, "", true},
		{"garam cowork rewrap", nil, "", false},
		{"garam cowork rotate", nil, "", false},
		{"garam cowork seal", nil, "", false},
		{"garam cowork status", nil, "", false},
		{"garam email retry", nil, "", false},
		{"garam mail allow", nil, "ada@garam.example\n", false},
		{"garam migrate", nil, "", false},
		{"garam policy-feed ensure", nil, "", false},
		{"garam policy-feed start", nil, "", false},
		{"garam policy-feed status", nil, "", false},
		{"garam policy-feed stop", nil, "", false},
		{"garam probe", []string{"http://127.0.0.1:1/healthz"}, "", true},
		{"garam retire-message-signing-key", []string{"none"}, "", true},
		{"garam tasks status", nil, "", false},
		{"garam tasks leave", []string{w.org.String(), w.page}, "", true},
		{"garam tasks pass", []string{w.org.String()}, "", true},
		{"garam tasks back", []string{"--lose-changes"}, "", false},
		{"garam cowork unseal", nil, "", false},
	}

	known := slices.Concat(servers, givesAnOwner)
	for _, r := range runs {
		known = append(known, r.command)
	}
	slices.Sort(known)
	assert.Equal(t, slices.Sorted(maps.Keys(commandsOf(cli.NewRootCommand()))), known,
		"a command is run here, or named with why it is not")

	for name, value := range newServeKeys(t).env {
		t.Setenv(name, value)
	}
	t.Setenv("GARAM_SEAL_WORDS", "true")
	require.Greater(t, len(rowsLettingIn(t, w.pool)), 1)
	for _, r := range runs {
		before := rowsLettingIn(t, w.pool)
		root := cli.NewRootCommand()
		var out strings.Builder
		root.SetArgs(append(strings.Fields(r.command)[1:], r.args...))
		root.SetIn(strings.NewReader(r.stdin))
		root.SetOut(&out)
		root.SetErr(&out)
		err := root.Execute()
		assert.Equal(t, r.refused, err != nil, "%s: %v", r.command, err)
		assert.NotContains(t, fmt.Sprint(out.String(), err), secret, r.command)
		assert.Subset(t, before, rowsLettingIn(t, w.pool), "%s lets nobody in", r.command)
	}
}

// commandsOf are the commands under root that do something, by their path.
func commandsOf(root *cobra.Command) map[string]bool {
	out := map[string]bool{}
	if root.Runnable() {
		out[root.CommandPath()] = true
	}
	for _, c := range root.Commands() {
		maps.Copy(out, commandsOf(c))
	}
	return out
}
