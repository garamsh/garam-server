package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"iter"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	accesslogpg "github.com/garamsh/garam-server/platform/internal/accesslog/postgres"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	botrunpg "github.com/garamsh/garam-server/platform/internal/botrun/postgres"
	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	operatorpg "github.com/garamsh/garam-server/platform/internal/operator/postgres"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/staffaccess"
	staffaccesspg "github.com/garamsh/garam-server/platform/internal/staffaccess/postgres"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// staffReadWorld is a staffWorld whose pages and files gina, a member of
// garam's staff, reads over the staff's routes. ivy is a member of
// nothing and no staff.
type staffReadWorld struct {
	staffWorld
	pages  *documentpg.Store
	server *httptest.Server
	gina   grn.GRN
	// held is asked before each piece of a file is read.
	held *beforePieces
	// tokens are the browser sessions of people, by name.
	tokens map[string]string
}

// beforePieces is a store of documents whose files do before ahead of
// each of their pieces.
type beforePieces struct {
	*documentpg.Store
	before func(n int)
}

func (b *beforePieces) File(ctx context.Context, org grn.GRN, id, reach string, version int) (document.File, error) {
	f, err := b.Store.File(ctx, org, id, reach, version)
	read, n := f.Read, 0
	f.Read = func(ctx context.Context, from, to int64) iter.Seq2[[]byte, error] {
		n++
		if b.before != nil {
			b.before(n)
		}
		return read(ctx, from, to)
	}
	return f, err
}

func newStaffReadWorld(t *testing.T, name string) *staffReadWorld {
	t.Helper()
	ctx := context.Background()
	files := filesIn(newFileStore(t))
	up := newUploadWorld(t, name, files)
	w := &staffReadWorld{staffWorld: staffWorldOf(t, up.registrationWorld), pages: up.store, gina: grnOf("user", name+"-gina"), tokens: map[string]string{}}
	ivy := grnOf("user", name+"-ivy")
	require.NoError(t, w.users.Create(ctx, user.New(w.gina, "Gina")))
	require.NoError(t, w.users.Create(ctx, user.New(ivy, "Ivy")))
	for who, g := range map[string]grn.GRN{"gina": w.gina, "ivy": ivy, "ada": w.owner} {
		w.tokens[who] = w.session(t, g)
	}
	reads, err := staffaccesspg.PoolToRead(ctx, w.pool.Config())
	require.NoError(t, err)
	t.Cleanup(reads.Close)
	w.held = &beforePieces{Store: documentpg.New(reads, yjsEngine(t), spaceKeys(t)).WithFiles(files)}
	srv := api.NewServer(userpg.New(w.pool), w.orgs, botpg.NewExecutionStore(w.pool), operatorpg.New(w.pool), nil,
		authnpg.NewSessionStore(w.pool), nil, nil, nil, nil, newCurrentDecisions(w.pool), nil,
		api.Config{SessionTTL: time.Hour, TokenURL: "https://machine.garam.test/oauth/token"}).
		WithCowork(w.pages).WithStaffReading(api.StaffReading{
		Readers: []grn.GRN{w.gina}, Readings: staffaccesspg.NewReadings(w.pool), Documents: w.held,
		Tasks: taskpg.New(w.held.Scoped(seal.Tasks)),
		Bots:  []api.BotSettings{botpg.New(reads, w.held), registrationpg.New(reads, w.held.Store), botrecordpg.New(reads)},
		Runs:  botrunpg.New(reads), Records: accesslogpg.New(reads),
	})
	mux := http.NewServeMux()
	srv.MountStaff(mux, api.RecoverPanics)
	w.server = httptest.NewServer(mux)
	t.Cleanup(w.server.Close)
	return w
}

func (w *staffReadWorld) session(t *testing.T, who grn.GRN) string {
	t.Helper()
	token, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, authnpg.NewSessionStore(w.pool).Create(context.Background(), token, authn.NewSession(who, 24*time.Hour)))
	return token
}

