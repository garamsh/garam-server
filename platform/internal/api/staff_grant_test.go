package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/staffaccess"
	"github.com/garamsh/garam/lib/grn"
)

const (
	oneGrant   = "0e5f6a10-0000-4000-8000-0000000000a1"
	otherGrant = "0e5f6a10-0000-4000-8000-0000000000a2"
	grantTask  = "0e5f6a10-0000-4000-8000-0000000000b1"
	hiddenTask = "0e5f6a10-0000-4000-8000-0000000000b2"
)

// heldGrants is a staffaccess.Grants of the rows a test names, which
// keeps what it was asked.
type heldGrants struct {
	rows    []staffaccess.Grant
	did     []string
	asked   []staffaccess.Request
	refuses error
}

func (g *heldGrants) make(what string, by grn.GRN, r staffaccess.Request) (staffaccess.Grant, error) {
	g.did, g.asked = append(g.did, what), append(g.asked, r)
	if g.refuses != nil {
		return staffaccess.Grant{}, g.refuses
	}
	at := time.Now()
	return staffaccess.Grant{ID: otherGrant, AllowedBy: by, Reason: r.Reason, StartedAt: at, EndsAt: at.AddDate(0, 0, r.Days), Active: true, Scopes: r.Scopes}, nil
}

func (g *heldGrants) Allow(_ context.Context, _, by grn.GRN, r staffaccess.Request) (staffaccess.Grant, error) {
	return g.make("allow", by, r)
}

func (g *heldGrants) Change(_ context.Context, _, by grn.GRN, id string, r staffaccess.Request) (staffaccess.Grant, error) {
	return g.make("change "+id, by, r)
}

func (g *heldGrants) End(_ context.Context, _, by grn.GRN, id string) error {
	g.did = append(g.did, "end "+id+" by "+by.Identifier)
	return g.refuses
}

func (g *heldGrants) List(_ context.Context, _ grn.GRN, f listfilter.Filter) ([]staffaccess.Grant, error) {
	rows := g.rows
	if !f.After.IsZero() {
		rows = rows[1:]
	}
	if f.Limit > 0 && len(rows) > f.Limit {
		rows = rows[:f.Limit]
	}
	return rows, nil
}

// grantsFixture is the company of an exportsFixture, whose owners allow
// garam's staff to read.
type grantsFixture struct {
	*exportsFixture
	grants *heldGrants
}

func newGrantsFixture(t *testing.T) *grantsFixture {
	t.Helper()
	x := &grantsFixture{exportsFixture: newExportsFixture(t), grants: &heldGrants{}}
	x.server.WithStaffGrants(x.grants)
	return x
}

func (x *grantsFixture) grantPath(rest string) string {
	return "/orgs/" + x.slug + "/staff-grants" + rest
}

const askTwoDocuments = `{"reason":"Pages are slow","days":3,"groups":[{"group":"design","opens":["documents","bots"]}]}`

func TestStaffGrants_AreAnOwnersInPerson(t *testing.T) {
	x := newGrantsFixture(t)
	program := x.sessionCookieFor(t, "program", "Ada")
	sess := x.sessions.byID[program.Value]
	sess.User, sess.SignedInAt, sess.Kind = userGRNOf("ada"), time.Now(), authn.SessionCLI
	admin, stranger := x.sessionCookieFor(t, "admin", "Kim"), x.sessionCookieFor(t, "stranger", "Lee")
	x.join(t, "admin", org.RoleAdmin)
	bots, err := x.issuer.IssueDelegated(userGRNOf("ada"), grn.New(x.slug, "bot", "tidy"), "https://garam.test/api", time.Minute)
	require.NoError(t, err)
	for _, cookie := range []*http.Cookie{admin, stranger} {
		x.signedIn(cookie, time.Minute)
	}
	ask := func(method, path string, change func(*http.Request)) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, versioned(path), strings.NewReader(askTwoDocuments))
		change(req)
		rec := httptest.NewRecorder()
		x.handler.ServeHTTP(rec, req)
		return rec
	}
	bearer := func(token string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
	}
	inCookie := func(c *http.Cookie) func(*http.Request) { return func(r *http.Request) { r.AddCookie(c) } }
	inPerson := [][2]string{{"POST", x.grantPath("")}, {"PUT", x.grantPath("/" + oneGrant)}}
	anySession := [][2]string{{"GET", x.grantPath("")}, {"DELETE", x.grantPath("/" + oneGrant)}}
	for name, who := range map[string]struct {
		change  func(*http.Request)
		refused [][2]string
	}{
		"the browser's own session as a bearer":     {bearer(x.ada.Value), inPerson},
		"a program's session in the cookie":         {inCookie(program), inPerson},
		"a bot's token":                             {bearer(bots), inPerson},
		"an administrator whom a permit lets do it": {inCookie(admin), append(inPerson, anySession...)},
		"somebody outside":                          {inCookie(stranger), append(inPerson, anySession...)},
	} {
		for _, asked := range who.refused {
			rec := ask(asked[0], asked[1], who.change)
			assert.Equal(t, http.StatusForbidden, rec.Code, "%s: %s %s", name, asked[0], rec.Body.String())
			assert.NotContains(t, rec.Body.String(), "sign_in_again", name)
		}
	}
	for _, asked := range append(inPerson, anySession...) {
		assert.Equal(t, http.StatusUnauthorized, ask(asked[0], asked[1], func(*http.Request) {}).Code)
	}
	assert.Empty(t, x.grants.did, "nothing was asked of the store")

	// An old sign-in allows nothing, and ends and lists all the same.
	x.signedIn(x.bea, 11*time.Minute)
	for _, asked := range inPerson {
		rec := ask(asked[0], asked[1], inCookie(x.bea))
		assert.Equal(t, http.StatusForbidden, rec.Code)
		assert.Equal(t, "sign_in_again", reasonOf(t, rec))
	}
	x.sessions.byID[x.bea.Value].Kind = authn.SessionCLI
	assert.Equal(t, http.StatusOK, ask("GET", x.grantPath(""), inCookie(x.bea)).Code)
	assert.Equal(t, http.StatusNoContent, ask("DELETE", x.grantPath("/"+oneGrant), inCookie(x.bea)).Code)
	assert.Equal(t, []string{"end " + oneGrant + " by bea"}, x.grants.did)
}

