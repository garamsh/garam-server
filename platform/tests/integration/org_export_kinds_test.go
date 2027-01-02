package integration_test

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/blob/memory"
	"github.com/garamsh/garam-server/platform/internal/cli"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/staffaccess"
	staffaccesspg "github.com/garamsh/garam-server/platform/internal/staffaccess/postgres"
	"github.com/garamsh/garam-server/platform/internal/task"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// companyRows are the values the checks and the links of the schema ask
// for in a row that TestOrgExport_HasOneOfEachKindAndNothingElse writes
// into a table of the base that is in a company's file. Every other
// column has a value of its own. NAME is the organization's and WORD what
// all its words begin with, and nothing between the quotes is NULL.
var companyRows = map[string]map[string]string{
	"audit_connection_calls":  {"reads": "false"},
	"audit_connection_tokens": {"outcome": "issued"},
	"audit_credential_events": {
		"credential": "bot_delegation", "action": "issue", "outcome": "issued", "reason": "", "serial": "7654321", "subject_grn": "grn:NAME/iam/bot/WORD-signs",
	},
	"audit_credential_events refused": {
		"credential": "bot_delegation", "action": "renew", "outcome": "refused", "replay": "false", "serial": "", "not_before": "", "not_after": "",
		"subject_grn": "grn:NAME/iam/bot/WORD-refused",
	},
	"bot_declarations":        {"instance_grn": "grn:NAME/iam/instance/WORD", "tombstoned": "false", "object_sealed": "", "key_version": "0"},
	"bot_declarations gone":   {"instance_grn": "grn:NAME/iam/instance/WORD", "tombstoned": "true", "object": "", "object_sealed": "", "key_version": "0", "id": "WORD-declared-and-gone"},
	"bot_looks":               {"grn": "grn:NAME/iam/bot/WORD-looks"},
	"bot_seat_moves":          {"what": "made"},
	"bot_seat_rights":         {"seat_grn": "grn:NAME/iam/seat/WORD", "kind": "role", "value": "ask"},
	"bot_seat_roles":          {},
	"bot_seat_teams":          {"seat_grn": "grn:NAME/iam/seat/WORD"},
	"bot_seat_terms":          {"seat_grn": "grn:NAME/iam/seat/WORD", "instructions_sealed": "", "sealed_for": "", "key_version": "0"},
	"bot_seats":               {"grn": "grn:NAME/iam/seat/WORD", "state": "filled", "provisional": "false"},
	"bot_switch_offs":         {"bot_grn": "grn:NAME/iam/bot/WORD-off"},
	"bot_work_settings":       {"bot_grn": "grn:NAME/iam/bot/WORD-switch"},
	"bots":                    {"grn": "grn:NAME/iam/bot/WORD", "provisioning_state": "ready", "runtime_state": "connected"},
	"connection_allowed_bots": {"name": "WORD", "bot_grn": "grn:NAME/iam/bot/WORD-let"},
	"connection_bots":         {"name": "WORD", "bot_grn": "grn:NAME/iam/bot/WORD-given", "value": "ask"},
	"connections":             {"name": "WORD", "status": "connected"},
	"contact_intros":          {},
	"bot_answerers":           {},
	"email_address_holders":   {},
	"email_domains":           {"state": "connected", "org_gone": "false"},
	"email_readers":           {},
	"email_settings":          {"value": "ask"},
	"group_grants":            {"group_grn": "grn:NAME/iam/group/WORD", "project_grn": "grn:NAME/iam/project/WORD", "resource_grn": "grn:NAME/iam/project/WORD", "role": "member"},
	"group_members":           {"group_grn": "grn:NAME/iam/group/WORD"},
	"groups":                  {"grn": "grn:NAME/iam/group/WORD"},
	"instances":               {"grn": "grn:NAME/iam/instance/WORD", "installation_grn": "grn:NAME/iam/installation/WORD"},
	"org_changes":             {"actor_kind": "person", "kind": "members", "event": ""},
	"org_services":            {"name": "cowork"},
	"plugin_references":       {},
	"project_members":         {"project_grn": "grn:NAME/iam/project/WORD"},
	"projects":                {"grn": "grn:NAME/iam/project/WORD"},
	"registered_bots":         {"soul_sealed": "", "key_version": "0", "grn": "grn:NAME/iam/bot/WORD-registered", "state": "ended", "isolation": "isolated"},
	"slack_workspaces":        {"name": "WORD"},
}

// onceInCompany are the tables that hold one row of an organization at most.
var onceInCompany = []string{"org_services", "slack_workspaces"}

func companyKinds() []string { return slices.Sorted(maps.Keys(companyRows)) }