// page is a page of ada's under parent, shared as shares say.
func (w *staffReadWorld) page(t *testing.T, title, parent string, listedOnly bool, shares ...document.ShareDraft) string {
	t.Helper()
	ctx := context.Background()
	n, err := w.pages.CreateNode(ctx, w.org, w.owner.String(), document.NodeDraft{Title: title, Kind: document.NodePage, Parent: parent})
	require.NoError(t, err)
	_, err = w.pages.ChangeNode(ctx, w.org, w.owner.String(), n.ID, document.NodeChange{Version: n.Version, Body: new("The words of " + title + ".")})
	require.NoError(t, err)
	for _, s := range shares {
		execSQL(t, w.pool, `INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by, page_only) VALUES ($1, $2, $3, $4, $5)`,
			n.ID, s.Recipient, string(s.Role), w.owner.String(), s.PageOnly)
	}
	if listedOnly {
		execSQL(t, w.pool, `UPDATE cowork_nodes SET listed_only = true WHERE id = $1`, n.ID)
	}
	return n.ID
}

func (w *staffReadWorld) allowed(t *testing.T, scopes ...staffaccess.Scope) staffaccess.Grant {
	t.Helper()
	g, err := w.grants.Allow(context.Background(), w.org, w.owner, staffaccess.Request{Reason: "Pages are slow", Days: 1, Scopes: scopes})
	require.NoError(t, err)
	return g
}

// ask asks for path of the organization as who, and what change makes of
// it.
func (w *staffReadWorld) ask(t *testing.T, who, path string, change ...func(*http.Request)) (*http.Response, []byte, error) {
	t.Helper()
	if !strings.HasPrefix(path, "/v1/") {
		path = "/v1/staff/orgs/" + w.org.Identifier + path
	}
	req, err := http.NewRequest(http.MethodGet, w.server.URL+path, nil)
	require.NoError(t, err)
	if token := w.tokens[who]; token != "" {
		req.AddCookie(&http.Cookie{Name: "garam_session", Value: token})
	}
	for _, c := range change {
		c(req)
	}
	res, err := w.server.Client().Do(req)
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	said, err := io.ReadAll(res.Body)
	return res, said, err
}

// read asks as gina and reads the answer into out.
func (w *staffReadWorld) read(t *testing.T, path string, out any) {
	t.Helper()
	res, said, err := w.ask(t, "gina", path)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, res.StatusCode, "%s: %s", path, said)
	assert.Equal(t, "private, no-store", res.Header.Get("Cache-Control"))
	require.NoError(t, json.Unmarshal(said, out))
}

// refused asks for path and holds that the answer is a path's that does
// not exist.
func (w *staffReadWorld) refused(t *testing.T, who, path, why string, change ...func(*http.Request)) {
	t.Helper()
	res, said, err := w.ask(t, who, path, change...)
	require.NoError(t, err)
	assert.Equal(t, http.StatusNotFound, res.StatusCode, why)
	if res.Request.Method != http.MethodHead {
		assert.Equal(t, "404 page not found\n", string(said), why)
	}
	assert.Empty(t, res.Header.Get("Cache-Control"), why)
}

// lines are what was kept of what staff were answered, the first first.
func (w *staffReadWorld) lines(t *testing.T) []string {
	t.Helper()
	rows, err := w.pool.Query(context.Background(),
		`SELECT concat_ws(' ', staff_name, kind, item_grn, listed) FROM staff_reads WHERE org_grn = $1 AND staff_grn = $2 ORDER BY id`,
		w.org.String(), w.gina.String())
	require.NoError(t, err)
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return out
}

func mayRead(who grn.GRN) document.ShareDraft {
	return document.ShareDraft{Recipient: who.String(), Role: document.RoleView}
}

func byItself(d document.ShareDraft) document.ShareDraft {
	d.PageOnly = true
	return d
}