func TestStaffGrants_AllowsWhatIsNamedAndNothingElse(t *testing.T) {
	x := newGrantsFixture(t)

	rec := x.do(t, "POST", x.grantPath(""), `{"reason":"Pages are slow","days":7,
		"groups":[{"group":"design","opens":["documents","bots"]}],"projects":[{"project":"launch","opens":["bots"]}],
		"tasks":["`+strings.ToUpper(grantTask)+`"]}`, x.ada)

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	made := decodeBody[apigen.StaffGrant](t, rec)
	assert.Equal(t, apigen.StaffGrantActive, made.State)
	assert.Equal(t, "Ada", *made.AllowedBy.Name)
	assert.Equal(t, "Pages are slow", *made.Reason)
	assert.Nil(t, made.EndedAt)
	assert.Nil(t, made.EndedBy)
	require.Len(t, *made.Groups, 1)
	assert.Equal(t, []apigen.StaffGrantOpens{apigen.StaffGrantDocuments, apigen.StaffGrantBots}, (*made.Groups)[0].Opens)
	require.Len(t, *made.Projects, 1)
	assert.Equal(t, "launch", (*made.Projects)[0].Project)
	assert.Equal(t, []apigen.StaffGrantTask{{Id: grantTask}}, *made.Tasks)
	require.Len(t, x.grants.asked, 1)
	assert.Equal(t, staffaccess.Request{Reason: "Pages are slow", Days: 7, Scopes: []staffaccess.Scope{
		{Thing: grn.New(x.slug, "group", "design"), Opens: staffaccess.Documents},
		{Thing: grn.New(x.slug, "group", "design"), Opens: staffaccess.Bots},
		{Thing: grn.New(x.slug, "project", "launch"), Opens: staffaccess.Bots},
		{Thing: grn.New(x.slug, "task", grantTask), Opens: staffaccess.Task},
	}}, x.grants.asked[0])

	assert.Equal(t, http.StatusOK, x.do(t, "PUT", x.grantPath("/"+oneGrant), askTwoDocuments, x.ada).Code)
	assert.Equal(t, []string{"allow", "change " + oneGrant}, x.grants.did)
	x.grants.refuses = staffaccess.ErrOver
	rec = x.do(t, "PUT", x.grantPath("/"+oneGrant), askTwoDocuments, x.ada)
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, "staff_grant_over", reasonOf(t, rec))
}

