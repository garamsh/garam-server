package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/dpop"
	"github.com/garamsh/garam-server/platform/internal/dpop/dpoptest"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam/lib/grn"
)

// A bot its organization runs makes a task for the one person whose
// turns it holds (ADR-0467 decision 10).

// newTaskAskerWorld is a card world whose organization's tasks are
// moved.
func newTaskAskerWorld(t *testing.T, name string) cardWorld {
	t.Helper()
	w := newCardWorld(t, name)
	execSQL(t, w.pool, `INSERT INTO task_moving (org_grn, moved_at) VALUES ($1, now())
		ON CONFLICT (org_grn) DO UPDATE SET moved_at = now()`, w.org.String())
	return w
}

type askedTask struct {
	ID          string `json:"id"`
	RequestedBy struct {
		ID string `json:"id"`
	} `json:"requestedBy"`
}

// sendTask has the bot send draft with a delegated token, and answers
// the status, the reason refused and the task.
func (w cardWorld) sendTask(draft map[string]any) (int, string, askedTask) {
	w.t.Helper()
	status, body := w.postDelegated("/v1/orgs/"+w.org.Identifier+"/tasks", draft)
	var made askedTask
	if status == http.StatusCreated {
		require.NoError(w.t, json.Unmarshal(body, &made))
	}
	return status, cardReason(body), made
}

// postDelegated has the bot post draft to path with a delegated token,
// and answers the status and the body.
func (w cardWorld) postDelegated(path string, draft map[string]any) (int, []byte) {
	w.t.Helper()
	key := dpoptest.NewKey(w.t)
	issued, err := w.issuer.IssueDelegation(context.Background(), identity.Delegation{
		Owner: w.org, Bot: w.bot, Scope: []string{org.ActionTaskWrite, org.ActionTaskRead, message.ActionSend},
		ClientID: w.instance.String(), Audience: cardAudience, KeyThumbprint: key.Thumbprint(w.t),
		Lifetime: signer.MaxDelegationLifetime,
	})
	require.NoError(w.t, err)
	raw, err := json.Marshal(draft)
	require.NoError(w.t, err)
	r, err := http.NewRequest(http.MethodPost, w.server.URL+path, bytes.NewReader(raw))
	require.NoError(w.t, err)
	r.Header.Set("Authorization", dpop.TokenType+" "+issued.Token)
	claims := dpoptest.Claims(r.Method, cardAudience+path, time.Now())
	claims["ath"] = dpop.TokenHash(issued.Token)
	r.Header.Set(dpop.Header, key.Sign(w.t, key.Header(w.t), claims))
	res, err := http.DefaultClient.Do(r)
	require.NoError(w.t, err)
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	require.NoError(w.t, err)
	return res.StatusCode, body
}

// A bot that confirmed its own work would ask for it (garam ADR-0481
// decision 8), so no token of it reaches the confirming.
func TestTaskAsker_ABotsTokenConfirmsNoTask(t *testing.T) {
	w := newTaskAskerWorld(t, "taskconfirm")
	w.alsoAsks(w.owner)
	status, reason, made := w.sendTask(ownTask())
	require.Equal(t, http.StatusCreated, status, reason)

	status, body := w.postDelegated("/v1/orgs/"+w.org.Identifier+"/tasks/"+made.ID+"/confirm",
		map[string]any{"version": 1})
	assert.Equal(t, http.StatusUnauthorized, status, string(body))
}

// ownTask is a task the bot gives itself.
func ownTask() map[string]any {
	return map[string]any{"id": uuid.NewString(), "title": "Look at it"}
}

func TestTaskAsker_TheOnePersonOfTheTurnsAskedForIt(t *testing.T) {
	w := newTaskAskerWorld(t, "taskasker")
	w.alsoAsks(w.owner)
	draft := ownTask()

	status, reason, made := w.sendTask(draft)
	require.Equal(t, http.StatusCreated, status, reason)
	assert.Equal(t, w.owner.String(), made.RequestedBy.ID)

	// The same draft sent again once the turn is over is the same task.
	execSQL(t, w.pool, `UPDATE bot_chat_turns SET completed_at = now()`)
	status, reason, again := w.sendTask(draft)
	require.Equal(t, http.StatusCreated, status, reason)
	assert.Equal(t, w.owner.String(), again.RequestedBy.ID)
}

func TestTaskAsker_ATaskForAPersonOutOfItIsAnsweredAgainWithThem(t *testing.T) {
	w := newTaskAskerWorld(t, "taskaway")
	// The bot is neither assignee nor requester of this one.
	draft := ownTask()
	sender := w.sender.String()
	draft["assignee"] = sender
	w.decisions.permit(w.bot, message.ActionSend)

	status, reason, made := w.sendTask(draft)
	require.Equal(t, http.StatusCreated, status, reason)
	assert.Equal(t, w.owner.String(), made.RequestedBy.ID)
	execSQL(t, w.pool, `UPDATE bot_chat_turns SET completed_at = now()`)
	status, reason, again := w.sendTask(draft)
	require.Equal(t, http.StatusCreated, status, reason)
	assert.Equal(t, w.owner.String(), again.RequestedBy.ID)
}

func TestTaskAsker_WithNoneOrTwoOrOneWhoLeftTheBotAsksItself(t *testing.T) {
	for name, arrange := range map[string]func(cardWorld){
		"no turn": func(w cardWorld) { execSQL(w.t, w.pool, `UPDATE bot_chat_turns SET completed_at = now()`) },
		"two":     func(w cardWorld) { w.alsoAsks(w.sender) },
		"suspended": func(w cardWorld) {
			execSQL(w.t, w.pool, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, w.owner.String())
		},
		"a bot wrote it": func(w cardWorld) {
			other, err := grn.Parse(registerBotRow(w.t, w.registrationWorld, "writer"))
			require.NoError(w.t, err)
			execSQL(w.t, w.pool, `UPDATE org_messages SET sender_grn = $1`, other.String())
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newTaskAskerWorld(t, "taskbot"+strings.ReplaceAll(name, " ", ""))
			arrange(w)

			// Nobody in a task it gives itself would be a person.
			status, reason, _ := w.sendTask(ownTask())
			assert.Equal(t, http.StatusBadRequest, status)
			assert.Equal(t, "task.no_person", reason)

			draft := ownTask()
			admin := w.admin.String()
			draft["assignee"] = admin
			w.decisions.permit(w.bot, message.ActionSend)
			status, reason, made := w.sendTask(draft)
			require.Equal(t, http.StatusCreated, status, reason)
			assert.Equal(t, w.bot.String(), made.RequestedBy.ID)
		})
	}
}
