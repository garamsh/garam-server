package api_test

import (
	"context"
	"errors"
	"io"
	"iter"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/grn"
)

const readyExport, oldExport = "0190c0de-0000-7000-8000-000000000001", "0190c0de-0000-7000-8000-000000000002"

// heldExports is an orgexport.Service of the rows a test names, whose
// file is pieces.
type heldExports struct {
	rows   []orgexport.Export
	pieces [][]byte
	passed []orgexport.Item
	// between runs before each piece but the first.
	between func(number int)
	// refuses is what preparing answers.
	refuses error
	// did is what was asked for, and recorded whether the request's
	// writes are said to be of an operation.
	did      []string
	recorded bool
}

func (s *heldExports) Run(context.Context) {}

func (s *heldExports) Prepare(_ context.Context, _, by grn.GRN) (orgexport.Export, error) {
	if s.refuses != nil {
		return orgexport.Export{}, s.refuses
	}
	s.did = append(s.did, "prepare")
	return orgexport.Export{ID: readyExport, AskedBy: by, State: orgexport.Preparing, AskedAt: time.Now()}, nil
}

func (s *heldExports) List(_ context.Context, _ grn.GRN, f listfilter.Filter) ([]orgexport.Export, error) {
	s.did = append(s.did, "list")
	rows := s.rows
	for i, e := range rows {
		if e.ID == f.After.ID {
			rows = rows[i+1:]
			break
		}
	}
	return rows[:min(len(rows), f.Limit)], nil
}

func (s *heldExports) Get(_ context.Context, _ grn.GRN, id string) (orgexport.Export, error) {
	for _, e := range s.rows {
		if e.ID == id {
			return e, nil
		}
	}
	return orgexport.Export{}, orgexport.ErrNotFound
}

func (s *heldExports) Passed(context.Context, grn.GRN, string, listfilter.Filter) ([]orgexport.Item, error) {
	return s.passed, nil
}

func (s *heldExports) Cancel(_ context.Context, _ grn.GRN, id string) error {
	s.did = append(s.did, "cancel "+id)
	return orgexport.ErrState
}

func (s *heldExports) Delete(_ context.Context, _ grn.GRN, id string) error {
	s.did = append(s.did, "delete "+id)
	return nil
}

func (s *heldExports) Download(ctx context.Context, _, _ grn.GRN, id string, live func(context.Context) error) (iter.Seq2[[]byte, error], error) {
	s.did = append(s.did, "download "+id)
	s.recorded = orgchange.Requested(ctx)
	return func(yield func([]byte, error) bool) {
		for i, piece := range s.pieces {
			if i > 0 && s.between != nil {
				s.between(i)
			}
			if err := live(ctx); err != nil {
				yield(nil, err)
				return
			}
			if !yield(piece, nil) {
				return
			}
		}
	}, nil
}

// readTitles is a Cowork of the titles a test names, which gives a place
// to every piece.
type readTitles struct {
	document.NodeStore
	titles map[string]string
}

func (readTitles) HoldPiece(document.Way, grn.GRN, string, string) (func(), error) {
	return func() {}, nil
}

func (s readTitles) Trail(_ context.Context, _ grn.GRN, id string) ([]document.Crumb, error) {
	if s.titles[id] == "" {
		return nil, errors.New("the page does not open")
	}
	return []document.Crumb{{ID: "above", Title: "Above"}, {ID: id, Title: s.titles[id]}}, nil
}

// readTasks are tasks of the titles a test names, which Bea is in.
type readTasks struct {
	task.Repository
	titles map[string]string
}

func (readTasks) Open(context.Context, grn.GRN) error { return nil }

func (s readTasks) Those(_ context.Context, _ grn.GRN, viewer string, ids []string) ([]task.State, error) {
	if viewer != userGRNOf("bea").String() {
		return nil, errors.New("no such reader")
	}
	var out []task.State
	for _, id := range ids {
		if title := s.titles[id]; title != "" {
			t := task.State{ID: id}
			t.Head.Title = title
			out = append(out, t)
		}
	}
	return out, nil
}

// exportsFixture is an organization of the owners Ada and Bea, whose
// company data Ada prepared a file of.
type exportsFixture struct {
	*appFixture
	slug     string
	ada, bea *http.Cookie
	exports  *heldExports
}