// What a team's grant opens, and the line of each answer.
func TestStaffRead_APageIsReadUnderAGrantAndEachAnswerIsALine(t *testing.T) {
	w := newStaffReadWorld(t, "staffreads")
	runbook := w.page(t, "Runbook", "", false, mayRead(w.team))
	_, err := w.pages.Comment(context.Background(), onPage(w.org, runbook), w.owner.String(), document.CommentDraft{Body: "Step 3 is old"}, document.CommentTelling{})
	require.NoError(t, err)
	g := w.allowed(t, staffaccess.Scope{Thing: w.team, Opens: staffaccess.Documents}, staffaccess.Scope{Thing: w.task, Opens: staffaccess.Task})

	var access struct {
		Open []struct{ Thing, Name, Opens, Grant string }
	}
	w.read(t, "/access", &access)
	require.Len(t, access.Open, 2)
	assert.ElementsMatch(t, []struct{ Thing, Name, Opens, Grant string }{
		{w.team.String(), "Support", "documents", g.ID}, {w.task.String(), "", "task", g.ID},
	}, access.Open)

	var list struct {
		Documents []struct{ ID, Kind, Title string }
	}
	w.read(t, "/groups/support/documents", &list)
	assert.Equal(t, []struct{ ID, Kind, Title string }{{runbook, "page", "Runbook"}}, list.Documents)

	var page struct {
		ID, Title, Text, Author string
		Links                   []string
	}
	w.read(t, "/documents/"+runbook, &page)
	assert.Equal(t, "Runbook", page.Title)
	assert.Contains(t, page.Text, "The words of Runbook.")
	assert.Equal(t, w.owner.String(), page.Author)

	var comments struct {
		Comments []struct{ Body, By string }
		Next     string
	}
	w.read(t, "/documents/"+runbook+"/comments", &comments)
	assert.Equal(t, []struct{ Body, By string }{{"Step 3 is old", w.owner.String()}}, comments.Comments)
	assert.Empty(t, comments.Next)

	var task struct {
		Task struct{ ID, Title, Assignee string }
	}
	w.read(t, "/tasks/"+w.task.Identifier, &task)
	assert.Equal(t, "Slow pages", task.Task.Title)
	assert.Equal(t, w.task.Identifier, task.Task.ID)

	document := "grn:" + w.org.Identifier + "/iam/document/" + runbook
	assert.Equal(t, []string{
		"Gina access " + w.org.String() + " 2",
		"Gina documents " + w.team.String() + " 1",
		"Gina document " + document,
		"Gina comments " + document + " 1",
		"Gina task " + w.task.String(),
	}, w.lines(t))

	// The line has the name they went by then.
	execSQL(t, w.pool, `UPDATE users SET nickname = 'Someone else' WHERE grn = $1`, w.gina.String())
	w.read(t, "/documents/"+runbook, &page)
	lines := w.lines(t)
	assert.Equal(t, "Gina task "+w.task.String(), lines[4])
	assert.Equal(t, "Someone else document "+document, lines[5])
}