// writeCompanyRows writes copies rows of table whose every column has a
// value of its own, with triggers and foreign keys off. The rows of one
// number lean on each other, and n tells the tables' numbers apart.
func writeCompanyRows(t *testing.T, w sealedWorld, kind string, n, copies int) {
	t.Helper()
	table, _, _ := strings.Cut(kind, " ")
	ctx := t.Context()
	rows, err := w.pool.Query(ctx, `SELECT column_name, udt_name FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = $1 AND is_identity = 'NO' AND is_generated = 'NEVER' ORDER BY ordinal_position`, table)
	require.NoError(t, err)
	type stored struct{ Name, Type string }
	columns, err := pgx.CollectRows(rows, pgx.RowToStructByPos[stored])
	require.NoError(t, err)
	named := strings.NewReplacer("NAME", w.org.Identifier, "WORD", w.word)
	var names, values []string
	for i, c := range columns {
		given, ok := companyRows[kind][c.Name]
		own := "'" + companyWord(w, table, c.Name) + "-' || g"
		number := fmt.Sprintf("%d + g", writtenNumbers+1000*(100*n+i))
		value := "'" + named.Replace(given) + "'"
		switch {
		case ok && given == "":
			value = "NULL"
		case ok && strings.Contains(given, "WORD"):
			value += " || '-' || g"
		case ok:
		case c.Name == "org_grn":
			value = "'" + w.org.String() + "'"
		default:
			value = map[string]string{
				"text": own, "_text": "ARRAY[" + own + "]", "jsonb": "jsonb_build_object('said', " + own + ")",
				"bytea": "convert_to(" + own + ", 'UTF8')", "uuid": "gen_random_uuid()", "bool": "true",
				"int4": number, "int8": number,
				"timestamptz": fmt.Sprintf("now() - make_interval(secs => %d + g)", 1000*(100*n+i)),
			}[c.Type]
			require.NotEmpty(t, value, "a %s for %s.%s", c.Type, table, c.Name)
		}
		names, values = append(names, pgx.Identifier{c.Name}.Sanitize()), append(values, value)
	}
	require.NoError(t, pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, fmt.Sprintf(`INSERT INTO %s (%s) SELECT %s FROM generate_series(1, %d) AS g`,
			table, strings.Join(names, ", "), strings.Join(values, ", "), copies))
		return err
	}), table)
}

// companyWord begins what writeCompanyRows says in a column.
func companyWord(w sealedWorld, table, column string) string {
	return strings.ReplaceAll(w.word+"-"+table+"-"+column, "_", "-")
}

