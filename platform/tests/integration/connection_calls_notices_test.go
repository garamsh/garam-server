package integration_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// notices counts who's rows of what is told of a connection.
func (w *callsWorld) notices(t *testing.T, who grn.GRN, notice connection.Notice) int {
	t.Helper()
	return w.count(t, `SELECT count(*) FROM inbox_rows WHERE owner_grn = $1 AND kind = 'event'
		AND of_type = 'connection_notice' AND notice = $2`, who.String(), string(notice))
}

// exec writes what a path of the platform would.
func (w *callsWorld) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	_, err := w.pool.Exec(context.Background(), query, args...)
	require.NoError(t, err)
}

// TestConnectionNotice_WhoAnsweredIsToldThatAnotherDoes holds ADR-0477
// decision 5: the one before is told, where an ask of theirs was open.
func TestConnectionNotice_WhoAnsweredIsToldThatAnotherDoes(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAsk)
	h := w.http(t)
	answer := func(who grn.GRN) {
		t.Helper()
		_, err := w.service.NameAnswerer(ctx, w.acme, w.bot, who)
		require.NoError(t, err)
	}

	answer(w.cal)
	assert.Zero(t, w.notices(t, w.bea, connection.NoticeAnswererChanged), "nothing was open")
	answer(w.bea)
	w.make(t, "create", `{}`)
	answer(w.bea)
	assert.Zero(t, w.notices(t, w.bea, connection.NoticeAnswererChanged), "nothing moved")
	answer(w.cal)
	assert.Equal(t, 1, w.notices(t, w.bea, connection.NoticeAnswererChanged))
	assert.Zero(t, w.notices(t, w.cal, connection.NoticeAnswererChanged))

	_, rows := h.inbox("bea", myInbox)
	require.Len(t, rows, 2, "the ask, which says nothing now, and the notice")
	row := rows[0]
	assert.Equal(t, "event", row["kind"])
	assert.Equal(t, w.bot.String(), row["link"])
	of := row["of"].(map[string]any)
	assert.Equal(t, "connection_notice", of["type"])
	assert.Equal(t, "answerer_changed", of["connectionNotice"])
	assert.Equal(t, "none", row["turn"])
	status, refused := h.markRows("bea", myInbox, map[string]any{"done": true}, row)
	require.Equal(t, http.StatusNoContent, status, refused)
	_, rows = h.inbox("bea", myInbox)
	assert.Len(t, rows, 1)
}

// TestConnectionNotice_AReachThatGrowsIsTold holds ADR-0477 decision 4:
// another account or more scopes tells who is named, and the same reach
// tells nobody.
func TestConnectionNotice_AReachThatGrowsIsTold(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAllow)
	h := w.http(t)
	told := []connection.Told{{Person: w.bea, Bot: w.bot}, {Person: grnOf("user", "gone"), Bot: w.bot}}
	again := func(account string) []grn.GRN {
		t.Helper()
		w.provider.extra = map[string]any{"account": map[string]any{"email": account}}
		location, err := w.service.Start(ctx, w.acme, w.ada, "called", "called", nil)
		require.NoError(t, err)
		state, code := w.provider.consent(t, location)
		flow, err := w.service.Take(ctx, w.ada, state)
		require.NoError(t, err)
		exchanged, err := w.service.Exchange(ctx, flow, state, code, "")
		require.NoError(t, err)
		bots, err := w.service.ReachedBots(ctx, exchanged)
		require.NoError(t, err)
		_, err = w.service.Keep(ctx, exchanged, told...)
		require.NoError(t, err)
		return bots
	}

	assert.Empty(t, again("ada@tracker.example"))
	assert.Zero(t, w.notices(t, w.bea, connection.NoticeAccountChanged))

	assert.Equal(t, []grn.GRN{w.bot}, again("eve@tracker.example"))
	assert.Equal(t, 1, w.notices(t, w.bea, connection.NoticeAccountChanged))
	assert.Zero(t, w.notices(t, grnOf("user", "gone"), connection.NoticeAccountChanged), "not of the organization")

	_, rows := h.inbox("bea", myInbox)
	require.Len(t, rows, 1)
	assert.Equal(t, "called", rows[0]["line"])
	assert.Equal(t, "account_changed", rows[0]["of"].(map[string]any)["connectionNotice"])
	body, _ := h.inbox("bea", myInbox)
	assert.Equal(t, float64(0), body["yours"])
	assert.Equal(t, float64(1), body["unread"])
}

// TestBotTools_AreThoseTheBotMayCallNow holds ADR-0477 decision 6: a
// forbid of the connection or of the tool leaves it out, and a bot
// switched off is listed none.
func TestBotTools_AreThoseTheBotMayCallNow(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAsk)
	names := func() []string {
		t.Helper()
		tools, err := w.calls.Tools(ctx, w.acme, w.bot, w.run)
		require.NoError(t, err)
		var out []string
		for _, tool := range tools {
			out = append(out, tool.Name)
		}
		return out
	}

	assert.Equal(t, []string{"called__create", "called__search"}, names())
	w.rules.blocked = []string{"called__create"}
	assert.Equal(t, []string{"called__search"}, names())
	w.rules.blocked = []string{"called"}
	assert.Empty(t, names())
	w.rules.blocked = nil
	_, err := botrecordpg.New(w.pool).SetSwitch(ctx, w.acme, w.bot, true)
	require.NoError(t, err)
	_, err = w.calls.Tools(ctx, w.acme, w.bot, w.run)
	assert.ErrorIs(t, err, connection.ErrBotOff)
}

