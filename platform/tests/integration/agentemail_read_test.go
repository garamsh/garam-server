package integration_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	agentemailpg "github.com/garamsh/garam-server/platform/internal/agentemail/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
)

// readWorld is a take world whose email is read and sent from.
type readWorld struct {
	*takeWorld
	sends *agentemailpg.Sends
	from  uuid.UUID
}

func newReadWorld(t *testing.T) *readWorld {
	t.Helper()
	w := &readWorld{takeWorld: newTakeWorld(t)}
	// The bot sends without a press.
	now, err := w.mail.Read(t.Context(), w.a, w.cluster)
	require.NoError(t, err)
	_, err = w.set(w.cluster, agentemail.Request{
		On: true, Value: agentemail.PolicyAllow, Version: now.Version, Responsible: w.ada,
	})
	require.NoError(t, err)
	require.NoError(t, w.pool.QueryRow(t.Context(),
		`SELECT address_id FROM email_address_holders WHERE held_until IS NULL`).Scan(&w.from))
	w.sends = agentemailpg.NewSends(w.pool, keySpace(t, w.pool), roomy, stopAt, func() time.Time { return w.clock })
	return w
}

// sentTo sends a new email and settles it as gone.
func (w *readWorld) sentTo(to, subject string) agentemail.Send {
	w.t.Helper()
	// A send goes only from a domain looked at lately.
	execSQL(w.t, w.pool, `UPDATE email_domains SET looked_at = $1`, w.clock)
	got := w.asked(to, subject, true)
	require.Equal(w.t, agentemail.SendSending, got.State, got.Why)
	require.NoError(w.t, w.sends.Settle(w.t.Context(), w.a, got.Key, agentemail.SendSent, "service-"+subject))
	return got
}

// asked asks a send of a new email, which waits unless a person began
// its run.
func (w *readWorld) asked(to, subject string, byPerson bool) agentemail.Send {
	w.t.Helper()
	got, _, err := w.sends.Ask(w.t.Context(), w.a, w.cluster, agentemail.Making{
		Asked:  agentemail.Asked{ID: uuid.New(), From: w.from, To: []string{to}, Subject: subject, Text: "sent words"},
		Asking: agentemail.Asking{PersonBegan: byPerson},
	})
	require.NoError(w.t, err)
	return got
}

func (w *readWorld) threads(spam bool, size int, after listfilter.Cursor) []agentemail.Thread {
	w.t.Helper()
	got, err := w.sends.Threads(w.t.Context(), w.a, w.cluster, agentemail.Folder{Spam: spam},
		listfilter.Filter{Limit: size, After: after})
	require.NoError(w.t, err)
	return got
}

func (w *readWorld) thread(id uuid.UUID) (agentemail.Thread, []agentemail.Message) {
	w.t.Helper()
	got, messages, _, err := w.sends.Thread(w.t.Context(), w.a, w.cluster, id, listfilter.Filter{Limit: 50})
	require.NoError(w.t, err)
	return got, messages
}

func TestAgentEmailRead_OpensWhatCameAndWhatWentInItsThread(t *testing.T) {
	w := newReadWorld(t)
	w.deliver(withAttachment("one", "the plans in plain words"))
	w.take()

	got := w.threads(false, 10, listfilter.Cursor{})
	require.Len(t, got, 1)
	assert.Equal(t, 1, got[0].Count)
	assert.False(t, got[0].Waiting)
	require.Len(t, got[0].With, 1)
	assert.Equal(t, "kim@elsewhere.test", got[0].With[0].Address)
	_, messages := w.thread(got[0].ID)
	require.Len(t, messages, 1)
	assert.Equal(t, uuid.Nil, messages[0].Send)
	assert.Contains(t, messages[0].Text, "see the file")
	require.Len(t, messages[0].Attachments, 1)
	assert.Equal(t, "secret-plans.bin", messages[0].Attachments[0].Name)
	assert.False(t, messages[0].Attachments[0].Kept, "nothing reads what came attached")
	assert.True(t, messages[0].Attachments[0].Sized)

	// A send is dated by the sender's clock, which the email's is ahead of.
	w.clock = time.Now().Add(time.Hour)
	sent := w.sentTo("lee@elsewhere.test", "Hello")
	got = w.threads(false, 10, listfilter.Cursor{})
	require.Len(t, got, 2)
	assert.Equal(t, sent.Thread, got[0].ID, "the newest first")
	assert.Equal(t, "Hello", got[0].Subject)
	require.Len(t, got[0].With, 1, "its own address is none of them")
	assert.Equal(t, "lee@elsewhere.test", got[0].With[0].Address)
	_, messages = w.thread(sent.Thread)
	require.Len(t, messages, 1)
	assert.Equal(t, sent.ID, messages[0].Send)
	assert.Contains(t, messages[0].Text, "sent words")

	first := w.threads(false, 1, listfilter.Cursor{})
	require.Len(t, first, 1)
	second := w.threads(false, 1, listfilter.At(first[0].LastAt, first[0].ID.String()))
	require.Len(t, second, 1)
	assert.Equal(t, got[1].ID, second[0].ID)
}