// newCompany is an organization with a row in every table that is in a
// company's file, and rows of what is not.
func newCompany(t *testing.T, p *pgxpool.Pool, name, word string) sealedWorld {
	t.Helper()
	ctx := context.Background()
	w := sealedWorldSaying(t, p, name, word)
	// The world's task says what is no task's.
	execSQL(t, w.pool, `DELETE FROM tasks WHERE org_grn = $1`, w.org.String())
	tasks := taskpg.New(w.store.Scoped(seal.Tasks))
	ada, bob := task.Actor{ID: w.owner.String()}, task.Actor{ID: w.sender.String()}
	made, err := tasks.Make(ctx, w.org, ada, task.Draft{ID: uuid.NewString(), Title: word + " errand", Text: word + " what to do", Assignee: bob.ID})
	require.NoError(t, err)
	asked, err := tasks.Move(ctx, w.org, bob, made.ID, task.Step{Move: rules.MoveAsk, Over: made.Last.ID, Note: word + " step", Ask: &rules.Question{Text: word + " which", Context: word + " situation"}})
	require.NoError(t, err)
	_, err = tasks.Answer(ctx, w.org, ada, made.ID, asked.Questions[0].ID, nil, nil, word+" that")
	require.NoError(t, err)
	_, err = tasks.Comment(ctx, w.org, bob, made.ID, uuid.NewString(), word+" remark")
	require.NoError(t, err)

	_, err = tasks.Link(ctx, w.org, ada, made.ID, task.Link{Service: "cowork", Target: w.child, Locator: word + "-locator"}, 3)
	require.NoError(t, err)
	gone, err := w.store.CreateNode(ctx, w.org, ada.ID, document.NodeDraft{Title: word + " trashed", Body: text("thrown away\n")})
	require.NoError(t, err)
	_, err = w.store.TrashNode(ctx, w.org, ada.ID, gone.ID, nil)
	require.NoError(t, err)

	name, by := w.org.String(), w.owner.String()
	execSQL(t, w.pool, `INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by) VALUES ($1, $2, 'view', $3)`, w.child, bob.ID, by)
	for _, statement := range []string{
		`UPDATE cowork_nodes SET listed_only = true WHERE org_grn = $1 AND id = '` + w.child + `'`,
		`UPDATE cowork_comments SET edited_at = now() - interval '1 hour', resolved_at = now() - interval '2 hours', resolved_by = author_grn
			WHERE node_id IN (SELECT id FROM cowork_nodes WHERE org_grn = $1)`,
		`UPDATE cowork_questions SET withdrawn_at = now() - interval '3 hours' WHERE node_id IN (SELECT id FROM cowork_nodes WHERE org_grn = $1)`,
		`UPDATE cowork_tasks SET done_at = now() - interval '4 hours' WHERE node_id IN (SELECT id FROM cowork_nodes WHERE org_grn = $1)`,
		`UPDATE tasks SET done_at = now() - interval '5 hours' WHERE org_grn = $1`,
		`UPDATE task_questions SET withdrawn_at = now() - interval '6 hours' WHERE org_grn = $1`,
		`UPDATE task_comments SET edited_at = now() - interval '7 hours' WHERE org_grn = $1`,
		`UPDATE org_members SET suspended_at = now() - interval '8 hours' WHERE org_grn = $1 AND user_grn <> '` + w.owner.String() + `'`,
		`UPDATE org_skills SET teams = ARRAY['` + word + `-taught'] WHERE org_grn = $1`,
	} {
		execSQL(t, w.pool, statement, name)
	}
	execSQL(t, w.pool, `UPDATE users SET preferences = jsonb_build_object('said', $2::text) WHERE grn = $1`, by, word+"-users-preferences")
	execSQL(t, w.pool, `UPDATE orgs SET orders_per_month = 710001, orders_per_person_day = 710002, bot_hours_per_month = 710003,
		bot_hosts = ARRAY[$2] WHERE grn = $1`, name, word+"-host")
	execSQL(t, w.pool, `UPDATE orgs SET bot_work_stopped = true, bot_work_changed_at = now() - interval '9 hours',
		bot_work_changed_by = $2 WHERE grn = $1`, name, by)
	execSQL(t, w.pool, `UPDATE org_skill_versions SET source_skill = $2 || '-source', source_version = 710004, source_sha256 = $2 || '-org-skill-versions-source-sha256',
		source_author = $2 || '-author', source_repository = $2 || '-repository', source_commit = $2 || '-commit', source_license = $2 || '-license',
		source_license_text = $2 || '-license-text' WHERE org_grn = $1`, name, word)
	execSQL(t, w.pool, `INSERT INTO org_skill_acceptances (bot_grn, page_id, version, accepted_by)
		SELECT 'grn:' || $2 || '/iam/bot/accepts', page_id, version, $3 FROM org_skill_versions WHERE org_grn = $1`, name, w.org.Identifier, by)
	// The release before writes these, and org_changes has what they say.
	execSQL(t, w.pool, `INSERT INTO audit_connection_events (org_grn, connection, event, actor) VALUES ($1, $2, 'connected', $3)`, name, word+"-connected", by)
	execSQL(t, w.pool, `INSERT INTO audit_bot_reach_changes (org_grn, actor_grn, bot_internet, bot_hosts) VALUES ($1, $2, 'listed', ARRAY[$3])`,
		name, by, word+"-reached")

	// Garam's staff may read the task, and read it, until it is ended.
	execSQL(t, w.pool, `UPDATE org_members SET role = 'owner' WHERE org_grn = $1 AND user_grn = $2`, name, by)
	grants := staffaccesspg.New(w.store.Scoped(seal.StaffGrants))
	grant, err := grants.Allow(ctx, w.org, w.owner, staffaccess.Request{
		Reason: word + " is slow", Days: 3, Scopes: []staffaccess.Scope{{Thing: grn.New(w.org.Identifier, "task", made.ID), Opens: staffaccess.Task}},
	})
	require.NoError(t, err)
	require.NoError(t, grants.End(ctx, w.org, w.owner, grant.ID))
	execSQL(t, w.pool, `INSERT INTO staff_reads (org_grn, grant_id, staff_grn, staff_name, item_grn, kind, listed)
		SELECT $1, $2, 'grn:root/iam/user/' || $3 || '-staff', $3 || '-helper', 'grn:' || $3 || '/iam/task/read', $3 || '-kind', 710005`, name, grant.ID, word)

	for n, kind := range companyKinds() {
		writeCompanyRows(t, w, kind, n, 1)
	}
	keepCompanyEmail(t, w)
	// One that did not go and whose content was deleted for its age.
	execSQL(t, w.pool, `INSERT INTO email_sends (key, id, org_grn, bot_grn, thread_id, address_id, state, revision, why,
		automatic, answers_email, request_digest, size, attachments, created_at, state_at, cleared_at)
		SELECT gen_random_uuid(), gen_random_uuid(), org_grn, bot_grn, thread_id, address_id, 'lapsed', 1, why,
			automatic, answers_email, request_digest, size, 0, created_at, state_at, now() - interval '3 hours'
		FROM email_sends WHERE org_grn = $1`, w.org.String())
	return w
}

