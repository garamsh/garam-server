//go:build policyservice

package integration_test

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// TestBotSeatAPI_ItsTaskListTellsNothingOfWhatOneMayNotRead has the list
// of a seat's tasks hold those its reader may read, page by page, and
// nothing that says there are others: no short page, no token after the
// last of theirs, and none of the others named in one.
func TestBotSeatAPI_ItsTaskListTellsNothingOfWhatOneMayNotRead(t *testing.T) {
	w := newSeatHTTP(t)
	w.moving()
	w.defaultRole("view")
	address, seat := w.make("ada", nil)
	list := func(who, query string) ([]string, string) {
		out := w.ok(http.StatusOK, who, http.MethodGet, seat+"/tasks"+query, nil)
		for k := range out {
			assert.Contains(t, []string{"tasks", "nextPageToken"}, k)
		}
		ids := []string{}
		for _, task := range listed(out["tasks"]) {
			ids = append(ids, task["page"].(string))
		}
		next, _ := out["nextPageToken"].(string)
		return ids, next
	}
	give := func(title string, hidden bool) string {
		id := w.page(title, "page")["id"].(string)
		if hidden {
			w.listOnly(id)
		}
		status, out := w.assign("ada", id, address)
		require.Equal(t, http.StatusOK, status, out)
		return id
	}
	ids, next := list("dee", "")
	assert.Empty(t, ids)
	assert.Empty(t, next)

	h1 := give("Hidden 1", true)
	one := give("One", false)
	h2 := give("Hidden 2", true)
	two := give("Two", false)
	h3 := give("Hidden 3", true)
	require.Eventually(t, func() bool { ids, _ := list("dee", ""); return len(ids) == 2 }, 20*time.Second, 20*time.Millisecond)

	ids, next = list("ada", "")
	assert.Equal(t, []string{h3, two, h2, one, h1}, ids, "the latest move first")
	assert.Empty(t, next)
	ids, next = list("dee", "?pageSize=1")
	assert.Equal(t, []string{two}, ids, "a page is filled with what they may read")
	token, err := base64.RawURLEncoding.DecodeString(next)
	require.NoError(t, err)
	assert.Contains(t, string(token), two)
	for _, id := range []string{h1, h2, h3} {
		assert.NotContains(t, string(token), id)
	}
	ids, next = list("dee", "?pageSize=1&pageToken="+url.QueryEscape(next))
	assert.Equal(t, []string{one}, ids)
	assert.Empty(t, next, "what is left is not theirs to read")
	status, out := w.as("dee", http.MethodGet, seat+"/tasks?pageToken=x", nil)
	assert.Equal(t, http.StatusBadRequest, status, out)
	status, out = w.as("dee", http.MethodGet, acmeAPI+"/seats/nowhere/tasks", nil)
	assert.Equal(t, http.StatusNotFound, status, out)

	bot := w.accept("bob", w.ask("ada", address, "bob"))
	w.moved()
	w.leave(seat, bot)
	ids, _ = list("dee", "")
	assert.ElementsMatch(t, []string{two, one}, ids, "those of a bot that left are the seat's still")
}