func newExportsFixture(t *testing.T) *exportsFixture {
	t.Helper()
	f := newAppFixture(t)
	x := &exportsFixture{appFixture: f, ada: f.sessionCookieFor(t, "ada", "Ada"), bea: f.sessionCookieFor(t, "bea", "Bea")}
	x.slug = createOrg(t, x.fixture, x.ada, "seum")
	x.join(t, "bea", org.RoleOwner)
	x.answers(func(q policydecision.Question) (bool, error) {
		// A permit answers wherever one is not left out.
		return !q.WithoutPermits || q.Action == org.ActionOrgDelete && q.Resource == grn.Org(x.slug) &&
			(q.Subject == userGRNOf("ada") || q.Subject == userGRNOf("bea")), nil
	})
	at := time.Now().Add(-time.Hour)
	x.exports = &heldExports{pieces: [][]byte{[]byte("PK first "), []byte("second "), []byte("third")}, rows: []orgexport.Export{
		{ID: readyExport, AskedBy: userGRNOf("ada"), State: orgexport.Ready, AskedAt: at, StartedAt: &at, ReadyAt: &at, Size: 21, Passed: 2},
		{ID: oldExport, AskedBy: userGRNOf("gone"), State: orgexport.Deleted, AskedAt: at.Add(-time.Hour), StartedAt: &at, ReadyAt: &at, EndedAt: &at, Size: 7},
	}}
	x.server.WithOrgExports(x.exports).WithCowork(readTitles{titles: map[string]string{"a": "Budget", "b": "Not theirs"}})
	x.handler = apigen.HandlerWithOptions(x.server, apigen.StdHTTPServerOptions{
		ErrorHandlerFunc: api.BindingError, Middlewares: []apigen.MiddlewareFunc{api.RecordChanges},
	})
	x.signedIn(x.ada, time.Minute)
	x.signedIn(x.bea, time.Minute)
	return x
}

func (x *exportsFixture) join(t *testing.T, subject string, role org.Role) {
	t.Helper()
	require.NoError(t, x.orgs.AddMember(testCtx(t), org.NewMembership(grn.Org(x.slug), userGRNOf(subject), role)))
}

// signedIn has the person of cookie signed in ago.
func (x *exportsFixture) signedIn(cookie *http.Cookie, ago time.Duration) {
	x.sessions.byID[cookie.Value].SignedInAt = time.Now().Add(-ago)
}

func (x *exportsFixture) path(rest string) string { return "/orgs/" + x.slug + "/exports" + rest }