// companyUnsaid are the columns of the tables in a company's file that
// the file has nothing of, though they are no secret: each is garam's
// own bookkeeping of the row, or a member's own computer.
var companyUnsaid = map[string]string{
	"audit_bot_reach_changes.id":            "org_changes has the row",
	"audit_bot_reach_changes.org_change_id": "org_changes has the row",
	"audit_change_events.id":                "org_changes has the row",
	"audit_change_events.org_change_id":     "org_changes has the row",
	"audit_connection_calls.run_id":         "names nothing a person sees",
	"audit_connection_calls.turn_id":        "names nothing a person sees",
	"audit_connection_events.id":            "org_changes has the row",
	"audit_connection_events.org_change_id": "org_changes has the row",
	"audit_skill_events.id":                 "org_changes has the row",
	"audit_skill_events.org_change_id":      "org_changes has the row",
	"bot_declarations.last_seq":             "where the cluster's stream is",
	"bot_declarations.traceparent":          "a trace of a request",
	"bot_seat_moves.request_id":             "of a request, which is out",
	"bot_seat_rights.id":                    "names the row to a request, which is out",
	"bot_seat_roles.request_id":             "of a request, which is out",
	"bot_seat_roles.right_id":               "of a request, which is out",
	"bot_seat_terms.sealed_for":             "what the sealed column was sealed for",
	"bot_seats.pc_id":                       "the member's own computer, which the API tells them alone",
	"bot_seats.pc_name":                     "the member's own computer, which the API tells them alone",
	"bot_seats.unread_bot":                  "what a person has read",
	"bots.provisioning_since":               "the state of a process",
	"email_domains.found":                   "what garam's last look at the domain saw",
	"email_domains.gone_since":              looks,
	"email_domains.looked_at":               looks,
	"email_domains.lost_since":              looks,
	"email_domains.next_look_at":            looks,
	"email_domains.pressed_at":              looks,
	"email_domains.renewed_at":              "when garam had the name made again at the mail service",
	"email_domains.proof":                   "what proves the name to garam; the records have what is written at the name",
	"email_domains.rival_id":                "names another organization's row",
	"email_domains.rival_since":             looks,
	"email_domains.unanswered_since":        looks,
	"email_send_attachments.copy":           "names the file in the store",
	"email_sends.service_id":                "the mail service's ID",
	"emails.kept_at":                        "when garam wrote it",
	"emails.source_id":                      "the mail service's name of the delivery",
	"bots.runtime_since":                    "the state of a process",
	"connections.access_expires_at":         "of the token, which is out",
	"connections.number":                    "garam's own count of the times a service was connected",
	"cowork_blob_pieces.attempt":            "of the piece's upload",
	"cowork_blob_pieces.blob_id":            "names the file in the store",
	"cowork_blob_pieces.object_id":          "names the piece in the store",
	"cowork_blob_pieces.size":               "of a piece, which the file joins",
	"cowork_blob_pieces.state":              "of the piece's upload",
	"cowork_blob_pieces.writing_until":      "of the piece's upload",
	"cowork_blobs.created_at":               "of the upload; the page has when it changed",
	"cowork_blobs.expires_at":               "of the upload",
	"cowork_blobs.id":                       "names the file in the store",
	"cowork_blobs.over_version":             "of the upload",
	"cowork_blobs.state":                    "of the upload",
	"cowork_blobs.under_id":                 "of the upload; the page has what it is under",
	"cowork_files.media_type":               emptied,
	"cowork_comments.body":                  emptied,
	"cowork_comments.copy_id":               "of a person's own copy",
	"cowork_comments.errand_id":             "of an errand, which is out",
	"cowork_nodes.body":                     emptied,
	"cowork_nodes.links":                    emptied,
	"cowork_nodes.properties":               emptied,
	"cowork_nodes.sheet":                    emptied,
	"cowork_nodes.title":                    emptied,
	"cowork_runs.note":                      emptied,
	"cowork_shares.copy_id":                 "of a person's own copy",
	"cowork_task_moves.errand_id":           "of an errand, which is out",
	"task_comments.asked_for":               "of the run that wrote it, which is out",
	"task_comments.errand_id":               "of an errand, which is out",
	"task_moves.errand_id":                  "of an errand, which is out",
	"cowork_nodes.file_id":                  "names the file in the store",
	"cowork_nodes.size":                     "what the sealed row counts",
	"cowork_runs.id":                        "names nothing a person sees",
	"cowork_shares.id":                      "names nothing a person sees",
	"cowork_task_people.moved_at":           "the task's own is in",
	"org_changes.made":                      "how the row was written",
	"org_changes.old_id":                    "the row's ID in another table",
	"org_changes.request_id":                "how the row was written",
	"task_links.service":                    "the target names the service that keeps it",
	"users.created_at":                      "of the account, not of its place in the organization",
	"users.deletion_due_at":                 "of the account, not of its place in the organization",
	"users.deletion_requested_at":           "of the account, not of its place in the organization",
	"users.deletion_started_at":             "of the account, not of its place in the organization",
	"users.policies":                        "of the account, not of its place in the organization",
	"users.updated_at":                      "of the account, not of its place in the organization",
}

