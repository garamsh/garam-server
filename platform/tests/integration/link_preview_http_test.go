package integration_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

const orgPreviews = "/v1/orgs/acme/links/preview"

// newPreviewHTTP is newServiceHTTP with Cowork read through the
// interface the base declares, as the served API has it.
func newPreviewHTTP(t *testing.T) *coworkHTTP {
	t.Helper()
	h := newServiceHTTP(t)
	h.api.WithService(orgservice.Cowork, h.store)
	return h
}

func pageLink(id string) string { return "grn:acme/iam/document/" + id }
func taskLink(id string) string { return "grn:acme/iam/task/" + id }
func copyLink(id string) string { return "grn:root/iam/document/" + id }

// previews is the state of each link and the title where it is read,
// after checking that they come back in the order asked.
func (h *coworkHTTP) previews(who, path string, links ...string) []string {
	h.t.Helper()
	status, _, body := h.do(who, http.MethodPost, path, map[string]any{"links": links})
	require.Equal(h.t, http.StatusOK, status, body)
	said := body["previews"].([]any)
	require.Len(h.t, said, len(links))
	out := make([]string, len(said))
	for i, p := range said {
		p := p.(map[string]any)
		require.Equal(h.t, links[i], p["link"])
		out[i] = p["state"].(string)
		if out[i] == "read" {
			require.NotEmpty(h.t, p["changedAt"])
			out[i] += " " + p["kind"].(string) + " " + p["title"].(string)
		} else {
			assert.NotContains(h.t, p, "title")
		}
	}
	return out
}

// A link answers what who asks may read of what it leads to, and a
// page that is not there answers as one they may not read.
func TestLinkPreview_ShowsWhatTheCallerMayReadAndNothingElse(t *testing.T) {
	h := newPreviewHTTP(t)
	status, _, body := h.do("ada", http.MethodPost, orgPreviews, map[string]any{"links": []string{pageLink(uuid.NewString())}})
	assert.Equal(t, http.StatusNotFound, status, "before the tasks are moved: %v", body)
	h.moveTasks(true)

	open := h.page("Menu", "page")["id"].(string)
	kept := h.page("Pay", "page")["id"].(string)
	gone := h.page("Old", "page")["id"].(string)
	status, _, body = h.do("ada", http.MethodDelete, "/v1/orgs/acme/cowork/nodes/"+gone, nil)
	require.Less(t, status, 300, body)
	torn := h.page("Torn", "page")["id"].(string)
	h.corrupt("cowork_nodes", "title_sealed", "id", torn)
	bob := grn.New(grn.RootOwner, user.ServiceType, "bob")
	h.decisions.forbidOn(bob, org.ActionDocumentRead, grn.New("acme", "document", kept))
	mine := h.task("ada", "Count", "bob")["id"].(string)
	theirs := h.task("ada", "Audit", "ada")["id"].(string)

	links := []string{
		pageLink(open), pageLink(open) + "#block=b1", pageLink(kept), pageLink(gone), pageLink(uuid.NewString()),
		"grn:globex/iam/document/" + open, taskLink(mine), taskLink(theirs), "https://example.test/x",
		"grn:acme/iam/bot/" + uuid.NewString() + "#message=m", pageLink(torn), pageLink("no-such-id"),
	}
	assert.Equal(t, []string{
		"read page Menu", "read page Menu", "hidden", "hidden", "hidden",
		"hidden", "read task Count", "hidden", "unavailable",
		"unavailable", "unavailable", "hidden",
	}, h.previews("bob", orgPreviews, links...))

	status, _, body = h.do("eve", http.MethodPost, orgPreviews, map[string]any{"links": []string{pageLink(open)}})
	assert.Equal(t, http.StatusForbidden, status, body)
	for name, links := range map[string][]string{
		"none":     {},
		"too many": strings.Fields(strings.Repeat(pageLink(open)+" ", 101)),
		"too long": {"https://" + strings.Repeat("a", 512)},
		"no link":  {"menu"},
	} {
		status, _, body := h.do("bob", http.MethodPost, orgPreviews, map[string]any{"links": links})
		assert.Equal(t, http.StatusBadRequest, status, "%s: %v", name, body)
	}

	h.turnCowork(false)
	assert.Equal(t, []string{"off", "off", "read task Count"},
		h.previews("bob", orgPreviews, pageLink(open), pageLink(uuid.NewString()), taskLink(mine)))
}

