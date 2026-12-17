package api_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/audit"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// fakeEvents answers the send and change events it was given and
// remembers the page and the organization each read asked for.
type fakeEvents struct {
	sends   []audit.RecordedSend
	changes []audit.RecordedChange
	org     grn.GRN
	filter  listfilter.Filter
}

func (e *fakeEvents) ListSends(_ context.Context, o grn.GRN, f listfilter.Filter) ([]audit.RecordedSend, error) {
	e.org, e.filter = o, f
	return e.sends, nil
}

func (e *fakeEvents) ListChanges(_ context.Context, o grn.GRN, f listfilter.Filter) ([]audit.RecordedChange, error) {
	e.org, e.filter = o, f
	return e.changes, nil
}

// TestEventAudit_ReadsOnAuditRead reads both lists as a caller the
// policy service permits `iam:audit.read` and as one it does not, and
// holds that the permitted one gets what the store holds, refused
// refusals carrying no message, and the other is answered 403 before
// the store is asked.
func TestEventAudit_ReadsOnAuditRead(t *testing.T) {
	f := newFixture(t)
	events := &fakeEvents{}
	f.server.WithEventAudit(events)
	reader := f.sessionCookieFor(t, "reader-sub", "Reader")
	slug := createOrg(t, f, reader, "acme")
	member := f.sessionCookieFor(t, "member-sub", "Member")

	sender := grn.New(slug, "bot", "one")
	recipient := grn.New("globex", "bot", "two")
	stored := time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	at := stored.Add(time.Second)
	authorized, err := audit.ReconstructSend(sender, recipient, audit.DecisionAuthorized, "msg-1", stored, at)
	require.NoError(t, err)
	refused, err := audit.ReconstructSend(sender, recipient, audit.DecisionRefused, "", time.Time{}, at)
	require.NoError(t, err)
	events.sends = []audit.RecordedSend{authorized, refused}
	user1 := grn.New("root", user.ServiceType, "member-sub")
	added, err := audit.ReconstructChange(user1, audit.ChangeMemberAdded, "", "admin", at)
	require.NoError(t, err)
	events.changes = []audit.RecordedChange{added}

	f.permit(permission{grn.New("root", user.ServiceType, "reader-sub"), org.ActionAuditRead})

	rec := f.do(t, "GET", "/orgs/"+slug+"/send-events?pageSize=5&pageToken="+listfilter.At(at, "9").Token(), "", reader)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	sends := decodeBody[apigen.SendEventPage](t, rec).Events
	require.Len(t, sends, 2)
	assert.Equal(t, apigen.SendEventAuthorized, sends[0].Decision)
	require.NotNil(t, sends[0].MessageId)
	assert.Equal(t, "msg-1", *sends[0].MessageId)
	require.NotNil(t, sends[0].MessageCreatedAt)
	assert.True(t, stored.Equal(*sends[0].MessageCreatedAt))
	assert.Equal(t, apigen.SendEventRefused, sends[1].Decision)
	assert.Nil(t, sends[1].MessageId, "a refused send names no message")
	assert.Equal(t, listfilter.Filter{Limit: 6, After: listfilter.At(at, "9")}, events.filter,
		"the page the caller asked for reaches the store, one entry longer to tell whether another follows")
	assert.Nil(t, decodeBody[apigen.SendEventPage](t, rec).NextPageToken, "two events fill no page of five")

	assert.Equal(t, http.StatusBadRequest, f.do(t, "GET", "/orgs/"+slug+"/send-events?pageToken=nonsense", "", reader).Code,
		"a token no page answered is refused")
	assert.Equal(t, orgGRNOf(slug), events.org)

	rec = f.do(t, "GET", "/orgs/"+slug+"/change-events", "", reader)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	changes := decodeBody[apigen.ChangeEventPage](t, rec).Events
	require.Len(t, changes, 1)
	assert.Equal(t, apigen.ChangeEventMemberAdded, changes[0].Change)
	assert.Equal(t, user1.String(), changes[0].SubjectGrn)
	assert.Nil(t, changes[0].RoleBefore)
	require.NotNil(t, changes[0].RoleAfter)
	assert.Equal(t, "admin", *changes[0].RoleAfter)

	// A caller the policy service does not permit is refused, whatever
	// the store holds.
	events.org = grn.GRN{}
	for _, path := range []string{"/send-events", "/change-events"} {
		rec = f.do(t, "GET", "/orgs/"+slug+path, "", member)
		assert.Equal(t, http.StatusForbidden, rec.Code, path)
	}
	assert.Equal(t, grn.GRN{}, events.org, "a refused read never reaches the store")
}

// TestEventAudit_UnavailableWithoutAStore holds that a server wired
// with no event store answers the read unavailable and not empty.
func TestEventAudit_UnavailableWithoutAStore(t *testing.T) {
	f := newFixture(t)
	reader := f.sessionCookieFor(t, "reader-sub", "Reader")
	slug := createOrg(t, f, reader, "acme")
	f.permit(permission{grn.New("root", user.ServiceType, "reader-sub"), org.ActionAuditRead})
	rec := f.do(t, "GET", "/orgs/"+slug+"/send-events", "", reader)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
}