func TestOrgExports_AreAnOwnersInPerson(t *testing.T) {
	x := newExportsFixture(t)
	file := x.path("/" + readyExport + "/file")
	// ofKind is a session of Ada's as another kind of client holds it.
	ofKind := func(change func(*authn.Session)) string {
		cookie := x.sessionCookieFor(t, "kind-"+time.Now().Format(time.RFC3339Nano), "Ada")
		sess := x.sessions.byID[cookie.Value]
		sess.User, sess.SignedInAt = userGRNOf("ada"), time.Now()
		change(sess)
		return cookie.Value
	}
	commandLine := ofKind(func(s *authn.Session) { s.Kind = authn.SessionCLI })
	device := ofKind(func(s *authn.Session) { s.Kind, s.Key, s.Name = authn.SessionCLI, "thumbprint", "garam-desktop" })
	bots, err := x.issuer.IssueDelegated(userGRNOf("ada"), grn.New(x.slug, "bot", "tidy"), "https://garam.test/api", time.Minute)
	require.NoError(t, err)
	apps, err := x.issuer.IssueFor(userGRNOf("ada"), identity.AudienceCodehub)
	require.NoError(t, err)

	admin := x.sessionCookieFor(t, "admin", "Kim")
	x.join(t, "admin", org.RoleAdmin)
	stranger := x.sessionCookieFor(t, "stranger", "Lee")
	for _, cookie := range []*http.Cookie{admin, stranger} {
		x.signedIn(cookie, time.Minute)
	}

	ask := func(method, path string, change func(*http.Request)) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, versioned(path), nil)
		change(req)
		rec := httptest.NewRecorder()
		x.handler.ServeHTTP(rec, req)
		return rec
	}
	bearer := func(token string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
	}
	inCookie := func(token string) func(*http.Request) {
		return func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "garam_session", Value: token}) }
	}
	for name, change := range map[string]func(*http.Request){
		"the browser's own session as a bearer":     bearer(x.ada.Value),
		"the command line's session":                bearer(commandLine),
		"the desktop's or the phone's session":      bearer(device),
		"the command line's session in the cookie":  inCookie(commandLine),
		"a device's session in the cookie":          inCookie(device),
		"a bot's token":                             bearer(bots),
		"an app's token":                            bearer(apps.Token),
		"an operator's token":                       bearer("garam_ot_0123456789"),
		"an administrator whom a permit lets do it": inCookie(admin.Value),
		"somebody outside":                          inCookie(stranger.Value),
	} {
		for _, asked := range [][2]string{{"POST", x.path("")}, {"GET", file}} {
			rec := ask(asked[0], asked[1], change)
			assert.Equal(t, http.StatusForbidden, rec.Code, "%s: %s %s", name, asked[0], rec.Body.String())
			assert.NotContains(t, rec.Body.String(), "sign_in_again", name)
			assert.NotContains(t, rec.Body.String(), "PK", name)
		}
	}
	assert.Equal(t, http.StatusUnauthorized, ask("POST", x.path(""), func(*http.Request) {}).Code)
	assert.Empty(t, x.exports.did, "nothing was asked of the service")

	rec := x.do(t, "GET", file, "", x.bea)
	assert.Equal(t, http.StatusForbidden, rec.Code, "another owner")
	assert.Equal(t, http.StatusCreated, x.do(t, "POST", x.path(""), "", x.bea).Code)
	assert.Equal(t, http.StatusOK, x.do(t, "GET", file, "", x.ada).Code)
}

// TestOrgExports_AnyOwnerListsCancelsAndDeletes: in any session, however
// old its sign-in is, and an administrator does none of it.
func TestOrgExports_AnyOwnerListsCancelsAndDeletes(t *testing.T) {
	x := newExportsFixture(t)
	x.signedIn(x.bea, 30*24*time.Hour)
	x.sessions.byID[x.bea.Value].Kind = authn.SessionCLI

	list := decodeBody[apigen.OrgExportPage](t, x.do(t, "GET", x.path("?pageSize=1"), "", x.bea))
	require.Len(t, list.Exports, 1)
	e := list.Exports[0]
	assert.Equal(t, readyExport, e.Id)
	assert.Equal(t, apigen.OrgExportReady, e.State)
	assert.Equal(t, "Ada", *e.RequestedBy.Name)
	assert.EqualValues(t, 21, *e.Size)
	assert.EqualValues(t, 2, *e.PassedCount)
	assert.WithinDuration(t, e.ReadyAt.Add(3*24*time.Hour), *e.ExpiresAt, 0)
	require.NotNil(t, list.NextPageToken)
	last := decodeBody[apigen.OrgExportPage](t, x.do(t, "GET", x.path("?pageToken="+url.QueryEscape(*list.NextPageToken)), "", x.bea))
	require.Len(t, last.Exports, 1)
	assert.Nil(t, last.NextPageToken)
	gone := last.Exports[0]
	assert.Nil(t, gone.RequestedBy.Name, "whose account is erased")
	assert.NotNil(t, gone.DeletedAt)
	assert.Nil(t, gone.ExpiresAt)

	assert.Equal(t, http.StatusNoContent, x.do(t, "DELETE", x.path("/"+readyExport), "", x.bea).Code)
	refused := x.do(t, "POST", x.path("/"+readyExport+"/cancellation"), "", x.bea)
	assert.Equal(t, http.StatusConflict, refused.Code)
	assert.Equal(t, "org_export_state", reasonOf(t, refused))
	assert.Equal(t, []string{"list", "list", "delete " + readyExport, "cancel " + readyExport}, x.exports.did)

	admin := x.sessionCookieFor(t, "admin", "Kim")
	x.join(t, "admin", org.RoleAdmin)
	for _, asked := range [][2]string{
		{"GET", ""}, {"DELETE", "/" + readyExport}, {"POST", "/" + readyExport + "/cancellation"}, {"GET", "/" + readyExport + "/passed"},
	} {
		assert.Equal(t, http.StatusForbidden, x.do(t, asked[0], x.path(asked[1]), "", admin).Code, asked)
	}
	assert.Len(t, x.exports.did, 4)
}

