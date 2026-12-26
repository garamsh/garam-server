//go:build rehearse

package e2e_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// messageTables are the tables of what people and bots write to one
// another, with the columns that hold it in plaintext.
var messageTables = map[string][]string{
	"org_messages": {"body"}, "org_chat_settings": {"name"}, "registered_bot_mail": {"body"}, "bot_seat_mail": {"body"},
	"team_mail": {"body"}, "org_mail": {"subject", "body"}, "messages": {"body"},
}

// release is a built garam and the migrations it ships.
type release struct {
	bin, migrations string
}

// releaseIn builds the release whose platform module is at dir.
func releaseIn(t *testing.T, dir string) release {
	t.Helper()
	r := release{bin: filepath.Join(t.TempDir(), "garam"), migrations: filepath.Join(dir, "migrations")}
	build := exec.Command("go", "build", "-buildvcs=false", "-o", r.bin, "./cmd/garam")
	build.Dir = dir
	out, err := build.CombinedOutput()
	require.NoError(t, err, "go build: %s", out)
	return r
}

// releaseAt builds the release a commit is.
func releaseAt(t *testing.T, commit string) release {
	t.Helper()
	dir := t.TempDir()
	archive := exec.Command("sh", "-c", `git -C "$1" archive "$2" | tar -x -C "$3"`, "sh", filepath.Dir(moduleRoot(t)), commit, dir)
	out, err := archive.CombinedOutput()
	require.NoError(t, err, "git archive: %s", out)
	return releaseIn(t, filepath.Join(dir, "platform"))
}

// rehearsal is a made-up database, taken from one release to the next
// and back. What is written in it is compared and searched for, and
// never printed.
type rehearsal struct {
	t         *testing.T
	db        *pgx.Conn
	url       string
	env       []string
	container string
	since     time.Time
	needle    string
	// cluster is the built tests/clusterfixture.
	cluster string
	// notices are what the server said of the last statement.
	notices *[]string
	// readers are the credentials that read, by name, and reads what each
	// asks for.
	readers map[string]string
	reads   map[string][]string
	written int
}

// run runs a command of the release as its Job does.
func (r *rehearsal) run(of release, args ...string) (string, error) {
	r.t.Helper()
	out, err := r.command(of, args...).CombinedOutput()
	assert.NotContains(r.t, string(out), r.needle, "a command prints no text")
	return string(out), err
}

func (r *rehearsal) command(of release, args ...string) *exec.Cmd {
	cmd := exec.Command(of.bin, args...)
	cmd.Env = append(slices.Clone(r.env), "GARAM_MIGRATIONS_DIR="+of.migrations)
	return cmd
}

func (r *rehearsal) must(of release, args ...string) string {
	r.t.Helper()
	out, err := r.run(of, args...)
	require.NoError(r.t, err, "%s: %s", strings.Join(args, " "), out)
	return out
}

func (r *rehearsal) exec(sql string, args ...any) {
	r.t.Helper()
	_, err := r.db.Exec(context.Background(), sql, args...)
	require.NoError(r.t, err, sql)
}

func (r *rehearsal) count(sql string, args ...any) int {
	r.t.Helper()
	var n int
	require.NoError(r.t, r.db.QueryRow(context.Background(), sql, args...).Scan(&n), sql)
	return n
}

// holding begins a transaction that runs sql, and answers its end.
func (r *rehearsal) holding(sql string) func() {
	r.t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, r.url)
	require.NoError(r.t, err)
	for _, q := range []string{"BEGIN ISOLATION LEVEL REPEATABLE READ", sql} {
		_, err = conn.Exec(ctx, q)
		require.NoError(r.t, err)
	}
	return func() { _ = conn.Close(ctx) }
}