// looks is why the times of garam's looks at a domain are out.
const looks = "of garam's looks at the domain"

// emptied is why a column beside a sealed one says nothing.
const emptied = "plain text that the sealing left empty"

// companySealed is what the world says in each sealed column that is in
// a company's file, behind the word everything of it begins with.
var companySealed = map[string][]string{
	"email_addresses.name_sealed":        {"-mailbox"},
	"email_send_attachments.what_sealed": {" enclosure"},
	"email_sends.content_sealed":         {" posted", " title", " sender"},
	"emails.content_sealed":              {" letter", " heading", " writer", " paper"},
	"bot_declarations.object_sealed":     {" role"},
	"bot_seat_terms.instructions_sealed": {" instructs", " soul"},
	"registered_bots.soul_sealed":        {" soul"},
	"cowork_answers.said":                {" words"},
	"cowork_blobs.media_type":            {" sent.txt"},
	"cowork_blobs.name":                  {" sent.txt"},
	"cowork_comments.body_sealed":        {" comment"},
	"cowork_comments.place":              {" body"},
	"cowork_files.data":                  {" bytes"},
	"cowork_files.data_sealed":           {" bytes"},
	"cowork_files.media_type_sealed":     {" bytes"},
	"cowork_nodes.body_sealed":           {" body"},
	"cowork_nodes.links_sealed":          {" target"},
	"cowork_nodes.properties_sealed":     {" value"},
	"cowork_nodes.sheet_sealed":          {" area"},
	"cowork_nodes.title_sealed":          {" page", " child", " trashed"},
	"cowork_questions.said":              {" question", " label", " line"},
	"cowork_runs.note_sealed":            {" note"},
	"cowork_task_moves.said":             {" move"},
	"org_skill_versions.body":            {" how"},
	"org_skill_versions.name":            {" skill"},
	"org_skill_versions.summary":         {" how"},
	"staff_grants.reason":                {" is slow"},
	"task_answers.said":                  {" that"},
	"task_comments.said":                 {" remark"},
	"task_moves.said":                    {" step"},
	"task_questions.said":                {" which", " situation"},
	"tasks.head":                         {" errand"},
	"tasks.text":                         {" what to do"},
}

// companyUntold is what the world says where a company's file has
// nothing: a bot's memory, a person's own copy, a page's history, and
// every kind of message.
var companyUntold = []string{
	" memory", " copy", " diary", " reply", " renamed", " name", " reason", " message", " chat", " left", " mail", " to a team", " subject",
	" to everybody", " asked", " answered", " typed", " again", " junk", " parked",
}

// companyValues are the values each column of tables holds, of the rows
// that are in a company's file, by table and column.
func companyValues(t *testing.T, w sealedWorld, tables map[string]companyData) map[string][]string {
	t.Helper()
	// What tells the rows of a table apart, as its line says.
	only := map[string]string{
		"cowork_blobs":       `state = 'finished'`,
		"cowork_blob_pieces": `state = 'finished'`,
		"cowork_comments":    `copy_id IS NULL`,
		"cowork_nodes": `id NOT IN (WITH RECURSIVE m AS (SELECT id FROM cowork_nodes WHERE reserved = 'memory'
			UNION SELECT c.id FROM cowork_nodes c JOIN m ON c.parent_id = m.id) SELECT id FROM m)`,
		"cowork_shares": `copy_id IS NULL`,
		// Spam and held email are out.
		"emails":            `NOT spam AND NOT held`,
		"email_attachments": `email_id IN (SELECT id FROM emails WHERE NOT spam AND NOT held)`,
		"users":             `grn IN (SELECT user_grn FROM org_members)`,
	}
	out := map[string][]string{}
	for table := range tables {
		rows, err := w.pool.Query(t.Context(), fmt.Sprintf(`SELECT c.key, c.value FROM %s r, jsonb_each(to_jsonb(r)) c WHERE %s`,
			pgx.Identifier{table}.Sanitize(), cmp.Or(only[table], "true")))
		require.NoError(t, err)
		var column string
		var value any
		_, err = pgx.ForEachRow(rows, []any{&column, &value}, func() error {
			at := table + "." + column
			out[at] = append(out[at], leaves(value)...)
			return nil
		})
		require.NoError(t, err)
	}
	return out
}