// Nobody but staff in a browser, signed in today, with a grant that
// stands and opens that very thing, is answered anything but that there is
// no such path. No refusal is a line.
func TestStaffRead_EveryRefusalIsAPathThatIsNotThere(t *testing.T) {
	ctx := context.Background()
	w := newStaffReadWorld(t, "staffrefused")
	runbook := w.page(t, "Runbook", "", false, mayRead(w.team))
	plan := w.page(t, "Plan", "", false, mayRead(w.project))
	nobodys := w.page(t, "Nobody's", "", false)
	routes := []string{
		"/access", "/groups/support/documents", "/documents/" + runbook, "/documents/" + runbook + "/comments",
		"/documents/" + runbook + "/file", "/tasks/" + w.task.Identifier, "/projects/launch/documents", "/documents/" + plan,
	}
	none := func(why string, change ...func(*http.Request)) {
		t.Helper()
		for _, path := range routes {
			w.refused(t, "gina", path, why+" "+path, change...)
		}
	}
	none("no grant")

	g := w.allowed(t, staffaccess.Scope{Thing: w.team, Opens: staffaccess.Documents}, staffaccess.Scope{Thing: w.task, Opens: staffaccess.Task},
		staffaccess.Scope{Thing: w.project, Opens: staffaccess.Documents})
	for _, path := range routes {
		for _, who := range []string{"ivy", "ada", "nobody"} {
			w.refused(t, who, path, who+" is no staff")
		}
	}
	none("a bearer", func(r *http.Request) {
		r.Header.Del("Cookie")
		r.Header.Set("Authorization", "Bearer "+w.tokens["gina"])
	})
	none("another site's link", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") })
	none("a question of what there is", func(r *http.Request) { r.Method = http.MethodHead })
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions} {
		none("a "+method, func(r *http.Request) { r.Method = method })
	}
	// One page has one name, and its line that name.
	for _, name := range []string{strings.ToUpper(runbook), strings.ReplaceAll(runbook, "-", ""), "{" + runbook + "}", "urn:uuid:" + runbook} {
		for _, of := range []string{"", "/comments", "/file"} {
			w.refused(t, "gina", "/documents/"+url.PathEscape(name)+of, "another form of its name "+name+of)
		}
	}
	sessionIs := func(sql string) func() {
		execSQL(t, w.pool, sql, w.gina.String())
		return func() { w.tokens["gina"] = w.session(t, w.gina) }
	}
	back := sessionIs(`UPDATE sessions SET kind = 'cli' WHERE user_grn = $1`)
	none("a command line's session")
	back()
	execSQL(t, w.pool, `UPDATE sessions SET created_at = now() - interval '12 hours 1 minute' WHERE user_grn = $1`, w.gina.String())
	none("signed in yesterday")
	w.tokens["gina"] = w.session(t, w.gina)
	for _, path := range []string{"/documents/" + nobodys, "/documents/none", "/groups/none/documents", "/tasks/" + runbook, "/documents/" + w.task.Identifier} {
		w.refused(t, "gina", path, "not what is open "+path)
	}
	other := grnOf("org", "staffrefused2")
	execSQL(t, w.pool, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'Other', now(), now())`, other.String())
	w.refused(t, "gina", "/v1/staff/orgs/"+other.Identifier+"/documents/"+runbook, "another organization")
	assert.Empty(t, w.lines(t))

	// Each opens its own alone.
	narrow := func(scope staffaccess.Scope, opens ...string) {
		t.Helper()
		next, err := w.grants.Change(ctx, w.org, w.owner, g.ID, staffaccess.Request{Reason: "Less", Days: 1, Scopes: []staffaccess.Scope{scope}})
		require.NoError(t, err)
		g = next
		for _, path := range routes {
			if strings.HasSuffix(path, "/file") {
				continue
			}
			res, _, err := w.ask(t, "gina", path)
			require.NoError(t, err)
			want := http.StatusNotFound
			if slices.Contains(opens, path) {
				want = http.StatusOK
			}
			assert.Equal(t, want, res.StatusCode, "%s of %s: %s", scope.Opens, scope.Thing, path)
		}
	}
	narrow(staffaccess.Scope{Thing: w.task, Opens: staffaccess.Task}, "/access", "/tasks/"+w.task.Identifier)
	narrow(staffaccess.Scope{Thing: w.project, Opens: staffaccess.Documents}, "/access", "/projects/launch/documents", "/documents/"+plan)
	execSQL(t, w.pool, `UPDATE projects SET created_at = now() + interval '1 second' WHERE grn = $1`, w.project.String())
	none("a project made after the grant")
	narrow(staffaccess.Scope{Thing: w.team, Opens: staffaccess.Bots}, "/access")
	narrow(staffaccess.Scope{Thing: w.team, Opens: staffaccess.Documents}, "/access", "/groups/support/documents", "/documents/"+runbook,
		"/documents/"+runbook+"/comments")

	// A team made again is another one.
	execSQL(t, w.pool, `UPDATE groups SET created_at = now() + interval '1 second' WHERE grn = $1`, w.team.String())
	none("a team made after the grant")
	execSQL(t, w.pool, `UPDATE groups SET created_at = now() - interval '1 day' WHERE grn = $1`, w.team.String())
	w.read(t, "/documents/"+runbook, &struct{}{})

	var said struct{ Detail string }
	execSQL(t, w.pool, `UPDATE users SET nickname = 'gina@garam.example' WHERE grn = $1`, w.gina.String())
	res, body, err := w.ask(t, "gina", "/access")
	require.NoError(t, err)
	assert.Equal(t, http.StatusConflict, res.StatusCode)
	require.NoError(t, json.Unmarshal(body, &said))
	assert.Contains(t, said.Detail, "read under a name", "a line that names nobody tells a company nothing")
	execSQL(t, w.pool, `UPDATE users SET nickname = 'Gina' WHERE grn = $1`, w.gina.String())

	execSQL(t, w.pool, `INSERT INTO org_deletions (org_grn, confirmation, member_grns, expires_at) VALUES ($1, 'x', '{}', now() + interval '1 minute')`, w.org.String())
	none("an organization that is being deleted")
}

func TestStaffRead_AGrantThatEndedOpensNothingAtTheNextRequest(t *testing.T) {
	w := newStaffReadWorld(t, "staffended")
	runbook := w.page(t, "Runbook", "", false, mayRead(w.team))
	team := staffaccess.Scope{Thing: w.team, Opens: staffaccess.Documents}
	// There for longer than any grant here says it stands.
	execSQL(t, w.pool, `UPDATE groups SET created_at = now() - interval '30 days' WHERE grn = $1`, w.team.String())
	for why, end := range map[string]func(g staffaccess.Grant){
		"ended by an owner": func(g staffaccess.Grant) {
			require.NoError(t, w.grants.End(context.Background(), w.org, w.owner, g.ID))
		},
		"ended by itself": func(g staffaccess.Grant) { w.age(t, g.ID) },
	} {
		g := w.allowed(t, team)
		w.read(t, "/documents/"+runbook, &struct{}{})
		end(g)
		w.refused(t, "gina", "/documents/"+runbook, why)
		w.refused(t, "gina", "/groups/support/documents", why)

		// What is open says so, and so does the line of an answer that
		// was decided before the end.
		readings := staffaccesspg.NewReadings(w.pool)
		open, err := readings.Opened(t.Context(), w.org)
		require.NoError(t, err)
		assert.Empty(t, open, why)
		assert.ErrorIs(t, readings.Keep(t.Context(), staffaccess.Line{
			Org: w.org, Grant: g.ID, Staff: w.gina, Name: "Gina", Item: w.team, Kind: staffaccess.KindDocuments,
		}), staffaccess.ErrNotFound, why)
	}
}

// A line that is not written is no answer.
func TestStaffRead_WithoutItsLineNothingIsAnswered(t *testing.T) {
	w := newStaffReadWorld(t, "staffnoline")
	runbook := w.page(t, "Runbook", "", false, mayRead(w.team))
	w.allowed(t, staffaccess.Scope{Thing: w.team, Opens: staffaccess.Documents}, staffaccess.Scope{Thing: w.task, Opens: staffaccess.Task})
	file := uploadFile(t, w.pages, w.org, w.owner.String(), document.UploadDraft{Name: "log.txt"}, []byte("The words of the file"))
	execSQL(t, w.pool, `INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by) VALUES ($1, $2, 'view', $3)`, file.ID, w.team.String(), w.owner.String())
	execSQL(t, w.pool, `ALTER TABLE staff_reads ADD CONSTRAINT none CHECK (staff_name = '')`)
	t.Cleanup(func() { execSQL(t, w.pool, `ALTER TABLE staff_reads DROP CONSTRAINT none`) })
	for _, path := range []string{
		"/access", "/groups/support/documents", "/documents/" + runbook, "/documents/" + runbook + "/comments", "/documents/" + file.ID + "/file",
		"/tasks/" + w.task.Identifier,
	} {
		res, said, err := w.ask(t, "gina", path)
		require.NoError(t, err)
		assert.GreaterOrEqual(t, res.StatusCode, 500, path)
		for _, word := range []string{"Runbook", "words", "Slow", "Support"} {
			assert.NotContains(t, string(said), word, path)
		}
	}
}

// What a team is shared with, as the shares reach pages.
func TestStaffRead_ATeamOpensWhatIsSharedWithItByName(t *testing.T) {
	w := newStaffReadWorld(t, "staffreach")
	team, ada := mayRead(w.team), document.ShareDraft{Recipient: w.owner.String(), Role: document.RoleManage}
	top := w.page(t, "top", "", false, team)
	under := w.page(t, "under", top, false)
	listed := w.page(t, "listed", top, true, ada)
	underListed := w.page(t, "under listed", listed, false)
	again := w.page(t, "listed with the team", top, true, ada, team)
	underAgain := w.page(t, "under that", again, false)
	byPage := w.page(t, "by itself", "", false, byItself(team))
	underByPage := w.page(t, "under by itself", byPage, false)
	sharedUnderListed := w.page(t, "named under a list", listed, false, team)
	trashed := w.page(t, "trashed", top, false)
	_, err := w.pages.TrashNode(context.Background(), w.org, w.owner.String(), trashed, nil)
	require.NoError(t, err)
	tasked := w.page(t, "a task's title", top, false)
	execSQL(t, w.pool, `INSERT INTO cowork_tasks (node_id, moved_at) VALUES ($1, now())`, tasked)
	var memory string
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT id FROM cowork_nodes WHERE org_grn = $1 AND reserved = 'memory'`, w.org.String()).Scan(&memory))
	execSQL(t, w.pool, `INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by) VALUES ($1, $2, 'view', $3)`, memory, w.team.String(), w.owner.String())
	remembered := w.page(t, "remembered", "", false)
	execSQL(t, w.pool, `UPDATE cowork_nodes SET parent_id = $2 WHERE id = $1`, remembered, memory)
	another := w.page(t, "another team's", "", false, mayRead(w.project))
	w.allowed(t, staffaccess.Scope{Thing: w.team, Opens: staffaccess.Documents})

	open := []string{top, under, again, underAgain, byPage}
	slices.Sort(open)
	var list struct{ Documents []struct{ ID string } }
	w.read(t, "/groups/support/documents", &list)
	var got []string
	for _, d := range list.Documents {
		got = append(got, d.ID)
	}
	assert.Equal(t, open, got)
	for _, id := range open {
		w.read(t, "/documents/"+id, &struct{}{})
	}
	for why, id := range map[string]string{
		"listed without it": listed, "under a list without it": underListed, "under one shared alone": underByPage, "named under a list it is not on": sharedUnderListed,
		"in the trash": trashed, "a task": tasked, "a bot's memory": memory, "in a bot's memory": remembered, "another team's": another,
	} {
		w.refused(t, "gina", "/documents/"+id, why)
	}
}