// serving runs the api of a release while do does its part.
func (r *rehearsal) serving(of release, do func(c consumerClient)) {
	r.t.Helper()
	addr, ops := freeAddr(r.t), freeAddr(r.t)
	stop := serve(r.t, of.bin, "api", append(slices.Clone(r.env), "GARAM_HTTP_ADDR="+addr, "GARAM_METRICS_ADDR="+ops), "http://"+ops+readyPath)
	do(consumerClient{t: r.t, base: "http://" + addr})
	assert.NotContains(r.t, stop(), r.needle, "the api logs no text")
	require.Eventually(r.t, func() bool {
		return r.count(`SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND backend_type = 'client backend' AND pid <> pg_backend_pid()`) == 0
	}, 10*time.Second, 20*time.Millisecond, "nobody is served")
}

// ask sends one request and answers the body, which a refusal alone
// prints.
func ask(c consumerClient, method, path, token, body string, want int) string {
	c.t.Helper()
	send := c.do
	if strings.HasPrefix(token, "bot ") {
		send = c.asBot
	}
	status, got := send(method, path, strings.TrimPrefix(token, "bot "), body)
	require.Equal(c.t, want, status, "%s %s: %.200s", method, path, got)
	return got
}

// asBot is do with the credential of a registered bot.
func (c consumerClient) asBot(method, path, credential, body string) (int, string) {
	c.t.Helper()
	req, err := http.NewRequest(method, c.base+path, strings.NewReader(body))
	require.NoError(c.t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+credential)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(c.t, err)
	defer func() { _ = resp.Body.Close() }()
	var got bytes.Buffer
	_, err = got.ReadFrom(resp.Body)
	require.NoError(c.t, err)
	return resp.StatusCode, got.String()
}

// fields is a JSON object of string values.
func fields(kv ...string) string {
	m := map[string]string{}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	raw, _ := json.Marshal(m)
	return string(raw)
}

// says is the next text somebody writes. One in three repeats what was
// said before, so the statistics hold it, and one is as long as a text
// may be.
func (r *rehearsal) says() string {
	r.written++
	switch {
	case r.written == 7:
		s := r.needle + strings.Repeat(" 가장 긴 글", 3000)
		for len(s) > 32768 {
			s = s[:len(s)-len(" 가장 긴 글")]
		}
		return s
	case r.written%3 == 0:
		return r.needle + " ok"
	}
	return fmt.Sprintf("%s 말 %d 🙂\n둘째 줄 \"따옴표\"", r.needle, r.written)
}