// writtenNumbers is where the numbers of this test's own begin. A
// smaller one is found in any file by chance.
const writtenNumbers = 700000

// leaves are the texts and this test's numbers that a JSON value holds,
// those of a list or an object too.
func leaves(v any) []string {
	var out []string
	switch v := v.(type) {
	case string:
		if v != "" {
			out = append(out, v)
		}
	case float64:
		if v >= writtenNumbers {
			out = append(out, strconv.FormatFloat(v, 'f', -1, 64))
		}
	case []any:
		for _, e := range v {
			out = append(out, leaves(e)...)
		}
	case map[string]any:
		for _, e := range v {
			out = append(out, leaves(e)...)
		}
	}
	return out
}

// says reports whether a file of JSON and Markdown holds v, a time in
// any of the forms a server writes: as its database says it, in UTC, or
// in the zone the server runs in.
func says(file, v string) bool {
	if strings.Contains(file, v) {
		return true
	}
	at, err := time.Parse(time.RFC3339Nano, v)
	// A time is written with the offset of the zone its writer is in.
	return err == nil && slices.ContainsFunc(writtenTimes.FindAllString(file, -1), func(w string) bool {
		written, err := time.Parse(time.RFC3339Nano, w)
		return err == nil && written.Equal(at)
	})
}

