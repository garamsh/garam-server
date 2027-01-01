package integration_test

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam/lib/grn"
)

// ownersOnly has the page be the owner's alone, whatever was asked about
// it before.
func (w *fencedOrg) ownersOnly(t *testing.T, id string) {
	t.Helper()
	listed := true
	_, err := w.skills.SetShares(context.Background(), w.org, w.owner.String(), id,
		[]document.ShareDraft{{Recipient: w.owner.String(), Role: document.RoleManage}}, &listed)
	require.NoError(t, err)
	for _, action := range []string{org.ActionDocumentManage, org.ActionDocumentRead} {
		w.decisions.forbidOn(w.admin, action, grn.New(w.org.Identifier, "document", id))
	}
}

// onceAsked has what happen after the first answer about action, and
// counts the answers.
func (w *fencedOrg) onceAsked(action string, what func()) *int {
	asked := 0
	w.decisions.told = func(qs []policydecision.Question) {
		if !slices.ContainsFunc(qs, func(q policydecision.Question) bool { return q.Action == action }) {
			return
		}
		if asked++; asked == 1 && what != nil {
			what()
		}
	}
	return &asked
}

// pageRight puts a page under another on the open seat's list, and
// answers both.
func (w *fencedOrg) pageRight(t *testing.T) (above, page string) {
	t.Helper()
	ctx := context.Background()
	top, err := w.skills.CreateNode(ctx, w.org, w.owner.String(), document.NodeDraft{Title: "Plans"})
	require.NoError(t, err)
	under, err := w.skills.CreateNode(ctx, w.org, w.owner.String(), document.NodeDraft{Title: "Next year", Parent: top.ID})
	require.NoError(t, err)
	right, err := w.seats.AddRight(ctx, w.org, w.open, seat.Right{Kind: seat.RightPage, Resource: under.ID, Role: "view"})
	require.NoError(t, err)
	w.right = right.ID
	return top.ID, under.ID
}

// The bot that takes a seat is given a page only where who confirmed it
// may give the page as it is shared by then, though nothing else of the
// organization was changed.
func TestOrgFence_APageSharedOtherwiseIsNotGivenAway(t *testing.T) {
	const route = "POST /v1/orgs/{org}/seat-requests/{request}/acceptance"
	accept := func(t *testing.T, meanwhile func(w *fencedOrg, above, page string)) (given, asked int) {
		w := newFencedOrg(t)
		above, page := w.pageRight(t)
		s, err := w.seats.Ask(context.Background(), w.org, w.open, w.admin, w.owner, 1, []string{w.right})
		require.NoError(t, err)
		w.asked = s.Request.ID
		w.carry(t)
		count := w.onceAsked(org.ActionDocumentManage, func() { meanwhile(w, above, page) })
		status, body := w.send(t, route, w.ownerCookie)
		require.Equal(t, http.StatusOK, status, body)
		require.NoError(t, w.pool.QueryRow(context.Background(),
			`SELECT count(*) FROM cowork_shares WHERE node_id = $1::uuid AND recipient_grn = (SELECT bot_grn FROM bot_seats WHERE grn = $2)`, page, w.open.String()).Scan(&given))
		return given, *count
	}
	given, asked := accept(t, func(*fencedOrg, string, string) {})
	assert.Equal(t, [2]int{1, 1}, [2]int{given, asked}, "the control: nothing was changed")
	given, asked = accept(t, func(w *fencedOrg, _, page string) { w.ownersOnly(t, page) })
	assert.Equal(t, [2]int{0, 2}, [2]int{given, asked}, "the page is shared otherwise")
	given, asked = accept(t, func(w *fencedOrg, above, page string) {
		w.ownersOnly(t, above)
		w.decisions.forbidOn(w.admin, org.ActionDocumentManage, grn.New(w.org.Identifier, "document", page))
	})
	assert.Equal(t, [2]int{0, 2}, [2]int{given, asked}, "the page above it is shared otherwise")
}

// Whoever confirms a page for a seat may give it by the time the request
// is written.
func TestOrgFence_APageSharedOtherwiseIsNotConfirmed(t *testing.T) {
	const route = "POST /v1/orgs/{org}/seat-requests"
	w := newFencedOrg(t)
	_, page := w.pageRight(t)
	w.carry(t)
	asked := w.onceAsked(org.ActionDocumentManage, func() { w.ownersOnly(t, page) })
	status, body := w.send(t, route, w.adminOnes)
	assert.Equal(t, http.StatusForbidden, status, body)
	assert.Equal(t, 2, *asked)

	control := newFencedOrg(t)
	control.pageRight(t)
	control.carry(t)
	status, body = control.send(t, route, control.adminOnes)
	assert.Less(t, status, 300, body)
}

// A skill is given to bots only by who may read its page by then.
func TestOrgFence_ASkillWhosePageIsSharedOtherwiseIsNotApplied(t *testing.T) {
	const route = "POST /v1/orgs/{org}/skills/{skill}/versions"
	w := newFencedOrg(t)
	asked := w.onceAsked(org.ActionDocumentRead, func() { w.ownersOnly(t, w.written) })
	status, body := w.send(t, route, w.adminOnes)
	assert.Equal(t, http.StatusNotFound, status, body)
	assert.Equal(t, 2, *asked)

	control := newFencedOrg(t)
	status, body = control.send(t, route, control.adminOnes)
	assert.Less(t, status, 300, body)
}