// fill writes to every table through the api, n chat messages each way
// in each organization among them, and names what is read of it.
func (r *rehearsal) fill(c consumerClient, owner string, n int) {
	r.t.Helper()
	for _, name := range []string{"acme", "globex"} {
		slug := c.createOrg(owner, name)
		at := "/v1/orgs/" + slug
		invited := ask(c, http.MethodPost, at+"/invitations", owner, `{"role":"member"}`, http.StatusCreated)
		mia := c.register(field(r.t, invited, "token"), "mia-"+uniqueSuffix(r.t))
		awaitDelivery(r.t, r.url)
		bot := field(r.t, ask(c, http.MethodPost, at+"/registered-bots", mia, fields("name", "Scout", "soul", "Reads.", "isolation", "on_this_pc"), http.StatusCreated), "grn")
		botAt := at + "/registered-bots/" + bot[strings.LastIndex(bot, "/")+1:]
		ask(c, http.MethodPost, botAt+"/approval", owner, `{"soulVersion":1}`, http.StatusOK)
		awaitDelivery(r.t, r.url)
		credential := "bot " + field(r.t, ask(c, http.MethodPost, botAt+"/credential", mia, "", http.StatusCreated), "token")

		talks := r.place(c, owner, slug)
		var last string
		for i := range n {
			body := map[string]string{"to": talks, "body": r.says()}
			if i%5 == 1 {
				body["repliedTo"] = last
			}
			raw, err := json.Marshal(body)
			require.NoError(r.t, err)
			last = field(r.t, ask(c, http.MethodPost, at+"/chat/messages", owner, string(raw), http.StatusCreated), "id")
			// The bot answers by the machine listener, so its rows are
			// written here as the release before writes them.
			require.NoError(r.t, r.db.QueryRow(context.Background(), `INSERT INTO org_messages (org_grn, sender_grn, recipient_grn, body, replied_to)
				SELECT org_grn, recipient_grn, sender_grn, $2, id FROM org_messages WHERE id = $1 RETURNING id`, last, r.says()).Scan(&last))
		}
		ask(c, http.MethodPatch, at+"/chat/settings?with="+url.QueryEscape(talks), owner, fields("name", r.needle+" 이름"), http.StatusNoContent)

		for i := range 3 {
			ask(c, http.MethodPost, botAt+"/mail", owner, fields("body", r.says()), http.StatusCreated)
			if i == 0 {
				waiting := ask(c, http.MethodGet, botAt+"/mail", credential, "", http.StatusOK)
				ask(c, http.MethodPost, botAt+"/mail/"+first(r.t, waiting, "mail")+"/reply", credential, fields("body", r.says()), http.StatusCreated)
			}
			ask(c, http.MethodPost, at+"/mail", owner, fields("subject", r.needle+" 제목", "body", r.says()), http.StatusCreated)
		}
		seat := field(r.t, ask(c, http.MethodPost, at+"/seats", owner, `{"terms":{"name":"Desk","job":"Reads","instructions":"Read."}}`, http.StatusCreated), "id")
		ask(c, http.MethodPost, at+"/seats/"+seat[strings.LastIndex(seat, "/")+1:]+"/mail", mia, fields("body", r.says()), http.StatusCreated)
		team := field(r.t, ask(c, http.MethodPost, at+"/groups", owner, fields("name", "Ops"), http.StatusCreated), "grn")
		awaitDelivery(r.t, r.url)
		for i := range 2 {
			sent := field(r.t, ask(c, http.MethodPost, at+"/groups/"+team[strings.LastIndex(team, "/")+1:]+"/mail", mia, fields("body", r.says()), http.StatusCreated), "id")
			if i == 0 {
				ask(c, http.MethodPost, at+"/team-mail/"+sent+"/reply", owner, fields("body", r.says()), http.StatusCreated)
			}
		}
		// A bot's message to another bot goes by the machine listener,
		// so its rows are written here as every release writes them.
		for i, done := range []bool{false, true} {
			r.exec(`INSERT INTO messages (id, recipient_grn, sender_grn, idempotency_key, body, created_at)
				VALUES (replace(gen_random_uuid()::text, '-', ''), $1, $1, $2, $3, now())`, bot, strconv.Itoa(i), r.says())
			if done {
				r.exec(`UPDATE messages SET claim_id = 'c', claimed_at = now(), claim_expires_at = now(), completed_at = now(), body = NULL
					WHERE recipient_grn = $1 AND idempotency_key = $2`, bot, strconv.Itoa(i))
			}
		}

		adas, mias, bots := "ada of "+slug, "mia of "+slug, "bot of "+slug
		r.readers[adas], r.readers[mias], r.readers[bots] = owner, mia, credential
		r.reads[adas] = []string{
			at + "/chat", at + "/chat/messages?with=" + url.QueryEscape(talks), at + "/events", "/v1/me/bot-replies", "/v1/me/org-mail", "/v1/me/team-mail",
		}
		r.reads[mias] = []string{at + "/seat-mail", "/v1/me/org-mail", "/v1/me/team-replies"}
		r.reads[bots] = []string{botAt + "/mail"}
	}
	awaitDelivery(r.t, r.url)
}