func TestOrgExports_AskAnOldSignInForANewOne(t *testing.T) {
	x := newExportsFixture(t)
	file := x.path("/" + readyExport + "/file")
	x.signedIn(x.ada, 11*time.Minute)
	for _, asked := range [][2]string{{"POST", x.path("")}, {"GET", file}} {
		rec := x.do(t, asked[0], asked[1], "", x.ada)
		assert.Equal(t, http.StatusForbidden, rec.Code)
		assert.Equal(t, "sign_in_again", reasonOf(t, rec))
	}
	x.signedIn(x.bea, 11*time.Minute)
	assert.NotContains(t, x.do(t, "GET", file, "", x.bea).Body.String(), "sign_in_again", "who may not is not asked to")
	assert.Empty(t, x.exports.did)

	// One begun in time goes on past the ten minutes, and the next asks.
	x.signedIn(x.ada, 9*time.Minute)
	x.exports.between = func(int) { x.signedIn(x.ada, 20*time.Minute) }
	rec := x.do(t, "GET", file, "", x.ada)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "PK first second third", rec.Body.String())
	assert.Equal(t, http.StatusForbidden, x.do(t, "GET", file, "", x.ada).Code)
}

func TestOrgExports_ADownloadIsAnAttachmentAndIsRecorded(t *testing.T) {
	x := newExportsFixture(t)
	rec := x.do(t, "GET", x.path("/"+readyExport+"/file"), "", x.ada)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.True(t, x.exports.recorded, "the log is told which operation it is")
	h := rec.Header()
	assert.Equal(t, "application/zip", h.Get("Content-Type"))
	assert.Equal(t, "21", h.Get("Content-Length"))
	assert.Equal(t, "private, no-store", h.Get("Cache-Control"))
	assert.Equal(t, "nosniff", h.Get("X-Content-Type-Options"))
	assert.Empty(t, h.Get("Accept-Ranges"))
	assert.Equal(t, "attachment; filename=garam-company-data-"+time.Now().Add(-time.Hour).UTC().Format(time.DateOnly)+".zip", h.Get("Content-Disposition"))

	x.exports.did = nil
	head := x.do(t, "HEAD", x.path("/"+readyExport+"/file"), "", x.ada)
	assert.Equal(t, http.StatusOK, head.Code)
	assert.Equal(t, "21", head.Header().Get("Content-Length"))
	from := func(site string) *httptest.ResponseRecorder {
		linked := httptest.NewRequest("GET", versioned(x.path("/"+readyExport+"/file")), nil)
		linked.AddCookie(x.ada)
		linked.Header.Set("Sec-Fetch-Site", site)
		rec := httptest.NewRecorder()
		x.handler.ServeHTTP(rec, linked)
		return rec
	}
	for _, site := range []string{"cross-site", "same-site"} {
		refused := from(site)
		assert.Equal(t, http.StatusForbidden, refused.Code, site)
		assert.Equal(t, "other_site", reasonOf(t, refused), site)
	}
	assert.Empty(t, x.exports.did, "none is a download")
	for _, site := range []string{"same-origin", "none"} {
		assert.Equal(t, http.StatusOK, from(site).Code, site)
	}

	for id, want := range map[string]int{"0190c0de-0000-7000-8000-00000000ffff": http.StatusNotFound, oldExport: http.StatusForbidden} {
		assert.Equal(t, want, x.do(t, "GET", x.path("/"+id+"/file"), "", x.ada).Code)
	}
	x.exports.rows[1].AskedBy = userGRNOf("ada")
	ended := x.do(t, "GET", x.path("/"+oldExport+"/file"), "", x.ada)
	assert.Equal(t, http.StatusConflict, ended.Code)
	assert.Equal(t, "org_export_state", reasonOf(t, ended))
}