func TestStaffGrants_RefusesWhatHasNoEndOrOpensNothing(t *testing.T) {
	x := newGrantsFixture(t)
	many := make([]apigen.StaffGrantGroup, 101)
	for i := range many {
		many[i] = apigen.StaffGrantGroup{Group: fmt.Sprintf("g%d", i), Opens: []apigen.StaffGrantOpens{apigen.StaffGrantBots}}
	}
	groups, err := json.Marshal(many)
	require.NoError(t, err)
	const design = `"groups":[{"group":"design","opens":["documents"]}]`
	for name, test := range map[string]struct {
		body   string
		status int
	}{
		"no end":                   {`{"reason":"why",` + design + `}`, 400},
		"a longer one":             {`{"reason":"why","days":30,` + design + `}`, 400},
		"no reason":                {`{"reason":" ","days":1,` + design + `}`, 400},
		"too long a reason":        {`{"reason":"` + strings.Repeat("가", 501) + `","days":1,` + design + `}`, 400},
		"nothing named":            {`{"reason":"why","days":1}`, 400},
		"opening nothing":          {`{"reason":"why","days":1,"groups":[{"group":"design","opens":[]}]}`, 400},
		"opening chats":            {`{"reason":"why","days":1,"groups":[{"group":"design","opens":["chats"]}]}`, 400},
		"a team opening its tasks": {`{"reason":"why","days":1,"groups":[{"group":"design","opens":["task"]}]}`, 400},
		"the same twice":           {`{"reason":"why","days":1,"groups":[{"group":"design","opens":["bots","bots"]}]}`, 400},
		"too many":                 {`{"reason":"why","days":1,"groups":` + string(groups) + `}`, 400},
		"no task's name":           {`{"reason":"why","days":1,"tasks":["t"]}`, 404},
	} {
		rec := x.do(t, "POST", x.grantPath(""), test.body, x.ada)
		assert.Equal(t, test.status, rec.Code, "%s: %s", name, rec.Body.String())
	}
	assert.Empty(t, x.grants.did)
	rec := x.do(t, "POST", x.grantPath(""), `{"reason":"`+strings.Repeat("가", 500)+`","days":1,`+design+`}`, x.ada)
	assert.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
}

func TestStaffGrants_ListsThoseThatEndedToo(t *testing.T) {
	x := newGrantsFixture(t)
	at := time.Now().Add(-time.Hour).Truncate(time.Microsecond)
	ended := at.Add(time.Minute)
	thing := func(serviceType, id string) grn.GRN { return grn.New(x.slug, serviceType, id) }
	require.NoError(t, x.orgs.CreateGroup(testCtx(t), &org.Group{GRN: thing("group", "design"), Organization: grn.Org(x.slug), Name: "Design"}))
	x.grants.rows = []staffaccess.Grant{
		{ID: oneGrant, AllowedBy: userGRNOf("ada"), Reason: "first", StartedAt: at, EndsAt: at.AddDate(0, 0, 1), EndedAt: &ended, EndedBy: userGRNOf("bea"),
			Scopes: []staffaccess.Scope{{Thing: thing("group", "design"), Opens: staffaccess.Bots}, {Thing: thing("group", "gone"), Opens: staffaccess.Documents}}},
		{ID: otherGrant, AllowedBy: userGRNOf("gone"), Reason: "second", StartedAt: at.Add(-time.Hour), EndsAt: at.AddDate(0, 0, 3), EndedAt: &ended,
			Scopes: []staffaccess.Scope{{Thing: thing("task", hiddenTask), Opens: staffaccess.Task}}},
	}

	list := decodeBody[apigen.StaffGrantPage](t, x.do(t, "GET", x.grantPath("?pageSize=1"), "", x.ada))

	require.Len(t, list.Grants, 1)
	first := list.Grants[0]
	assert.Equal(t, apigen.StaffGrantEnded, first.State)
	assert.Equal(t, "Bea", *first.EndedBy.Name)
	assert.WithinDuration(t, ended, *first.EndedAt, 0)
	require.Len(t, *first.Groups, 2)
	assert.Equal(t, "Design", *(*first.Groups)[0].Name)
	assert.Nil(t, (*first.Groups)[1].Name)
	assert.Nil(t, first.Projects)
	assert.Nil(t, first.Tasks)
	require.NotNil(t, list.NextPageToken)
	last := decodeBody[apigen.StaffGrantPage](t, x.do(t, "GET", x.grantPath("?pageToken="+url.QueryEscape(*list.NextPageToken)), "", x.ada))
	require.Len(t, last.Grants, 1)
	assert.Nil(t, last.NextPageToken)
	assert.Nil(t, last.Grants[0].EndedBy, "garam ended it")
	assert.Nil(t, last.Grants[0].AllowedBy.Name)
	assert.Equal(t, []apigen.StaffGrantTask{{Id: hiddenTask}}, *last.Grants[0].Tasks, "one the caller may not read has no title")
}

// Where staff are offered no access nothing says that there is any, to
// whoever asks.
func TestStaffGrants_AreNotThereWhereNoneAreOffered(t *testing.T) {
	x := newGrantsFixture(t)
	x.server.WithStaffGrants(nil)
	for _, asked := range [][2]string{{"GET", ""}, {"POST", ""}, {"PUT", "/" + oneGrant}, {"DELETE", "/" + oneGrant}} {
		rec := x.do(t, asked[0], x.grantPath(asked[1]), askTwoDocuments, x.ada)
		assert.Equal(t, http.StatusNotFound, rec.Code, asked)
		assert.Equal(t, http.StatusNotFound, x.do(t, asked[0], x.grantPath(asked[1]), askTwoDocuments).Code, asked)
	}
}