func TestAgentEmailRead_ShowsNothingThatIsHeldOrHasNotGone(t *testing.T) {
	w := newReadWorld(t)
	waiting := w.asked("kim@elsewhere.test", "Not yet", false)
	require.Equal(t, agentemail.SendWaiting, waiting.State)

	got := w.threads(false, 10, listfilter.Cursor{})
	require.Len(t, got, 1)
	assert.True(t, got[0].Waiting)
	assert.Zero(t, got[0].Count)
	assert.Equal(t, "Not yet", got[0].Subject, "of what is still to go, where nothing went")
	require.Len(t, got[0].With, 1)
	assert.Equal(t, "kim@elsewhere.test", got[0].With[0].Address)
	one, messages := w.thread(waiting.Thread)
	assert.True(t, one.Waiting)
	assert.Empty(t, messages, "what waits has not gone")

	w.deliver(rawEmail("held", "Kept aside", "held words"))
	w.take()
	require.Len(t, w.threads(false, 10, listfilter.Cursor{}), 2)
	var thread uuid.UUID
	// The bot sends without a press.
	now, err := w.mail.Read(t.Context(), w.a, w.cluster)
	require.NoError(t, err)
	_, err = w.set(w.cluster, agentemail.Request{
		On: true, Value: agentemail.PolicyAllow, Version: now.Version, Responsible: w.ada,
	})
	require.NoError(t, err)
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT thread_id FROM emails`).Scan(&thread))
	execSQL(t, w.pool, `UPDATE emails SET held = true, thread_id = NULL`)
	assert.Len(t, w.threads(false, 10, listfilter.Cursor{}), 1)
	_, _, _, err = w.sends.Thread(t.Context(), w.a, w.cluster, thread, listfilter.Filter{Limit: 50})
	assert.ErrorIs(t, err, agentemail.ErrNoThread)
}

func TestAgentEmailRead_KeepsSpamInItsOwnFolder(t *testing.T) {
	w := newReadWorld(t)
	w.deliver(rawEmail("offer", "An offer", "buy"))
	w.take()
	execSQL(t, w.pool, `UPDATE emails SET spam = true`)

	assert.Empty(t, w.threads(false, 10, listfilter.Cursor{}))
	got := w.threads(true, 10, listfilter.Cursor{})
	require.Len(t, got, 1)
	_, messages := w.thread(got[0].ID)
	require.Len(t, messages, 1)
	assert.True(t, messages[0].Spam)
}

// A thread is read under its own bot alone.
func TestAgentEmailRead_ReadsNoOtherBotsThread(t *testing.T) {
	w := newReadWorld(t)
	sent := w.sentTo("kim@elsewhere.test", "Hello")

	got, err := w.sends.Threads(t.Context(), w.a, w.spare, agentemail.Folder{}, listfilter.Filter{Limit: 10})
	require.NoError(t, err)
	assert.Empty(t, got)
	_, _, _, err = w.sends.Thread(t.Context(), w.a, w.spare, sent.Thread, listfilter.Filter{Limit: 10})
	assert.ErrorIs(t, err, agentemail.ErrNoThread)
	_, _, _, err = w.sends.Thread(t.Context(), w.a, w.cluster, uuid.New(), listfilter.Filter{Limit: 10})
	assert.ErrorIs(t, err, agentemail.ErrNoThread)
}

// A press that picks the Reply-To changes the From of the answered email
// among its recipients, and is refused where that From is none of them.
func TestAgentEmailRead_APressForTheReplyToNeedsItsFromAmongTheRecipients(t *testing.T) {
	w := newReadWorld(t)
	w.deliver(rawEmail("question", "A question", "is it open?", "Reply-To: other@elsewhere.test"))
	w.take()
	var email uuid.UUID
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT id FROM emails`).Scan(&email))
	execSQL(t, w.pool, `UPDATE email_domains SET looked_at = $1`, w.clock)
	answer := func(to string) agentemail.Send {
		got, _, err := w.sends.Ask(t.Context(), w.a, w.cluster, agentemail.Making{
			Asked: agentemail.Asked{ID: uuid.New(), From: w.from, To: []string{to}, Text: "it is", Answers: email},
		})
		require.NoError(t, err)
		require.Equal(t, agentemail.SendWaiting, got.State)
		return got
	}
	press := func(of agentemail.Send) (agentemail.Send, error) {
		return w.sends.Press(t.Context(), w.a, w.cluster, agentemail.Press{
			ID: of.ID, Kind: agentemail.PressSend, Revision: of.Revision, Person: w.ada, ToReplyTo: true,
		})
	}

	elsewhere := answer("lee@elsewhere.test")
	_, err := press(elsewhere)
	assert.ErrorIs(t, err, agentemail.ErrNoReplyTo)
	assert.Equal(t, 1, w.count(`email_sends WHERE state = 'waiting'`))
	assert.Empty(t, elsewhere.Content.ReplyTo, "no choice is shown that would be refused")

	got, err := press(answer("kim@elsewhere.test"))
	require.NoError(t, err)
	assert.Equal(t, []string{"other@elsewhere.test"}, got.Content.To)
}