// A list goes on after the page before it.
func TestStaffRead_AListGoesOn(t *testing.T) {
	w := newStaffReadWorld(t, "stafflong")
	top := w.page(t, "top", "", false, mayRead(w.team))
	for n := range 120 {
		_, err := w.pages.CreateNode(context.Background(), w.org, w.owner.String(),
			document.NodeDraft{Title: strconv.Itoa(n), Kind: document.NodePage, Parent: top})
		require.NoError(t, err)
	}
	w.allowed(t, staffaccess.Scope{Thing: w.team, Opens: staffaccess.Documents})
	seen := map[string]bool{}
	after := ""
	for _, want := range []int{100, 21} {
		var list struct {
			Documents []struct{ ID string }
			Next      string
		}
		w.read(t, "/groups/support/documents?after="+after, &list)
		assert.Len(t, list.Documents, want)
		for _, d := range list.Documents {
			seen[d.ID] = true
		}
		after = list.Next
	}
	assert.Len(t, seen, 121)
	assert.Empty(t, after)
	assert.Equal(t, []string{"Gina documents " + w.team.String() + " 100", "Gina documents " + w.team.String() + " 21"}, w.lines(t))

	for n := range 101 {
		_, err := w.pages.Comment(context.Background(), onPage(w.org, top), w.owner.String(), document.CommentDraft{Body: strconv.Itoa(n)}, document.CommentTelling{})
		require.NoError(t, err)
	}
	var said []string
	for after = ""; ; {
		var list struct {
			Comments []struct{ Body string }
			Next     string
		}
		w.read(t, "/documents/"+top+"/comments"+after, &list)
		for _, c := range list.Comments {
			said = append(said, c.Body)
		}
		if list.Next == "" {
			break
		}
		after = "?after=" + list.Next
	}
	require.Len(t, said, 101)
	assert.Equal(t, "0", said[0])
	assert.Equal(t, "100", said[100])
}