// A personal bot asks with its own credential, which names no scope,
// and reads the pages its owner may and the tasks it is in.
func TestLinkPreview_APersonalBotAsksForItsOwner(t *testing.T) {
	h := newPreviewHTTP(t)
	bot := h.serviceBot()
	h.moveTasks(true)
	page := h.page("Menu", "page")["id"].(string)
	status, _, made := h.do("ada", http.MethodPost, orgTasks, map[string]any{
		"id": uuid.NewString(), "title": "Count", "assignee": bot.String(),
	})
	require.Equal(t, http.StatusCreated, status, made)
	mine := made["id"].(string)
	theirs := h.task("bob", "Audit", "bob")["id"].(string)
	assert.Equal(t, []string{"read page Menu", "read task Count", "hidden"},
		h.previews("bot", orgPreviews, pageLink(page), taskLink(mine), taskLink(theirs)))
}

// A copy of a personal page is read by its owner and who it is shared
// with, and hidden from everybody else.
func TestLinkPreview_MyLinksAreTheCopiesSharedWithMe(t *testing.T) {
	ctx := context.Background()
	h := newPreviewHTTP(t)
	ada := h.user("ada")
	kept, err := h.store.PutCopy(ctx, ada, "n-1", document.CopyWrite{Name: "Diary", Body: "x"})
	require.NoError(t, err)
	_, err = h.store.SetCopyShares(ctx, ada, "n-1", []document.ShareDraft{{Recipient: h.user("bob"), Role: document.RoleComment}})
	require.NoError(t, err)
	const mine = "/v1/me/links/preview"
	links := []string{copyLink(kept.ID), pageLink(kept.ID), copyLink(uuid.NewString())}
	assert.Equal(t, []string{"read page Diary", "hidden", "hidden"}, h.previews("ada", mine, links...))
	assert.Equal(t, []string{"read page Diary", "hidden", "hidden"}, h.previews("bob", mine, links...))
	assert.Equal(t, []string{"hidden", "hidden", "hidden"}, h.previews("eve", mine, links...))
	private, err := h.store.PutCopy(ctx, ada, "n-2", document.CopyWrite{Name: "Bank", Body: "x"})
	require.NoError(t, err)
	assert.Equal(t, []string{"read page Bank"}, h.previews("ada", mine, copyLink(private.ID)))
	assert.Equal(t, []string{"hidden"}, h.previews("bob", mine, copyLink(private.ID)), "one not shared with bob")
	h.corrupt("cowork_copies", "name_sealed", "id", kept.ID)
	assert.Equal(t, []string{"unavailable"}, h.previews("ada", mine, copyLink(kept.ID)))
}

// A preview says of each page whether outside words are in it, under the
// spelling it was asked by.
func TestLinkPreview_APageSaysItsMark(t *testing.T) {
	w := newMarkWorld(t, "markpreview")
	theirs := w.page(w.marked(), document.NodeDraft{}).ID
	clean := w.page(w.person(w.owner), document.NodeDraft{}).ID
	asked := strings.ToUpper(theirs)
	held, err := w.docs.Previews(t.Context(), w.org, []string{asked, clean, uuid.NewString()})
	require.NoError(t, err)
	require.Len(t, held, 2)
	assert.True(t, held[asked].Outside)
	assert.Equal(t, "Plan", held[asked].Title)
	assert.False(t, held[clean].Outside)
}
