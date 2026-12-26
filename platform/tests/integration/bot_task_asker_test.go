package integration_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/grn"
	platformsdk "github.com/garamsh/garam/lib/platform-sdk-go"
)

// A bot its organization runs has no person to manage a task under no
// page, and takes whoever asked it in the chat (ADR-0434).

// newAskerWorld is a card world whose owner, a member, is permitted to
// make pages: a member's role holds document.read alone.
func newAskerWorld(t *testing.T, name string) cardWorld {
	t.Helper()
	w := newCardWorld(t, name)
	w.decisions.permit(w.owner, org.ActionDocumentWrite)
	return w
}

// makeTask has the bot make a task under no page, and answers the
// status, the reason refused and the page made.
func (w cardWorld) makeTask(scope ...string) (int, string, string) {
	w.t.Helper()
	if len(scope) == 0 {
		scope = []string{message.ActionSend, org.ActionDocumentWrite, org.ActionDocumentRead}
	}
	res, err := w.asCardBotWith(scope...).CreateCoworkTaskWithResponse(context.Background(),
		platformsdk.Org(w.org.Identifier), platformsdk.CoworkTaskDraft{Title: "Look at it"})
	require.NoError(w.t, err)
	var id string
	if res.JSON201 != nil {
		id = res.JSON201.Page
	}
	return res.StatusCode(), cardReason(res.Body), id
}

