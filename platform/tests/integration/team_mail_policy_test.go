//go:build policyservice

package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// TestDelegatedAuthorityPolicy_ATeamsMailGoesByWhatTheWriterMaySend has
// a member's bot receive for a team and write to another, through the
// routes, and an organization's forbids take each of the two away.
func TestDelegatedAuthorityPolicy_ATeamsMailGoesByWhatTheWriterMaySend(t *testing.T) {
	ctx := context.Background()
	w := newAccessWorld(t)
	orgs := orgpg.New(w.pool)
	ops := grn.New("acme", "group", "ops")
	require.NoError(t, orgs.CreateGroup(ctx, org.NewGroup(ops, "ops", orgRootGRN("acme"))))
	for _, member := range []grn.GRN{w.user("ada"), w.bot.GRN} {
		require.NoError(t, orgs.AddGroupMember(ctx, w.eng, member))
	}
	const groups = "/v1/orgs/acme/groups/"
	status, out := w.as("ada", http.MethodPatch, groups+"eng", map[string]any{"contact": contact.SeatOf(w.bot.GRN).String()})
	require.Equal(t, http.StatusOK, status, out)
	w.rp.deliver(t)

	own := "/v1/orgs/acme/registered-bots/" + w.bot.GRN.Identifier + "/mail"
	type piece struct{ ID, Body, Person string }
	waiting := func() map[string]piece {
		t.Helper()
		status, body := w.asBot(http.MethodGet, own+"?teamMail=true", nil, message.ActionSend)
		require.Equal(t, http.StatusOK, status, body)
		var got struct{ Mail []piece }
		require.NoError(t, json.Unmarshal([]byte(body), &got))
		found := map[string]piece{}
		for _, p := range got.Mail {
			found[p.Body] = p
		}
		return found
	}
	read := func(who string) string {
		t.Helper()
		status, out := w.as(who, http.MethodGet, "/v1/me/team-mail", nil)
		require.Equal(t, http.StatusOK, status, out)
		return fmt.Sprint(out)
	}
	send := func(body string) {
		t.Helper()
		status, out := w.as("dee", http.MethodPost, groups+"eng/mail", map[string]any{"body": body})
		require.Equal(t, http.StatusCreated, status, out)
	}

	send("first")
	send("second")
	first := waiting()["first"]
	assert.Equal(t, w.user("dee").String(), first.Person)
	assert.Contains(t, waiting(), "second")
	assert.NotContains(t, read("oli"), "first")
	status, body := w.asBot(http.MethodPost, own+"/"+first.ID+"/reply", map[string]any{"body": "answered"}, message.ActionSend)
	require.Equal(t, http.StatusCreated, status, body)
	status, out = w.as("dee", http.MethodGet, "/v1/me/team-replies", nil)
	require.Equal(t, http.StatusOK, status, out)
	assert.Contains(t, fmt.Sprint(out), "answered")

	status, body = w.asBot(http.MethodPost, groups+"ops/mail", map[string]any{"body": "from the bot"}, message.ActionSend)
	require.Equal(t, http.StatusCreated, status, body)
	assert.Contains(t, read("oli"), "from the bot")
	var sent struct{ ID string }
	require.NoError(t, json.Unmarshal([]byte(body), &sent))
	status, out = w.as("oli", http.MethodPost, "/v1/orgs/acme/team-mail/"+sent.ID+"/reply", map[string]any{"body": "from oli"})
	require.Equal(t, http.StatusCreated, status, out)
	assert.Contains(t, waiting(), "from oli")

	w.guards("hide-the-bot", fmt.Sprintf(`forbid (principal == Iam::User::%q, action == Iam::Action::"bot.read", resource == Iam::Bot::%q);`,
		w.user("dee").String(), w.bot.GRN.String()))
	w.guards("leave-ops-alone", fmt.Sprintf(`forbid (principal is Iam::Bot, action == Iam::Action::"message.send", resource == Iam::Team::%q);`, ops.String()))
	assert.EventuallyWithT(t, func(c *assert.CollectT) {
		status, _ := w.asBot(http.MethodPost, groups+"ops/mail", map[string]any{"body": "again"}, message.ActionSend)
		assert.Equal(c, http.StatusNotFound, status)
	}, 10*time.Second, 100*time.Millisecond)
	assert.NotContains(t, waiting(), "second", "a bot its writer may not write to any more")
	assert.Contains(t, read("oli"), "second")
	send("third")
	assert.NotContains(t, waiting(), "third")
	assert.Contains(t, read("oli"), "third")
}