// A file is answered in pieces, and one being answered is cut within a
// piece once nothing opens it any more.
func TestStaffRead_AFileIsCutWithinAPiece(t *testing.T) {
	ctx := context.Background()
	w := newStaffReadWorld(t, "staffcut")
	data := randomBytes(3*pieceSize + 7)
	file := uploadFile(t, w.pages, w.org, w.owner.String(), document.UploadDraft{Name: "dump.bin"}, data)
	share := func() {
		execSQL(t, w.pool, `INSERT INTO cowork_shares (node_id, recipient_grn, role, shared_by) VALUES ($1, $2, 'view', $3)`, file.ID, w.team.String(), w.owner.String())
	}
	share()
	path := "/documents/" + file.ID + "/file"
	g := w.allowed(t, staffaccess.Scope{Thing: w.team, Opens: staffaccess.Documents})
	lines := 0
	w.held.before = func(n int) {
		if n == 1 {
			lines = len(w.lines(t))
		}
	}
	res, got, err := w.ask(t, "gina", path)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, res.StatusCode)
	assert.True(t, bytes.Equal(data, got))
	assert.Contains(t, res.Header.Get("Content-Disposition"), "dump.bin")
	assert.Equal(t, "application/octet-stream", res.Header.Get("Content-Type"))
	assert.Equal(t, 1, lines, "its line is there before the first of it is read")
	assert.Equal(t, []string{"Gina file grn:" + w.org.Identifier + "/iam/document/" + file.ID}, w.lines(t))

	// Another grant that opens it lets it go on, under a line of its own.
	second := w.allowed(t, staffaccess.Scope{Thing: w.team, Opens: staffaccess.Documents})
	w.held.before = func(n int) {
		if n == 2 {
			require.NoError(t, w.grants.End(ctx, w.org, w.owner, g.ID))
		}
	}
	res, got, err = w.ask(t, "gina", path)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, res.StatusCode)
	assert.True(t, bytes.Equal(data, got))
	rows, err := w.pool.Query(ctx, `SELECT grant_id::text FROM staff_reads WHERE org_grn = $1 ORDER BY id`, w.org.String())
	require.NoError(t, err)
	under, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	assert.Equal(t, []string{g.ID, g.ID, second.ID}, under)
	assert.Equal(t, w.lines(t)[0], w.lines(t)[2])
	g = second

	for why, end := range map[string]func(){
		"the grant is ended": func() {
			require.NoError(t, w.grants.End(ctx, w.org, w.owner, g.ID))
		},
		"the file is not shared with the team any more": func() { execSQL(t, w.pool, `DELETE FROM cowork_shares`) },
		"they signed out": func() { execSQL(t, w.pool, `DELETE FROM sessions WHERE user_grn = $1`, w.gina.String()) },
	} {
		w.held.before = func(n int) {
			if n == 2 {
				end()
			}
		}
		res, got, err := w.ask(t, "gina", path)
		assert.ErrorIs(t, err, io.ErrUnexpectedEOF, why)
		assert.Equal(t, strconv.Itoa(len(data)), res.Header.Get("Content-Length"), why)
		assert.Len(t, got, 2*pieceSize, why)
		w.held.before = nil
		w.refused(t, "gina", path, why)

		w.tokens["gina"] = w.session(t, w.gina)
		execSQL(t, w.pool, `DELETE FROM cowork_shares`)
		share()
		require.NoError(t, w.grants.End(ctx, w.org, w.owner, g.ID))
		g = w.allowed(t, staffaccess.Scope{Thing: w.team, Opens: staffaccess.Documents})
	}
}

// What staff read by changes nothing, whatever it is asked to.
func TestStaffRead_ItsConnectionsOnlyRead(t *testing.T) {
	p := pool(t)
	reads, err := staffaccesspg.PoolToRead(t.Context(), p.Config())
	require.NoError(t, err)
	t.Cleanup(reads.Close)
	_, err = reads.Exec(t.Context(), `DELETE FROM users`)
	assert.ErrorContains(t, err, "read-only transaction")
	var within string
	require.NoError(t, reads.QueryRow(t.Context(), `SHOW statement_timeout`).Scan(&within))
	assert.Equal(t, "30s", within, "and none of their statements runs on")
	assert.NotContains(t, p.Config().ConnConfig.RuntimeParams, "default_transaction_read_only", "the server's own go on writing")
}