// TestBotSeatAPI_ItsTaskListTakesNoTokenOrReaderItShouldNot has a token
// that was altered, or is another list's, be a place in this one and
// open no other, and has who may not read the list, and what is deleted,
// answer nothing.
func TestBotSeatAPI_ItsTaskListTakesNoTokenOrReaderItShouldNot(t *testing.T) {
	const globexAPI = "/v1/orgs/globex"
	w := newSeatHTTP(t)
	ctx, globex, orgs := t.Context(), orgRootGRN("globex"), orgpg.New(w.pool)
	require.NoError(t, orgs.CreateOrg(ctx, org.NewOrganization(globex, "globex")))
	require.NoError(t, orgs.AddMember(ctx, org.NewMembership(globex, w.user("ada"), org.RoleOwner)))
	w.rp.deliver(t)
	w.defaultRole("view")
	opened := func(api, name string) (address, path string) {
		out := w.ok(http.StatusCreated, "ada", http.MethodPost, api+"/seats", map[string]any{
			"terms": map[string]any{"name": name, "job": "", "instructions": "Read."},
		})
		g, err := grn.Parse(out["id"].(string))
		require.NoError(t, err)
		return out["id"].(string), api + "/seats/" + g.Identifier
	}
	give := func(api, title, address string) string {
		id := w.ok(http.StatusCreated, "ada", http.MethodPost, api+"/cowork/pages", map[string]any{"title": title, "kind": "page"})["id"].(string)
		w.ok(http.StatusOK, "ada", http.MethodPost, api+"/cowork/pages/"+id+"/task/moves", map[string]any{"move": "assign", "to": address, "over": ""})
		return id
	}
	list := func(who, seat, token string) (ids []string, next string) {
		out := w.ok(http.StatusOK, who, http.MethodGet, seat+"/tasks?pageSize=1&pageToken="+url.QueryEscape(token), nil)
		for _, task := range listed(out["tasks"]) {
			ids = append(ids, task["page"].(string))
		}
		next, _ = out["nextPageToken"].(string)
		return ids, next
	}
	address, seat := opened(acmeAPI, "Reviewer")
	beside, besideSeat := opened(acmeAPI, "Writer")
	far, farSeat := opened(globexAPI, "Reviewer")

	hidden := give(acmeAPI, "Hidden", address)
	w.listOnly(hidden)
	first := give(acmeAPI, "First", address)
	give(acmeAPI, "Beside, first", beside)
	give(globexAPI, "Far, first", far)
	give(acmeAPI, "Beside, last", beside)
	give(globexAPI, "Far, last", far)
	last := give(acmeAPI, "Last", address)
	require.Eventually(t, func() bool {
		return w.roleOf("dee", last) == "view" && w.roleOf("dee", first) == "view" && w.roleOf("dee", hidden) == ""
	}, 20*time.Second, 20*time.Millisecond)

	for name, from := range map[string]string{"another seat's": besideSeat, "another organization's": farSeat} {
		_, token := list("ada", from, "")
		require.NotEmpty(t, token, name)
		ids, next := list("dee", seat, token)
		assert.Equal(t, []string{first}, ids, "%s is a place between the two", name)
		assert.Empty(t, next, name)
	}
	ids, next := list("dee", seat, listfilter.At(time.Now().Add(time.Hour), last).Token())
	assert.Equal(t, []string{last}, ids)
	assert.NotEmpty(t, next)
	ids, next = list("dee", seat, listfilter.At(time.Unix(0, 0), hidden).Token())
	assert.Empty(t, ids)
	assert.Empty(t, next)
	for name, token := range map[string]string{
		"cut": next + "W", "no time": listfilter.Cursor{Key: "Last", ID: last}.Token(), "no pair": base64.RawURLEncoding.EncodeToString([]byte(`{}`)),
	} {
		status, out := w.as("dee", http.MethodGet, seat+"/tasks?pageToken="+url.QueryEscape(token), nil)
		assert.Equal(t, http.StatusBadRequest, status, "%s: %v", name, out)
	}
	status, _ := w.as("dee", http.MethodGet, farSeat+"/tasks", nil)
	assert.Equal(t, http.StatusForbidden, status, "of an organization they are not in")

	status, out := w.trash("ada", last)
	require.Less(t, status, 300, out)
	for _, who := range []string{"ada", "dee"} {
		ids, _ = list(who, seat, "")
		assert.Equal(t, []string{first}, ids, "one in the trash is not listed")
	}

	w.ok(http.StatusOK, "ada", http.MethodPut, acmeAPI+"/members/"+url.PathEscape(w.user("dee").String())+"/suspension", nil)
	status, out = w.as("dee", http.MethodGet, seat+"/tasks", nil)
	assert.Equal(t, http.StatusForbidden, status, out)
	w.ok(http.StatusNoContent, "ada", http.MethodDelete, seat+"?version=1", nil)
	status, out = w.as("ada", http.MethodGet, seat+"/tasks", nil)
	assert.Equal(t, http.StatusNotFound, status, out)
}