// place places a bot on a cluster of the organization, whose owner may
// chat with it.
func (r *rehearsal) place(c consumerClient, owner, slug string) string {
	r.t.Helper()
	env := []string{
		"GARAM_FIXTURE_API_URL=" + c.base, "GARAM_FIXTURE_SESSION_TOKEN=" + owner, "GARAM_FIXTURE_ORG=" + slug,
		"GARAM_FIXTURE_DATABASE_URL=" + r.url,
	}
	code, minted := clusterFixture(r.t, r.cluster, env, "mint-token")
	require.Equal(r.t, 0, code, "%v", minted["error"])
	id := "desk-" + slug
	keptRelease(r.t, r.url, minted["cluster"].(string))
	raw, err := json.Marshal(map[string]any{"cluster": minted["cluster"], "id": id, "object": map[string]any{
		"apiVersion": "bot.garam.sh/v1alpha1", "kind": "Bot", "metadata": map[string]string{"namespace": "team-a", "name": id},
		"spec": map[string]any{"persona": map[string]string{"role": "Reviewer"}, "agent": map[string]string{"harness": "claude-code", "auth": "subscription"}},
	}})
	require.NoError(r.t, err)
	file := filepath.Join(r.t.TempDir(), "declaration.json")
	require.NoError(r.t, os.WriteFile(file, raw, 0o600))
	code, placed := clusterFixture(r.t, r.cluster, env, "declare", file)
	require.Equal(r.t, 0, code, "%v", placed)
	awaitDelivery(r.t, r.url)
	return "grn:" + slug + "/iam/bot/" + id
}

// first is the identifier of the first of a list.
func first(t *testing.T, body, list string) string {
	t.Helper()
	var got map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(body), &got))
	var items []struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(got[list], &items))
	require.NotEmpty(t, items)
	return items[0].ID
}

// everything is what each reader is answered, every page of it, and the
// bodies between bots as they are kept in plaintext.
func (r *rehearsal) everything(c consumerClient) map[string]any {
	r.t.Helper()
	out := map[string]any{}
	for _, who := range slices.Sorted(maps.Keys(r.reads)) {
		for _, path := range r.reads[who] {
			var pages []any
			for token := ""; ; {
				at := path
				if token != "" {
					sep := "?"
					if strings.Contains(at, "?") {
						sep = "&"
					}
					at += sep + "pageToken=" + url.QueryEscape(token)
				}
				var page map[string]any
				require.NoError(r.t, json.Unmarshal([]byte(ask(c, http.MethodGet, at, r.readers[who], "", http.StatusOK)), &page))
				token, _ = page["nextPageToken"].(string)
				delete(page, "nextPageToken")
				pages = append(pages, page)
				if token == "" {
					break
				}
			}
			raw, err := json.Marshal(pages)
			require.NoError(r.t, err)
			assert.Contains(r.t, string(raw), r.needle, "%s reads something at %s", who, strings.Split(path, "?")[0])
			out[who+" "+path] = pages
		}
	}
	return out
}

// same fails where a release is answered less than, or other than, was.
// A key only the later release answers is not looked at. It names where,
// and not what.
func same(t *testing.T, at string, was, is any) bool {
	t.Helper()
	switch was := was.(type) {
	case map[string]any:
		is, ok := is.(map[string]any)
		if !ok {
			return assert.Fail(t, "another answer at "+at)
		}
		for k, v := range was {
			if !same(t, at+"."+k, v, is[k]) {
				return false
			}
		}
		return true
	case []any:
		is, ok := is.([]any)
		if !ok || len(is) != len(was) {
			return assert.Fail(t, "another number of answers at "+at)
		}
		for i := range was {
			if !same(t, fmt.Sprintf("%s[%d]", at, i), was[i], is[i]) {
				return false
			}
		}
		return true
	}
	return was == is || assert.Fail(t, "another answer at "+at)
}

// schema is the number and the mark of the last migration.
func (r *rehearsal) schema() (int, bool) {
	r.t.Helper()
	var version int
	var dirty bool
	require.NoError(r.t, r.db.QueryRow(context.Background(), `SELECT version, dirty FROM schema_migrations`).Scan(&version, &dirty))
	return version, dirty
}

// migrator is golang-migrate's own tool over a release's migrations.
func (r *rehearsal) migrator(of release, do func(m *migrate.Migrate) error) error {
	r.t.Helper()
	m, err := migrate.New("file://"+of.migrations, r.url)
	require.NoError(r.t, err)
	defer func() { _, _ = m.Close() }()
	return do(m)
}

// numbers are the versions a release's migrations have.
func (of release) numbers(t *testing.T) []int {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(of.migrations, "*.up.sql"))
	require.NoError(t, err)
	out := make([]int, len(files))
	for i, f := range files {
		out[i], err = strconv.Atoi(strings.SplitN(filepath.Base(f), "_", 2)[0])
		require.NoError(t, err)
	}
	slices.Sort(out)
	return out
}