// noTask fails where the bot makes the task, or is refused for another
// reason than why.
func (w cardWorld) noTask(why string, scope ...string) {
	w.t.Helper()
	status, reason, _ := w.makeTask(scope...)
	assert.NotEqual(w.t, http.StatusCreated, status)
	assert.Equal(w.t, why, reason)
	var made int
	require.NoError(w.t, w.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM cowork_nodes WHERE org_grn = $1`, w.org.String()).Scan(&made))
	assert.Zero(w.t, made, "nothing is made")
}

// alsoAsks has who begin a turn beside the one in hand.
func (w cardWorld) alsoAsks(who grn.GRN) {
	w.t.Helper()
	ctx := context.Background()
	_, err := w.chats.Post(ctx, w.org, who.String(), false, chat.Draft{To: w.bot.String(), Body: "me too"})
	require.NoError(w.t, err)
	_, err = chat.PollTurn(ctx, w.chats, w.bot, "key-2", "", time.Second, 10*time.Millisecond, admitAll)
	require.NoError(w.t, err)
}

func TestBotTaskAsker_ManagesThePageAndAskedForTheTask(t *testing.T) {
	w := newAskerWorld(t, "asker")
	// Two turns of one person are one person's.
	w.alsoAsks(w.owner)

	status, reason, id := w.makeTask()
	require.Equal(t, http.StatusCreated, status, reason)

	rows, err := w.pool.Query(context.Background(),
		`SELECT recipient_grn, role FROM cowork_shares WHERE node_id = $1`, id)
	require.NoError(t, err)
	shares := map[string]string{}
	for rows.Next() {
		var who, role string
		require.NoError(t, rows.Scan(&who, &role))
		shares[who] = role
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, map[string]string{w.owner.String(): "manage", w.bot.String(): "edit"}, shares)

	tasks, err := w.docs.Tasks(context.Background(), w.org, w.owner.String(), []string{id})
	require.NoError(t, err)
	require.Len(t, tasks, 1)
	assert.Equal(t, w.owner.String(), tasks[0].Task.RequestedBy)
	assert.Equal(t, w.bot.String(), tasks[0].Task.Assignee)
	var author string
	require.NoError(t, w.pool.QueryRow(context.Background(),
		`SELECT author_grn FROM cowork_nodes WHERE id = $1`, id).Scan(&author))
	assert.Equal(t, w.bot.String(), author, "the bot made it")
}

// lapse puts the lease of every claim in the past.
const lapse = `UPDATE bot_chat_turns SET claim_expires_at = now() - interval '1 hour'`

func TestBotChatTurn_PastItsLeaseStillAsksWithACardAndMakesATask(t *testing.T) {
	w := newAskerWorld(t, "outlived")
	execSQL(t, w.pool, lapse)

	status, reason := w.put(chooseDraft())
	assert.Equal(t, http.StatusNoContent, status, reason)
	status, reason, _ = w.makeTask()
	assert.Equal(t, http.StatusCreated, status, reason)
}

func TestBotChatTurn_HandedOutAgainIsOneTurn(t *testing.T) {
	w := newAskerWorld(t, "again")
	execSQL(t, w.pool, lapse)
	again, err := chat.PollTurn(context.Background(), w.chats, w.bot, "key-2", "", time.Second, 10*time.Millisecond, admitAll)
	require.NoError(t, err)
	require.Equal(t, w.turn.ID, again.ID)

	status, reason := w.put(chooseDraft())
	assert.Equal(t, http.StatusNoContent, status, reason)
	status, reason, _ = w.makeTask()
	assert.Equal(t, http.StatusCreated, status, reason)
}

func TestBotTaskAsker_WithNoChatTurnInHandNobodyIsTaken(t *testing.T) {
	for name, gone := range map[string]string{
		"ended":    `UPDATE bot_chat_turns SET completed_at = now()`,
		"answered": `UPDATE bot_chat_turns SET reply_id = message_id`,
		"stopped":  `UPDATE bot_chat_turns SET stopped_at = now()`,
		// A message that waits to be taken is no turn the bot holds.
		"unclaimed": `UPDATE bot_chat_turns SET claim_id = NULL, claim_holder = NULL, claim_expires_at = NULL`,
	} {
		t.Run(name, func(t *testing.T) {
			w := newAskerWorld(t, "gone"+name)
			execSQL(t, w.pool, lapse)
			execSQL(t, w.pool, gone)
			w.noTask("cowork.no_manager")
			status, reason := w.put(chooseDraft())
			assert.Equal(t, http.StatusConflict, status)
			assert.Equal(t, "chat.no_turn", reason)
		})
	}
}

// The person may be suspended between being read and the write.
func TestBotTaskAsker_TheWriteAsksWhetherThePersonIsActiveStill(t *testing.T) {
	w := newAskerWorld(t, "atwrite")
	execSQL(t, w.pool, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, w.owner.String())
	body := ""
	_, err := w.docs.MakeTask(context.Background(), w.org, w.bot.String(), document.TaskDraft{
		Page:     document.NodeDraft{Title: "Late", Kind: document.NodePage, Body: &body, Properties: document.Properties{}},
		Assignee: w.bot.String(), RequestedBy: w.owner.String(), Asker: w.owner.String(),
		Listed: []document.ShareDraft{
			{Recipient: w.owner.String(), Role: document.RoleManage},
			{Recipient: w.bot.String(), Role: document.RoleEdit},
		},
	})
	assert.ErrorIs(t, err, document.ErrAsker)
}

func TestBotTaskAsker_ATurnOfAnotherOrganizationIsNotCounted(t *testing.T) {
	w := newAskerWorld(t, "elsewhere")
	got, err := w.cards.Askers(context.Background(), grnOf("org", "elsewhere-other"), w.bot)
	require.NoError(t, err)
	assert.Empty(t, got)
	got, err = w.cards.Askers(context.Background(), w.org, w.bot)
	require.NoError(t, err)
	assert.Equal(t, []string{w.owner.String()}, got)
}

func TestBotTaskAsker_WithTurnsOfTwoPeopleNobodyIsTaken(t *testing.T) {
	w := newAskerWorld(t, "two")
	w.alsoAsks(w.sender)
	w.noTask("cowork.many_askers")
}

func TestBotTaskAsker_OneNoLongerAMemberIsNotTaken(t *testing.T) {
	w := newAskerWorld(t, "left")
	execSQL(t, w.pool, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, w.owner.String())
	w.noTask("cowork.asker")
}

func TestBotTaskAsker_ABotWhoWroteTheTurnIsNotTaken(t *testing.T) {
	w := newAskerWorld(t, "botasks")
	bot := registerBotRow(t, w.registrationWorld, "writer")
	other, err := grn.Parse(bot)
	require.NoError(t, err)
	w.decisions.permit(other, org.ActionDocumentWrite)
	execSQL(t, w.pool, `UPDATE org_messages SET sender_grn = $1`, other.String())
	w.noTask("cowork.asker")
}

func TestBotTaskAsker_OneWhoMayNotMakeAPageIsNotTaken(t *testing.T) {
	w := newCardWorld(t, "mayperson")
	w.noTask("cowork.asker")
}

func TestBotTaskAsker_ABotThatMayNotMakeAPageMakesNone(t *testing.T) {
	w := newAskerWorld(t, "maybot")
	status, _, _ := w.makeTask(message.ActionSend)
	assert.Equal(t, http.StatusForbidden, status, "a token not for pages")
	w.decisions.forbid(w.org, org.ActionDocumentWrite)
	status, _, _ = w.makeTask()
	assert.Equal(t, http.StatusForbidden, status)
}