// emailConversation delivers one signed email, and answers how the next
// of its sender joins its thread.
func emailConversation(t *testing.T, w *takeWorld, first []byte) func(id, subject, text string, headers ...string) {
	t.Helper()
	key := newDomainKey(t)
	w.taker.Lookup = func(string) ([]string, error) { return []string{key.txt}, nil }
	w.deliver(key.sign(t, first))
	require.NoError(t, w.taker.TakeOne(t.Context()))
	var thread uuid.UUID
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT thread_id FROM emails`).Scan(&thread))
	require.NoError(t, w.inbox.KeepID(t.Context(), w.a, w.cluster, thread, "drawn@garam.test"))
	return func(id, subject, text string, headers ...string) {
		t.Helper()
		headers = append(headers, "In-Reply-To: <drawn@garam.test>")
		w.deliver(key.sign(t, rawEmail(id, subject, text, headers...)))
		require.NoError(t, w.taker.TakeOne(t.Context()))
	}
}

func TestAgentEmailRead_SpamNamesNoThreadThatHasOtherEmail(t *testing.T) {
	w := newReadWorld(t)
	answer := emailConversation(t, w.takeWorld, rawEmail("first", "Buy now", "cheap"))
	execSQL(t, w.pool, `UPDATE emails SET spam = true`)
	w.clock = w.clock.Add(time.Minute)
	answer("second", "The plans", "as agreed")
	require.Equal(t, 1, w.count(`email_threads`), "control")

	got := w.threads(false, 10, listfilter.Cursor{})

	require.Len(t, got, 1)
	assert.Equal(t, "The plans", got[0].Subject)
	assert.Equal(t, 1, got[0].Count)
	_, messages := w.thread(got[0].ID)
	assert.Len(t, messages, 2, "a thread's read has all of it, each marked")
	spam := w.threads(true, 10, listfilter.Cursor{})
	require.Len(t, spam, 1)
	assert.Equal(t, "Buy now", spam[0].Subject)
}

func TestAgentEmailRead_ASendOnItsWayOrEndedIsShown(t *testing.T) {
	w := newReadWorld(t)
	sent := w.sentTo("kim@elsewhere.test", "Hello")
	for state, count := range map[string]int{"ended": 1, "unclear": 1, "sending": 0, "delayed": 0} {
		execSQL(t, w.pool, `UPDATE email_sends SET state = $1`, state)

		got := w.threads(false, 10, listfilter.Cursor{})

		require.Len(t, got, 1, state)
		assert.Equal(t, count, got[0].Count, state)
		assert.Equal(t, "Hello", got[0].Subject, state)
		_, messages := w.thread(sent.Thread)
		assert.Len(t, messages, count, state)
	}
}

// A send is dated by when it went, and its thread is then the newest.
func TestAgentEmailRead_ASendThatWaitedIsDatedWhenItWent(t *testing.T) {
	w := newReadWorld(t)
	waiting := w.asked("lee@elsewhere.test", "Waited", false)
	asked := w.clock
	w.clock = asked.Add(time.Hour)
	w.deliver(rawEmail("between", "In between", "words"))
	w.take()
	w.clock = asked.Add(2 * time.Hour)
	execSQL(t, w.pool, `UPDATE email_domains SET looked_at = $1`, w.clock)

	pressed, err := w.sends.Press(t.Context(), w.a, w.cluster, agentemail.Press{
		ID: waiting.ID, Kind: agentemail.PressSend, Revision: waiting.Revision, Person: w.ada,
	})
	require.NoError(t, err)
	require.NoError(t, w.sends.Settle(t.Context(), w.a, pressed.Key, agentemail.SendSent, "service-waited"))

	got := w.threads(false, 10, listfilter.Cursor{})
	require.Len(t, got, 2)
	assert.Equal(t, waiting.Thread, got[0].ID)
	_, messages := w.thread(waiting.Thread)
	require.Len(t, messages, 1)
	assert.WithinDuration(t, w.clock, messages[0].At, time.Millisecond)
}

// A thread's two ends are found however many are between them.
func TestAgentEmailRead_ALongThreadIsListedByItsTwoEnds(t *testing.T) {
	w := newReadWorld(t)
	answer := emailConversation(t, w.takeWorld, rawEmail("first", "The start", "words"))
	start := w.clock
	w.clock = start.Add(time.Hour)
	answer("last", "The end", "words", "Cc: lee@elsewhere.test")
	require.Equal(t, 1, w.count(`email_threads`), "control")
	// Rows between them that nothing can open: their content is the
	// first's, which is sealed for its own row.
	execSQL(t, w.pool, `INSERT INTO emails SELECT (jsonb_populate_record(e, jsonb_build_object(
			'id', gen_random_uuid(), 'source_id', 'between-' || n,
			'received_at', $1::timestamptz + n * interval '1 second'))).*
		FROM emails e, generate_series(1, 1100) n WHERE e.received_at < $1::timestamptz + interval '1 second'`, start)

	got := w.threads(false, 10, listfilter.Cursor{})

	require.Len(t, got, 1)
	assert.Equal(t, "The start", got[0].Subject)
	require.Len(t, got[0].With, 2, "of the newest")
	assert.Equal(t, 1102, got[0].Count)
}

// A page of a thread is bounded by what its emails take, too.
func TestAgentEmailRead_APageOfAThreadIsBoundedInSize(t *testing.T) {
	w := newReadWorld(t)
	long := strings.Repeat(strings.Repeat("word ", 15)+"\r\n", 12000)
	answer := emailConversation(t, w.takeWorld, rawEmail("0", "Long", long))
	for i := 1; i < 6; i++ {
		w.clock = w.clock.Add(time.Minute)
		answer(strconv.Itoa(i), "Long", long)
	}
	require.Equal(t, 1, w.count(`email_threads`), "control")
	id := w.threads(false, 10, listfilter.Cursor{})[0].ID

	_, first, short, err := w.sends.Thread(t.Context(), w.a, w.cluster, id, listfilter.Filter{Limit: 50})
	require.NoError(t, err)

	assert.True(t, short)
	require.NotEmpty(t, first)
	require.Less(t, len(first), 6)
	last := first[len(first)-1]
	_, rest, short, err := w.sends.Thread(t.Context(), w.a, w.cluster, id,
		listfilter.Filter{Limit: 50, After: listfilter.At(last.At, last.ID.String())})
	require.NoError(t, err)
	assert.False(t, short)
	assert.Len(t, rest, 6-len(first))
}