// interrupted kills a command while part of the rows it goes over is
// done: held is locked against it, so it waits there.
func (r *rehearsal) interrupted(of release, held string, begun string, args ...string) {
	r.t.Helper()
	free := r.holding(`LOCK TABLE ` + held + ` IN EXCLUSIVE MODE`)
	cmd := r.command(of, args...)
	require.NoError(r.t, cmd.Start())
	require.Eventually(r.t, func() bool { return r.count(begun) > 0 }, 30*time.Second, 5*time.Millisecond, "%v goes on", args)
	require.NoError(r.t, cmd.Process.Kill())
	_ = cmd.Wait()
	free()
	sealed, plain := r.forms()
	require.Positive(r.t, sealed, "%v was stopped before it did anything", args)
	require.Positive(r.t, plain, "%v was stopped after it did everything", args)
	r.t.Logf("%s was killed with %d rows sealed and %d in plaintext", strings.Join(args, " "), sealed, plain)
}

// forms counts the rows that are sealed and those in plaintext.
func (r *rehearsal) forms() (sealed, plain int) {
	r.t.Helper()
	for table := range messageTables {
		held := ""
		if table == "messages" {
			held = " AND completed_at IS NULL"
		}
		sealed += r.count(`SELECT count(*) FROM ` + table + ` WHERE key_version > 0`)
		plain += r.count(`SELECT count(*) FROM ` + table + ` WHERE key_version = 0` + held)
	}
	return sealed, plain
}

// kept answers how many places hold the needle: the rows of the tables,
// the statistics, and the files of the database.
func (r *rehearsal) kept() (rows, statistics, files int) {
	r.t.Helper()
	for table := range messageTables {
		rows += r.count(`SELECT count(*) FROM `+table+` t WHERE strpos(t::text, $1) > 0`, r.needle)
	}
	statistics = r.count(`SELECT count(*) FROM pg_stats
		WHERE strpos(coalesce(most_common_vals::text, '') || coalesce(histogram_bounds::text, ''), $1) > 0`, r.needle)
	r.exec(`CHECKPOINT`)
	var oid int
	require.NoError(r.t, r.db.QueryRow(context.Background(), `SELECT oid::int FROM pg_database WHERE datname = current_database()`).Scan(&oid))
	out, err := exec.Command("docker", "exec", r.container, "sh", "-c",
		`grep -rlaF -e "$1" "$PGDATA/base/$2" | wc -l`, "sh", r.needle, strconv.Itoa(oid)).Output()
	require.NoError(r.t, err)
	files, err = strconv.Atoi(strings.TrimSpace(string(out)))
	require.NoError(r.t, err)
	return rows, statistics, files
}

// logged is what the server wrote to its log since the rehearsal began.
func (r *rehearsal) logged() string {
	r.t.Helper()
	out, err := exec.Command("docker", "logs", "--since", r.since.UTC().Format(time.RFC3339Nano), r.container).CombinedOutput()
	require.NoError(r.t, err)
	return string(out)
}

var notRemoved = regexp.MustCompile(`(\d+) dead row versions cannot be removed yet`)

// vacuum writes a table anew and answers how many of its dead rows were
// kept for a transaction that may still read them.
func (r *rehearsal) vacuum(options, table string) int {
	r.t.Helper()
	*r.notices = nil
	r.exec(`VACUUM (` + options + `) ` + table)
	for _, n := range *r.notices {
		if m := notRemoved.FindStringSubmatch(n); m != nil {
			left, err := strconv.Atoi(m[1])
			require.NoError(r.t, err)
			return left
		}
	}
	r.t.Fatalf("VACUUM of %s said nothing of its dead rows", table)
	return 0
}