// TestBotConnection_AskIsNotSetWhereNoInboxHoldsIt: an ask is answered
// in the Inbox, which an organization whose tasks have not moved lacks.
func TestBotConnection_AskIsNotSetWhereNoInboxHoldsIt(t *testing.T) {
	w := newCallsWorld(t, connection.ValueAllow)
	h := w.http(t)
	path := "/v1/orgs/" + w.acme.Identifier + "/bots/" + w.bot.Identifier + "/connections/called"

	h.moveTasks(false)
	status, _, body := h.do("ada", http.MethodPut, path, map[string]any{"value": "ask"})
	assert.Equal(t, http.StatusServiceUnavailable, status, body)
	assert.Equal(t, "cowork.tasks_moving", body["reason"])
	h.moveTasks(true)
	status, _, body = h.do("ada", http.MethodPut, path, map[string]any{"value": "ask"})
	assert.Equal(t, http.StatusOK, status, body)
}

// TestConnectionNotice_AdministratorsAreToldThatWhoConnectedLeft holds
// ADR-0477 decision 4: the organization's administrators are told whose
// account it still uses, and nobody else.
func TestConnectionNotice_AdministratorsAreToldThatWhoConnectedLeft(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAllow)
	h := w.http(t)
	orgs := orgpg.New(w.pool)
	member := func(name string, role org.Role) grn.GRN {
		t.Helper()
		who := grnOf("user", name)
		require.NoError(t, userpg.New(w.pool).Create(ctx, user.New(who, name)))
		require.NoError(t, orgs.AddMember(ctx, org.NewMembership(w.acme, who, role)))
		return who
	}
	admin, away := member("calls-admin", org.RoleAdmin), member("calls-away", org.RoleAdmin)
	w.exec(t, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, away.String())
	w.exec(t, `UPDATE connections SET connected_by = $1 WHERE name = 'called'`, w.cal.String())

	// Taken out and put back by one transaction, cal never left.
	tx, err := w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `CREATE TEMPORARY TABLE kept ON COMMIT DROP AS
		SELECT * FROM org_members WHERE user_grn = '`+w.cal.String()+`'`)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `DELETE FROM org_members WHERE user_grn = $1`, w.cal.String())
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `INSERT INTO org_members SELECT * FROM kept`)
	require.NoError(t, err)
	require.NoError(t, tx.Commit(ctx))
	assert.Zero(t, w.notices(t, admin, connection.NoticeConnectorLeft), "cal never left")

	require.NoError(t, orgs.RemoveMember(ctx, w.acme, w.cal, org.RoleMember))
	assert.Equal(t, 1, w.notices(t, admin, connection.NoticeConnectorLeft))
	assert.Equal(t, 1, w.notices(t, w.ada, connection.NoticeConnectorLeft), "an owner is one")
	for _, other := range []grn.GRN{w.bea, away, w.cal} {
		assert.Zero(t, w.notices(t, other, connection.NoticeConnectorLeft), other.String())
	}

	_, rows := h.inbox("ada", myInbox)
	require.Len(t, rows, 1)
	assert.Equal(t, "called", rows[0]["line"])
	assert.Equal(t, w.cal.String(), rows[0]["link"])
	assert.Equal(t, "connector_left", rows[0]["of"].(map[string]any)["connectionNotice"])
	from := rows[0]["from"].(map[string]any)
	assert.Equal(t, w.cal.String(), from["id"])
	assert.Equal(t, "out_of_org", from["standing"])
}

// TestConnectionNotice_ThatNobodyAnswersIsToldOnce holds ADR-0483
// decision 7, and that the notice goes once somebody answers.
func TestConnectionNotice_ThatNobodyAnswersIsToldOnce(t *testing.T) {
	ctx := context.Background()
	w := newCallsWorld(t, connection.ValueAsk)
	h := w.http(t)
	w.exec(t, `DELETE FROM bot_answerers WHERE bot_grn = $1`, w.bot.String())
	tell := func(name string) {
		t.Helper()
		require.NoError(t, w.service.NobodyAnswers(ctx, w.acme, name,
			[]connection.Told{{Person: w.bea, Bot: w.bot}, {Person: grnOf("user", "gone"), Bot: w.bot}}))
	}

	told := func() bool {
		t.Helper()
		got, err := w.service.NobodyAnswersTold(ctx, w.acme, w.bot)
		require.NoError(t, err)
		return got
	}

	assert.False(t, told())
	tell("called")
	assert.True(t, told())
	_, rows := h.inbox("bea", myInbox)
	require.Len(t, rows, 1)
	assert.Equal(t, "called", rows[0]["line"])
	assert.Equal(t, w.bot.String(), rows[0]["link"])
	assert.Equal(t, "nobody_answers", rows[0]["of"].(map[string]any)["connectionNotice"])
	status, refused := h.markRows("bea", myInbox, map[string]any{"done": true}, rows[0])
	require.Equal(t, http.StatusNoContent, status, refused)
	tell("called")
	assert.Equal(t, 1, w.notices(t, w.bea, connection.NoticeNobodyAnswers), "put away, it is not told again")
	assert.Zero(t, w.notices(t, grnOf("user", "gone"), connection.NoticeNobodyAnswers))

	_, err := w.service.NameAnswerer(ctx, w.acme, w.bot, w.cal)
	require.NoError(t, err)
	assert.Zero(t, w.notices(t, w.bea, connection.NoticeNobodyAnswers))
	assert.False(t, told(), "somebody answers since")
	w.exec(t, `DELETE FROM bot_answerers WHERE bot_grn = $1`, w.bot.String())
	tell("called")
	assert.Equal(t, 1, w.notices(t, w.bea, connection.NoticeNobodyAnswers), "told again")
}
