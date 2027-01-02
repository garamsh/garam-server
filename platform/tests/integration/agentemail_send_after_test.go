package integration_test

import (
	"context"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	outboxmemory "github.com/garamsh/garam-server/platform/internal/agentemail/outbox/memory"
	agentemailpg "github.com/garamsh/garam-server/platform/internal/agentemail/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/seal"
	sealpg "github.com/garamsh/garam-server/platform/internal/seal/postgres"
	"github.com/garamsh/garam-server/platform/internal/task"
	taskpg "github.com/garamsh/garam-server/platform/internal/task/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// delayed asks a send that goes by itself while its domain is doubted,
// and sets the domain right again.
func (w *sendWorld) delayed() agentemail.Send {
	w.t.Helper()
	execSQL(w.t, w.pool, `UPDATE email_domains SET state = 'doubted'`)
	got := w.sent(w.making("kim@elsewhere.test"))
	require.Equal(w.t, agentemail.SendDelayed, got.State)
	require.Empty(w.t, got.Why)
	execSQL(w.t, w.pool, `UPDATE email_domains SET state = 'connected'`)
	return got
}

// rowsOf counts the rows of sends of a kind on one list.
func (w *sendWorld) rowsOf(owner grn.GRN, kind string) int {
	w.t.Helper()
	return w.count(`inbox_rows WHERE of_type = 'email_send' AND kind = '` + kind + `' AND owner_grn = '` +
		owner.String() + `'`)
}

func (w *sendWorld) advance(of agentemail.Send, permit agentemail.Permit) {
	w.t.Helper()
	_, _, err := w.sends.Advance(w.t.Context(), agentemail.DueSend{
		Org: w.a, Bot: w.cluster, ID: of.ID, Delayed: true, Permit: permit,
	})
	require.NoError(w.t, err)
}

// What was delayed of a bot that is switched off since does not go: it
// waits for the responsible person's press, as one asked to wait does.
func TestAgentEmailSend_HoldsForAPressWhatWasDelayedOfABotSwitchedOff(t *testing.T) {
	w := newSendWorld(t, roomy)
	send := w.delayed()

	w.advance(send, agentemail.PermitOff)

	got, err := w.sends.Get(t.Context(), w.a, w.cluster, send.ID)
	require.NoError(t, err)
	assert.Equal(t, agentemail.SendWaiting, got.State)
	assert.Equal(t, 1, w.rowsOf(w.ada, "request"))
	assert.Zero(t, w.count(`email_send_addresses WHERE counted_at IS NOT NULL`), "it counts when it is pressed")

	pressed, err := w.sends.Press(t.Context(), w.a, w.cluster, agentemail.Press{
		ID: send.ID, Person: w.ada, Kind: agentemail.PressSend, Revision: got.Revision,
	})
	require.NoError(t, err)
	assert.Equal(t, agentemail.SendSending, pressed.State)
}

// A send that was delayed and then does not go is told, though it never
// waited: nobody was there to see it.
func TestAgentEmailSend_TellsOfADelayedSendThatDidNotGo(t *testing.T) {
	for name, fail := range map[string]func(*sendWorld, agentemail.Send){
		"the policy refuses it": func(w *sendWorld, of agentemail.Send) { w.advance(of, agentemail.PermitRefused) },
		"its domain stops": func(w *sendWorld, of agentemail.Send) {
			execSQL(w.t, w.pool, `UPDATE email_domains SET state = 'stopped'`)
			w.advance(of, agentemail.PermitAllowed)
		},
		"its domain ends": func(w *sendWorld, _ agentemail.Send) {
			_, err := w.store.End(w.t.Context(), w.a, w.domain.ID, time.Now())
			require.NoError(w.t, err)
		},
		"the handing over fails": func(w *sendWorld, of agentemail.Send) {
			w.advance(of, agentemail.PermitAllowed)
			require.NoError(w.t, w.sends.Settle(w.t.Context(), w.a, of.Key, agentemail.SendFailed, ""))
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newSendWorld(t, roomy)
			send := w.delayed()

			fail(w, send)

			assert.Equal(t, 1, w.rowsOf(w.ada, "event"))
			assert.Equal(t, 1, w.rowsOf(w.cluster, "event"))
		})
	}
}

// Who answers for the bot has what asks for a press in their Inbox,
// however they came to answer.
func TestAgentEmailSend_MovesWhatAsksForAPressToWhoAnswersNow(t *testing.T) {
	w := newSendWorld(t, roomy)
	m := w.making("kim@elsewhere.test")
	m.Asking = agentemail.Asking{}
	w.sent(m)
	lost := w.sent(w.making("lee@elsewhere.test"))
	require.NoError(t, w.sends.Settle(t.Context(), w.a, lost.Key, agentemail.SendUnclear, ""))
	w.sent(w.making("sam@elsewhere.test"))
	require.Equal(t, 2, w.rowsOf(w.ada, "request"))

	execSQL(t, w.pool, `UPDATE bot_answerers SET person_grn = $1 WHERE bot_grn = $2`,
		w.owen.String(), w.cluster.String())

	assert.Equal(t, 2, w.rowsOf(w.owen, "request"))
	assert.Zero(t, w.rowsOf(w.ada, "request"))

	// A row written anew is moved too.
	execSQL(t, w.pool, `DELETE FROM bot_answerers`)
	execSQL(t, w.pool, `INSERT INTO bot_answerers (org_grn, bot_grn, person_grn) VALUES ($1, $2, $3)`,
		w.a.String(), w.cluster.String(), w.rae.String())
	assert.Equal(t, 2, w.rowsOf(w.rae, "request"))
}