// TestOrgExports_ASignOutCutsTheDownload: the reader is told by a
// connection that ends short of the length it was given.
func TestOrgExports_ASignOutCutsTheDownload(t *testing.T) {
	x := newExportsFixture(t)
	x.exports.between = func(number int) {
		if number == 2 {
			assert.NoError(t, x.sessions.Delete(context.Background(), x.ada.Value))
		}
	}
	server := httptest.NewServer(x.handler)
	defer server.Close()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+versioned(x.path("/"+readyExport+"/file")), nil)
	require.NoError(t, err)
	req.AddCookie(x.ada)
	res, err := server.Client().Do(req)
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	got, err := io.ReadAll(res.Body)
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	assert.Equal(t, "PK first second ", string(got))
	assert.EqualValues(t, 21, res.ContentLength)
}

func TestOrgExports_SayWhyNoneIsPrepared(t *testing.T) {
	x := newExportsFixture(t)
	for reason, tc := range map[string]struct {
		err    error
		status int
		retry  string
	}{
		"org_export_preparing": {orgexport.ErrPreparing, http.StatusConflict, ""},
		"org_export_busy":      {orgexport.ErrBusy, http.StatusConflict, ""},
		"org_export_limit":     {&orgexport.LimitError{After: 90 * time.Minute}, http.StatusTooManyRequests, "5400"},
	} {
		x.exports.refuses = tc.err
		rec := x.do(t, "POST", x.path(""), "", x.ada)
		assert.Equal(t, tc.status, rec.Code, reason)
		assert.Equal(t, reason, reasonOf(t, rec))
		assert.Equal(t, tc.retry, rec.Header().Get("Retry-After"), reason)
	}

	x.server.WithOrgExports(nil)
	for _, asked := range [][2]string{
		{"GET", ""}, {"POST", ""}, {"DELETE", "/" + readyExport}, {"POST", "/" + readyExport + "/cancellation"},
		{"GET", "/" + readyExport + "/file"}, {"GET", "/" + readyExport + "/passed"},
	} {
		rec := x.do(t, asked[0], x.path(asked[1]), "", x.ada)
		assert.Equal(t, http.StatusConflict, rec.Code, asked)
		assert.Equal(t, "org_export_unconfigured", reasonOf(t, rec), asked)
	}
}

// TestOrgExports_NameWhatIsMissingByItsReadersRight: each thing has what
// opens it, and a title where the owner may read it.
func TestOrgExports_NameWhatIsMissingByItsReadersRight(t *testing.T) {
	x := newExportsFixture(t)
	asked := func(q policydecision.Question) (bool, error) {
		if q.Action == org.ActionDocumentRead {
			return q.Resource.Identifier != "b", nil
		}
		return true, nil
	}
	x.decisions.ExpectedCalls = nil
	x.answers(asked)
	page := grn.New(x.slug, "document", "a")
	x.exports.passed = []orgexport.Item{
		{Kind: orgexport.KindComment, ID: "c", On: page},
		{Kind: orgexport.KindComment, ID: "d", On: grn.New(x.slug, "task", "a")},
		{Kind: orgexport.KindDocument, ID: "b"},
		{Kind: orgexport.KindDocument, ID: "damaged"},
		{Kind: orgexport.KindFile, ID: "a"},
		{Kind: orgexport.KindTask, ID: "a"},
		{Kind: orgexport.KindTask, ID: "z"},
	}
	x.server.WithTasks(readTasks{titles: map[string]string{"a": "Pay rent"}})
	got := decodeBody[apigen.OrgExportPassedPage](t, x.do(t, "GET", x.path("/"+readyExport+"/passed"), "", x.bea))
	type said struct{ kind, link, title string }
	var all []said
	for _, p := range got.Passed {
		one := said{kind: string(p.Kind), link: *p.Link}
		if p.Title != nil {
			one.title = *p.Title
		}
		all = append(all, one)
	}
	in := func(rest string) string { return strings.TrimSuffix(page.String(), "document/a") + rest }
	assert.Equal(t, []said{
		{"comment", in("document/a#comment=c"), "Budget"}, {"comment", in("task/a#comment=d"), "Pay rent"},
		{"document", in("document/b"), ""}, {"document", in("document/damaged"), ""},
		{"file", in("document/a"), "Budget"}, {"task", in("task/a"), "Pay rent"}, {"task", in("task/z"), ""},
	}, all)
}
