package integration_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	agentemailpg "github.com/garamsh/garam-server/platform/internal/agentemail/postgres"
	sourcememory "github.com/garamsh/garam-server/platform/internal/agentemail/source/memory"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	blobmemory "github.com/garamsh/garam-server/platform/internal/blob/memory"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// Who reads a bot's email is who its rows name, and no role is one of
// them (ADR-0482 decision 9), over the routes and the database.
func TestAgentEmailHTTP_ABotsThreadsAreReadByWhoItsRowsName(t *testing.T) {
	h := newEmailHTTP(t)
	clock := time.Now().Add(time.Minute)
	h.api.WithEmailReading(agentemailpg.NewSends(h.p, keySpace(t, h.p), roomy, stopAt,
		func() time.Time { return clock }))
	domain := h.connected("acme.example")
	status, _, on := h.do("ada", http.MethodPut, botEmailPath, turnOnBody(domain, 0))
	require.Equal(t, http.StatusOK, status, on)

	from := sourcememory.New(func() time.Time { return clock })
	room := &room{left: 1 << 30, limit: 1 << 30}
	inbox := agentemailpg.NewInbox(h.p, keySpace(t, h.p), blobmemory.New(), room, 20)
	taker := &agentemail.Taker{
		Source: from, Inbox: inbox, Lookup: func(string) ([]string, error) { return nil, nil },
		Limits: agentemail.Limits{PerAddress: 20, PerOrg: 100}, Now: func() time.Time { return clock },
	}
	take := &takeWorld{
		addressWorld: &addressWorld{
			emailWorld: &emailWorld{t: t, a: h.acme}, pool: h.p,
			cluster: grn.New(h.acme.Identifier, "bot", "support"),
		},
		source: from, taker: taker, inbox: inbox, clock: clock,
	}
	answer := emailConversation(t, take, withAttachment("one", "the plans"))
	// Past this no attachment is kept.
	room.left = 0
	clock = clock.Add(time.Minute)
	take.clock = clock
	answer("two", "Again", strings.Join([]string{
		"--b", "Content-Type: application/octet-stream", `Content-Disposition: attachment; filename="b.bin"`,
		"", "dropped", "--b--",
	}, "\r\n"), "Content-Type: multipart/mixed; boundary=b")

	threads := botEmailPath + "/threads"
	status, _, listed := h.do("ada", http.MethodGet, threads, nil)
	require.Equal(t, http.StatusOK, status, listed)
	require.Len(t, listed["threads"], 1)
	one := listed["threads"].([]any)[0].(map[string]any)
	assert.EqualValues(t, 2, one["count"])
	assert.Equal(t, false, one["waiting"])
	thread := threads + "/" + one["id"].(string)

	status, _, first := h.do("ada", http.MethodGet, thread+"?pageSize=1", nil)
	require.Equal(t, http.StatusOK, status, first)
	require.Len(t, first["emails"], 1)
	email := first["emails"].([]any)[0].(map[string]any)
	assert.Equal(t, "in", email["direction"])
	assert.Equal(t, false, email["spam"])
	attached := email["attachments"].([]any)[0].(map[string]any)
	assert.Equal(t, false, attached["kept"])
	assert.NotZero(t, attached["size"])
	require.NotEmpty(t, first["nextPageToken"])
	status, _, second := h.do("ada", http.MethodGet, thread+"?pageSize=1&pageToken="+first["nextPageToken"].(string), nil)
	require.Equal(t, http.StatusOK, status, second)
	require.Len(t, second["emails"], 1)
	after := second["emails"].([]any)[0].(map[string]any)
	assert.NotEqual(t, email["id"], after["id"])
	dropped := after["attachments"].([]any)[0].(map[string]any)
	assert.NotContains(t, dropped, "size", "of what was not stored")
	assert.Nil(t, second["nextPageToken"])

	reads := func(who string) bool {
		t.Helper()
		var seen []bool
		for _, path := range []string{threads, thread} {
			status, _, out := h.do(who, http.MethodGet, path, nil)
			require.Contains(t, []int{http.StatusOK, http.StatusForbidden, http.StatusNotFound}, status,
				"%s %s: %v", who, path, out)
			seen = append(seen, status == http.StatusOK)
		}
		require.Equal(t, seen[0], seen[1], who)
		return seen[0]
	}
	mo := grn.New(grn.RootOwner, user.ServiceType, "mo")
	require.NoError(t, userpg.New(h.db).Create(t.Context(), user.New(mo, "mo")))
	require.NoError(t, h.orgs.AddMember(t.Context(), org.NewMembership(h.acme, mo, org.RoleMember)))
	token, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, authnpg.NewSessionStore(h.db).Create(t.Context(), token, authn.NewSession(mo, time.Hour)))
	h.tokens["mo"] = token
	// bob is a plain member, mo another, eve of another organization.
	for who, want := range map[string]bool{"ada": true, "bob": false, "mo": false, "eve": false} {
		assert.Equal(t, want, reads(who), who)
	}

	team := grn.New(h.acme.Identifier, org.ServiceTypeGroup, "mail-readers")
	require.NoError(t, h.orgs.CreateGroup(t.Context(), org.NewGroup(team, "Mail readers", h.acme)))
	require.NoError(t, h.orgs.AddGroupMember(t.Context(), team, mo))
	body := turnOnBody(domain, int(on["version"].(float64)))
	body["responsible"], body["readers"] = "grn:root/iam/user/bob", []string{team.String()}
	status, _, changed := h.do("ada", http.MethodPut, botEmailPath, body)
	require.Equal(t, http.StatusOK, status, changed)
	// The owner who named another reads it no more: a role opens none.
	for who, want := range map[string]bool{"ada": false, "bob": true, "mo": true} {
		assert.Equal(t, want, reads(who), who)
	}

	execSQL(t, h.p, `UPDATE org_members SET suspended_at = now() WHERE user_grn = 'grn:root/iam/user/mo'`)
	assert.False(t, reads("mo"), "suspended")
	require.NoError(t, h.orgs.RemoveMember(t.Context(), h.acme, mustGRN(t, "grn:root/iam/user/bob"), org.RoleMember))
	assert.False(t, reads("bob"), "gone")
}