var writtenTimes = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d)`)

// seededWords are the texts erasingWorld.seed draws for a row.
var seededWords = regexp.MustCompile(`\bx-[0-9a-f]{8}\b`)

// seedWhatIsOut writes a row of the organization, or of its owner, into
// each of tables that names one and holds none yet.
func seedWhatIsOut(t *testing.T, w sealedWorld, tables []string, columns map[string][]column) {
	t.Helper()
	e := erasingWorld{p: w.pool, acme: w.org}
	for _, table := range tables {
		// An organization with a row of org_deletions is being deleted, and
		// has no file.
		if table == "org_deletions" || countRows(t, w.pool, `SELECT count(*) FROM `+pgx.Identifier{table}.Sanitize()) > 0 {
			continue
		}
		if slices.ContainsFunc(columns[table], func(c column) bool { return c.name == "org_grn" }) {
			e.seed(t, table, "org_grn", w.org)
			continue
		}
		for _, c := range columns[table] {
			if _, given := seededWith[table][c.name]; !given && strings.HasSuffix(c.name, "_grn") && namesAPerson(c.name) {
				e.seed(t, table, c.name, w.owner)
				break
			}
		}
	}
}

// TestOrgExport_HasOneOfEachKindAndNothingElse fills an organization
// with a value of each kind and reads its file against the list of
// tables (ADR-0479 decision 3): each value of a table that is in is
// there, and no value of one that is out, of a column that is left out,
// or of another organization is.
func TestOrgExport_HasOneOfEachKindAndNothingElse(t *testing.T) {
	in := map[string]companyData{}
	var outside []string
	for _, tables := range tableOwners {
		for table, d := range tables {
			if d.part != "" {
				in[table] = d
			} else {
				outside = append(outside, table)
			}
		}
	}
	// Read before the first row is written: it empties the tables.
	columns := columnsOf(t)
	pool(t)
	// The file of a server outside UTC, opened as the server opens it.
	local := time.Local
	time.Local = time.FixedZone("KST", 9*60*60)
	t.Cleanup(func() { time.Local = local })
	shipped, err := cli.PoolConfig(os.Getenv("GARAM_TEST_DATABASE_URL"))
	require.NoError(t, err)
	p, err := pgxpool.NewWithConfig(t.Context(), shipped)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	counted := map[string]bool{}
	for _, at := range names(t, `SELECT table_name || '.' || column_name FROM information_schema.columns
		WHERE table_schema = 'public' AND data_type IN ('boolean', 'integer', 'bigint')`) {
		counted[at] = true
	}
	w := newCompany(t, p, "acme", "harbour")
	mine := companyValues(t, w, in)
	other := newCompany(t, p, "exportother", "quarry")

	e := exportWorldOf(t, w.registrationWorld)
	store := memory.New()
	export := e.prepare(t)
	seedWhatIsOut(t, w, outside, columns)
	e.serve(t, store, cli.CompanyParts(w.pool, w.store, w.files.Store, companyRules{w.org.String(): w.word, other.org.String(): other.word})...)
	e.becomes(t, export.ID, orgexport.Ready)
	unpacked := e.unpack(t, store, export.ID)
	keepsCompanyForm(t, unpacked)
	var whole strings.Builder
	for name, body := range unpacked {
		fmt.Fprintf(&whole, "%s\n%s\n", name, body)
	}
	file := whole.String()
	times := regexp.MustCompile(`"\d{4}-\d\d-\d\dT[0-9:.]+(Z|[+-]\d\d:\d\d)"`).FindAllString(file, -1)
	require.NotEmpty(t, times)
	for _, written := range times {
		// The database writes UTC as +00:00, and Go as Z.
		assert.True(t, strings.HasSuffix(written, `Z"`) || strings.HasSuffix(written, `+00:00"`), "a time is written in the server's zone: %s", written)
	}

	for table, d := range in {
		for _, c := range columns[table] {
			at := table + "." + c.name
			_, left := d.left[c.name]
			_, unsaid := companyUnsaid[at]
			switch {
			case slices.Contains(d.kept, c.name):
				require.NotEmpty(t, companySealed[at], "the test says nothing in the sealed column %s", at)
				for _, words := range companySealed[at] {
					assert.Contains(t, file, w.word+words, "the file lacks what %s holds", at)
				}
			case left:
				assert.NotContains(t, file, companyWord(w, table, c.name), "the file has the column %s, which is left out", at)
			case unsaid:
			default:
				if !counted[at] {
					assert.NotEmpty(t, mine[at], "the test writes nothing in %s", at)
				}
				for _, v := range mine[at] {
					if !says(file, v) {
						assert.Fail(t, "a value is not in the file", "%s: %s", at, v)
					}
				}
			}
		}
		assert.NotEmpty(t, slices.DeleteFunc(slices.Sorted(maps.Keys(mine)), func(at string) bool {
			return !strings.HasPrefix(at, table+".") || len(mine[at]) == 0
		}), "the test fills no row of %s", table)
	}
	for _, words := range companyRuleWords {
		assert.Contains(t, file, w.word+words, "the file lacks what the policy service holds")
	}
	assert.Contains(t, file, "another-organization", "the file does not say that another organization's rule refused")
	for _, words := range companyUntold {
		assert.NotContains(t, file, w.word+words, "the file has what is left out")
	}
	for _, at := range []string{"bot_seats.pc_id", "bot_seats.pc_name"} {
		require.NotEmpty(t, mine[at], "the test writes nothing in %s", at)
		for _, v := range mine[at] {
			assert.False(t, says(file, v), "the file has a member's computer: %s", v)
		}
	}
	assert.Contains(t, file, `"listedOnly": true`, "the file says who does not reach a page")
	assert.Empty(t, seededWords.FindString(file), "the file has a value of a table that is out")
	for _, foreign := range []string{other.word, other.org.Identifier} {
		assert.NotContains(t, file, foreign, "the file has a value of another organization")
	}
	for at, why := range companyUnsaid {
		table, name, _ := strings.Cut(at, ".")
		assert.True(t, slices.ContainsFunc(columns[table], func(c column) bool { return c.name == name }), "%s is gone", at)
		assert.NotEmpty(t, why, at)
	}
}

// keptCompanyForm is the files of version 1 and the fields of each, as
// the parts write them. Programs outside garam read them.
const keptCompanyForm = "testdata/company-form-1.txt"

// keepsCompanyForm holds the names of files and the paths of JSON fields
// that the parts wrote to the kept list. GARAM_KEEP_FORM writes the list.
func keepsCompanyForm(t *testing.T, files map[string]string) {
	t.Helper()
	form := companyForm(t, files)
	if os.Getenv("GARAM_KEEP_FORM") != "" {
		require.NoError(t, os.WriteFile(keptCompanyForm, []byte(strings.Join(form, "\n")+"\n"), 0o644))
	}
	text, err := os.ReadFile(keptCompanyForm)
	require.NoError(t, err)
	kept := strings.Split(strings.TrimSpace(string(text)), "\n")
	gone := slices.DeleteFunc(slices.Clone(kept), func(line string) bool { return slices.Contains(form, line) })
	added := slices.DeleteFunc(form, func(line string) bool { return slices.Contains(kept, line) })
	assert.Empty(t, gone, "programs read these names: raise orgexport.FormatVersion and keep the list of the new version beside this one")
	assert.Empty(t, added, "add these to %s", keptCompanyForm)
}

// companyForm is a line for each kind of file and for each field in it.
// What a page or a task is called stands as "*".
func companyForm(t *testing.T, files map[string]string) []string {
	t.Helper()
	lines := map[string]bool{}
	for name, body := range files {
		name = titledIn.ReplaceAllString(name, "$1/*")
		lines[name] = true
		var values []string
		switch {
		case strings.HasSuffix(name, ".jsonl"):
			values = strings.Split(strings.TrimSpace(body), "\n")
		case strings.HasSuffix(name, ".json"):
			values = []string{body}
		}
		for _, value := range values {
			var v any
			require.NoError(t, json.Unmarshal([]byte(value), &v), name)
			formOf(name+" ", v, lines)
		}
	}
	return slices.Sorted(maps.Keys(lines))
}

// titledIn is a name in the file up to the last ID in it.
var titledIn = regexp.MustCompile(`^([a-z]+)/.*[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}`)

// formOf puts the path of each field of v, behind at, into lines.
func formOf(at string, v any, lines map[string]bool) {
	switch v := v.(type) {
	case []any:
		for _, one := range v {
			formOf(at+"[]", one, lines)
		}
	case map[string]any:
		for name, one := range v {
			lines[at+"."+name] = true
			// What is declared for a bot has garam's form for it.
			if at == "organization/bot-declarations.json []" && name == "object" {
				continue
			}
			formOf(at+"."+name, one, lines)
		}
	}
}

// TestOrgExport_GoesOnPastEachPageOfRows writes more rows into each table
// of a company's file than one read takes, and finds each of them.
func TestOrgExport_GoesOnPastEachPageOfRows(t *testing.T) {
	const copies = 2*orgexport.PageSize + 1
	columns := columnsOf(t)
	w := newSealedWorld(t, "exportmany")
	execSQL(t, w.pool, `DELETE FROM tasks`)
	w.word = "row"
	for n, kind := range companyKinds() {
		if slices.Contains(onceInCompany, kind) {
			continue
		}
		writeCompanyRows(t, w, kind, n, copies)
	}
	execSQL(t, w.pool, `INSERT INTO cowork_nodes (id, org_grn, position, kind, author_grn, editor_grn, size, title, body)
		SELECT gen_random_uuid(), $1, g, 'page', $2, $2, 1, 'row-cowork-nodes-title-' || g, 'row-cowork-nodes-body-' || g FROM generate_series(1, $3::int) AS g`,
		w.org.String(), w.owner.String(), copies)
	execSQL(t, w.pool, `INSERT INTO cowork_comments (id, thread_id, node_id, author_grn, body)
		SELECT i, i, $1, $2, 'row-cowork-comments-body-' || g FROM (SELECT gen_random_uuid() AS i, g FROM generate_series(1, $3::int) AS g) AS r`,
		w.task, w.owner.String(), copies)
	execSQL(t, w.pool, `INSERT INTO cowork_task_moves (id, node_id, by_grn, said)
		SELECT gen_random_uuid(), $1, $2, convert_to('{"move": "progress", "note": "row-cowork-task-moves-note-' || g || '"}', 'UTF8') FROM generate_series(1, $3::int) AS g`,
		w.task, w.owner.String(), copies)

	e := exportWorldOf(t, w.registrationWorld)
	store := memory.New()
	export := e.prepare(t)
	e.serve(t, store, cli.CompanyParts(w.pool, w.store, w.files.Store, companyRules{})...)
	e.becomes(t, export.ID, orgexport.Ready)
	found := map[string]map[string]bool{}
	numbered := regexp.MustCompile(`\b(row-[a-z0-9-]*[a-z])-([0-9]+)\b`)
	for _, body := range e.unpack(t, store, export.ID) {
		for _, m := range numbered.FindAllStringSubmatch(body, -1) {
			if found[m[1]] == nil {
				found[m[1]] = map[string]bool{}
			}
			found[m[1]][m[2]] = true
		}
	}
	for _, words := range []string{"row-cowork-nodes-body", "row-cowork-comments-body", "row-cowork-task-moves-note"} {
		assert.Len(t, found[words], copies, words)
	}
	for _, kind := range companyKinds() {
		table, _, _ := strings.Cut(kind, " ")
		for _, c := range columns[table] {
			if all := found[companyWord(w, table, c.name)]; all != nil {
				assert.Len(t, all, copies, "%s.%s", table, c.name)
			}
		}
	}
	// The rows of these stand under what the test gives them.
	for _, words := range []string{"row-bot-seats-keeper-grn", "row-connections-provider", "row-org-changes-item", "row-bot-declarations-name"} {
		assert.Len(t, found[words], copies, words)
	}
}