// TestRehearseMessages takes a made-up database of the release before
// through the migration and the sealing, stops it half way, goes on, and
// goes back, and compares what each release reads.
func TestRehearseMessages(t *testing.T) {
	ctx := context.Background()
	commit, container := os.Getenv("GARAM_REHEARSE_BEFORE"), os.Getenv("GARAM_TEST_DB_CONTAINER")
	require.NotEmpty(t, commit, "GARAM_REHEARSE_BEFORE names the release before; run make -C platform rehearse-messages")
	require.NotEmpty(t, container, "GARAM_TEST_DB_CONTAINER names the stack's postgres; run make -C platform rehearse-messages")
	before, after := releaseAt(t, commit), releaseIn(t, moduleRoot(t))
	added := after.numbers(t)
	last := before.numbers(t)
	require.Greater(t, len(added), len(last), "the releases are a migration apart")
	require.Equal(t, last, added[:len(last)], "the release before ships no migration of its own")
	from, previous, sealing := last[len(last)-1], added[len(added)-2], added[len(added)-1]

	r := &rehearsal{
		t: t, container: container, since: time.Now(), needle: "바늘" + uniqueSuffix(t), cluster: buildClusterFixture(t), notices: &[]string{},
		readers: map[string]string{}, reads: map[string][]string{},
	}
	fixtureBin := buildPrincipalFixture(t)
	code, stdout, stderr := fixture(t, fixtureBin, "prepare", "-contract", "1", "-server-url", os.Getenv("GARAM_TEST_DATABASE_URL"), "-migrations", before.migrations)
	require.Equal(t, 0, code, "prepare: %s", stderr)
	var p prepared
	require.NoError(t, json.Unmarshal([]byte(stdout), &p))
	r.url = p.DatabaseURL
	r.env = append([]string{"GARAM_DATABASE_URL=" + r.url, "HOME=" + t.TempDir()}, apiPolicyEnv(t)...)
	cfg, err := pgx.ParseConfig(r.url)
	require.NoError(t, err)
	cfg.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) { *r.notices = append(*r.notices, n.Message+" "+n.Detail) }
	r.db, err = pgx.ConnectConfig(ctx, cfg)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = r.db.Close(ctx)
		code, _, stderr := fixture(t, fixtureBin, "drop", "-contract", "1", "-server-url", os.Getenv("GARAM_TEST_DATABASE_URL"), "-database", p.Database)
		assert.Equal(t, 0, code, "drop: %s", stderr)
	})
	startPolicyFeed(t, before.bin, r.url)

	// The release before writes and reads.
	var was map[string]any
	r.serving(before, func(c consumerClient) {
		r.fill(c, p.Session.Token, 90)
		was = r.everything(c)
	})
	between := func() string {
		var said string
		require.NoError(t, r.db.QueryRow(ctx, `SELECT md5(string_agg(id || coalesce(body, ''), '' ORDER BY id)) FROM messages`).Scan(&said))
		return said
	}
	bots := between()
	r.exec(`ANALYZE`)
	rows, statistics, files := r.kept()
	require.Positive(t, rows)
	require.Positive(t, statistics, "the search finds what the statistics hold")
	require.Positive(t, files, "the search finds what the files hold")
	t.Logf("the release before wrote; the text is in %d rows, %d statistics and %d files", rows, statistics, files)

	// The migration, first against a table somebody reads.
	counted := strings.TrimSpace(r.must(after, "cowork", "check", "--count"))
	free := r.holding(`LOCK TABLE team_mail IN ACCESS SHARE MODE`)
	out, err := r.run(after, "migrate")
	free()
	require.Error(t, err, out)
	version, dirty := r.schema()
	require.Equal(t, []any{sealing, true}, []any{version, dirty}, "a migration that waited too long leaves its mark")
	require.NoError(t, r.migrator(after, func(m *migrate.Migrate) error { return m.Force(previous) }))
	r.must(after, "migrate")
	version, dirty = r.schema()
	require.Equal(t, []any{sealing, false}, []any{version, dirty})

	// The sealing, first refused by a constraint and then killed.
	r.exec(`ALTER TABLE org_mail ADD CONSTRAINT rehearsed CHECK (key_version = 0) NOT VALID`)
	require.Contains(t, r.must(after, "cowork", "seal"), "the sealing goes past an owner")
	out, err = r.run(after, "cowork", "check", "--before", counted)
	require.Error(t, err, "the check finds what the pass went by")
	require.Regexp(t, `(?m)^org_mail: 6 rows, 6 in plaintext, `, out)
	require.Contains(t, r.logged(), `violates check constraint "rehearsed"`, "the server logged the refusal")
	require.Contains(t, r.logged(), "Failing row contains", "and the row")
	assert.NotContains(t, r.logged(), r.needle, "without its text")
	r.exec(`ALTER TABLE org_mail DROP CONSTRAINT rehearsed`)
	r.must(after, "cowork", "unseal", "--messages")
	r.interrupted(after, "team_mail", `SELECT count(*) FROM org_messages WHERE key_version > 0`, "cowork", "seal")
	r.must(after, "cowork", "seal")
	checked := r.must(after, "cowork", "check", "--before", counted)
	for table := range messageTables {
		assert.Regexp(t, `(?m)^`+table+`: [1-9]\d* rows, 0 in plaintext, 0 do not open, `, checked)
	}

	// The release after reads the same.
	r.serving(after, func(c consumerClient) { same(t, "after the sealing", was, r.everything(c)) })

	// Nothing on the disk holds the text once the tables are written anew.
	free = r.holding(`SELECT count(*) FROM pg_class`)
	r.exec(`UPDATE org_mail SET sent_at = sent_at`)
	assert.Positive(t, r.vacuum("FULL, ANALYZE, VERBOSE", "org_mail"), "a transaction that reads on keeps dead rows")
	free()
	for table := range messageTables {
		// ANALYZE of a table without a row leaves the statistics it had.
		r.exec(`DELETE FROM pg_statistic WHERE starelid = $1::text::regclass`, table)
		assert.Zero(t, r.vacuum("FULL, ANALYZE, VERBOSE", table), table)
	}
	assert.Zero(t, r.vacuum("FULL, VERBOSE", "pg_statistic"))
	rows, statistics, files = r.kept()
	assert.Equal(t, []int{0, 0, 0}, []int{rows, statistics, files}, "rows, statistics and files that hold the text")

	// More is written, and the way back is refused until all is unsealed.
	r.serving(after, func(c consumerClient) {
		for path, body := range r.more() {
			who, at, _ := strings.Cut(path, " | ")
			ask(c, http.MethodPost, at, r.readers[who], body, http.StatusCreated)
		}
		was = r.everything(c)
	})
	down := func(m *migrate.Migrate) error { return m.Migrate(uint(from)) }
	require.ErrorContains(t, r.migrator(after, down), "garam cowork unseal --messages")
	version, dirty = r.schema()
	require.Equal(t, []any{previous, true}, []any{version, dirty})
	require.NoError(t, r.migrator(after, func(m *migrate.Migrate) error { return m.Force(sealing) }))
	r.interrupted(after, "team_mail", `SELECT count(*) FROM org_messages WHERE key_version = 0`, "cowork", "unseal", "--messages")
	r.must(after, "cowork", "unseal", "--messages")
	sealed, _ := r.forms()
	require.Zero(t, sealed)
	require.NoError(t, r.migrator(after, down))

	// The release before deploys and reads what both wrote.
	r.must(before, "migrate")
	version, dirty = r.schema()
	require.Equal(t, []any{from, false}, []any{version, dirty})
	assert.Equal(t, bots, between(), "what bots wrote to one another")
	r.serving(before, func(c consumerClient) { same(t, "after going back", r.everything(c), was) })
	assert.NotContains(t, r.logged(), r.needle, "the server logged no text")
}

// more is what is written under the new release: a request's body by who
// sends it and where.
func (r *rehearsal) more() map[string]string {
	out := map[string]string{}
	for who, paths := range r.reads {
		at, to, chats := strings.Cut(paths[min(1, len(paths)-1)], "?with=")
		if !chats {
			continue
		}
		other, err := url.QueryUnescape(to)
		require.NoError(r.t, err)
		out[who+" | "+at] = fields("to", other, "body", r.says())
	}
	return out
}