// The list's check allows the rows of both of what came before and of
// sends.
func TestAgentEmailSend_LeavesTheInboxTheRowThatAnswersABot(t *testing.T) {
	w := newSendWorld(t, roomy)
	execSQL(t, w.pool, `INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, of_type, of_id)
		VALUES ($1, $2, 'event', $1, 'call', $3)`, w.cluster.String(), w.a.String(), uuid.New())
	m := w.making("kim@elsewhere.test")
	m.Asking = agentemail.Asking{}
	w.sent(m)
	assert.Equal(t, 1, w.rowsOf(w.ada, "request"))
}

// The row of a send is marked by no call of the Inbox, which shows none.
func TestAgentEmailSend_KeepsItsRowsFromTheInboxsMarks(t *testing.T) {
	w := newSendWorld(t, roomy)
	m := w.making("kim@elsewhere.test")
	m.Asking = agentemail.Asking{}
	w.sent(m)
	var row string
	require.NoError(t, w.pool.QueryRow(t.Context(),
		`SELECT id::text FROM inbox_rows WHERE of_type = 'email_send'`).Scan(&row))
	inbox := taskpg.New(sealpg.NewKeySpace(w.pool, spaceKeys(t)).Scoped(seal.Tasks))
	read := true

	// A row that is not there to mark may be refused or passed over.
	_ = inbox.Mark(context.Background(), w.a, w.ada.String(), []string{row}, task.InboxMarks{Read: &read, Done: &read})

	assert.Equal(t, 1, w.count(`inbox_rows WHERE of_type = 'email_send' AND read_at IS NULL AND done_at IS NULL`))
}

func TestAgentEmailHTTP_ABotSwitchedOffHasADelayedSendWaitAndAPressSendsIt(t *testing.T) {
	h := newEmailHTTP(t)
	outbox := outboxmemory.New()
	sends := agentemailpg.NewSends(h.p, keySpace(t, h.p),
		agentemail.SendLimits{Bot: 100, Org: 100, Deployment: 100}, stopAt, time.Now)
	out := &agentemail.Outbound{Sends: sends, Standing: sends, Outbox: outbox, Logger: slog.New(slog.DiscardHandler)}
	h.api.WithEmailSends(out)
	_, body := h.privateBot("allow", nil)
	press := func(id any, revision any) (int, map[string]any) {
		status, _, got := h.do("ada", http.MethodPost, privateSends+"/"+id.(string)+"/answer",
			map[string]any{"answer": "send", "revision": revision})
		return status, got
	}
	status, _, held := h.do("bot", http.MethodPost, privateSends, body("kim@elsewhere.test"))
	require.Equal(t, http.StatusCreated, status, held)
	execSQL(t, h.p, `UPDATE email_domains SET state = 'doubted'`)
	status, pressed := press(held["id"], held["revision"])
	require.Equal(t, http.StatusOK, status, pressed)
	require.Equal(t, "delayed", pressed["state"])
	execSQL(t, h.p, `UPDATE email_domains SET state = 'connected'`)
	_, err := botrecordpg.New(h.p).SetSwitch(t.Context(), h.acme, registration.NewBotGRN(h.acme, "private"), true)
	require.NoError(t, err)

	// One pass of the sweep runs and the next is an hour away.
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	out.Sweep(ctx, time.Hour, func(err error) { t.Error(err) })

	assert.Empty(t, outbox.Sent())
	var state string
	require.NoError(t, h.p.QueryRow(t.Context(), `SELECT state FROM email_sends`).Scan(&state))
	require.Equal(t, "waiting", state)
	// A registration's owner answers, whatever a row of the answerer says.
	execSQL(t, h.p, `INSERT INTO bot_answerers (org_grn, bot_grn, person_grn) VALUES ($1, $2, 'grn:root/iam/user/bob')`,
		h.acme.String(), registration.NewBotGRN(h.acme, "private").String())
	var bobs int
	require.NoError(t, h.p.QueryRow(t.Context(),
		`SELECT count(*) FROM inbox_rows WHERE owner_grn = 'grn:root/iam/user/bob'`).Scan(&bobs))
	assert.Zero(t, bobs)
	status, pressed = press(held["id"], held["revision"])
	require.Equal(t, http.StatusOK, status, pressed)
	assert.Equal(t, "sent", pressed["state"])
	assert.Len(t, outbox.Sent(), 1)
}

// Who asked in a send's run is kept with it.
func TestAgentEmailSend_KeepsWhoAskedInItsRun(t *testing.T) {
	w := newSendWorld(t, roomy)
	var run string
	require.NoError(t, w.pool.QueryRow(t.Context(), `INSERT INTO bot_runs (org_grn, bot_grn, kind, outside, by_person)
		VALUES ($1, $2, 'chat', false, false) RETURNING id::text`, w.a.String(), w.cluster.String()).Scan(&run))
	execSQL(t, w.pool, `INSERT INTO bot_run_askers (run_id, who_grn) VALUES ($1, $2)`, run, w.ada.String())
	m := w.making("kim@elsewhere.test")
	m.Asking = agentemail.Asking{Run: run}

	w.sent(m)

	got, err := w.sends.Get(t.Context(), w.a, w.cluster, m.Asked.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{w.ada.String()}, got.AskedBy)
}
