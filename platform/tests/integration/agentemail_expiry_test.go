package integration_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	outboxmemory "github.com/garamsh/garam-server/platform/internal/agentemail/outbox/memory"
	agentemailpg "github.com/garamsh/garam-server/platform/internal/agentemail/postgres"
	"github.com/garamsh/garam-server/platform/internal/agentemail/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/blob"
	blobmemory "github.com/garamsh/garam-server/platform/internal/blob/memory"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
)

type expiryWorld struct {
	*sendWorld
	store  *blobmemory.Store
	expiry *agentemail.Expiry
}

func newExpiryWorld(t *testing.T) *expiryWorld {
	t.Helper()
	w := &expiryWorld{sendWorld: newSendWorld(t, roomy), store: blobmemory.New()}
	w.sends = w.sends.WithFiles(w.store, &room{left: 1 << 30, limit: 1 << 30})
	inbox := agentemailpg.NewInbox(w.pool, keySpace(t, w.pool), w.store, nil, 50)
	w.expiry = &agentemail.Expiry{Repo: agentemailpg.NewExpiry(w.pool), Clear: inbox.ClearObjects, Now: time.Now}
	// The space key the rows written here name.
	w.sent(w.making("first@elsewhere.test"))
	return w
}

// held counts the objects in the store.
func (w *expiryWorld) held() int {
	w.t.Helper()
	n := 0
	for _, err := range w.store.List(context.Background()) {
		require.NoError(w.t, err)
		n++
	}
	return n
}

func (w *expiryWorld) pass() {
	w.t.Helper()
	require.NoError(w.t, w.expiry.Pass(context.Background()))
}

// thread is a new thread of the bot's.
func (w *expiryWorld) thread() uuid.UUID {
	w.t.Helper()
	id := uuid.New()
	execSQL(w.t, w.pool, `INSERT INTO email_threads (id, org_grn, bot_grn, created_at, last_at)
		VALUES ($1, $2, $3, now(), now())`, id, w.a.String(), w.cluster.String())
	return id
}

// email is one that came days ago, with an attachment of a piece.
func (w *expiryWorld) email(thread uuid.UUID, days int, spam bool) uuid.UUID {
	w.t.Helper()
	id := uuid.New()
	const sealed = `'\x01'::bytea || int4send(1) || convert_to(repeat('x', 30), 'UTF8')`
	execSQL(w.t, w.pool, `INSERT INTO emails (id, org_grn, bot_grn, thread_id, address_id, source_id, received_at, size,
		attachments, spam, virus, sender_known, automatic, cut, attachments_dropped, repeated, held, kept_at,
		virus_checked, subject_signed, content_sealed, key_version)
		VALUES ($1, $2, $3, $4, $5, gen_random_uuid()::text, now() - make_interval(days => $6), 1, 1, $7, false, false, false, false,
			false, false, false, now(), true, false, `+sealed+`, 1)`,
		id, w.a.String(), w.cluster.String(), thread, w.from, days, spam)
	execSQL(w.t, w.pool, `INSERT INTO email_attachments (email_id, number, org_grn, size, file_key_sealed, key_version)
		VALUES ($1, 0, $2, 1, `+sealed+`, 1)`, id, w.a.String())
	return id
}

// send is one that stands at a state since days ago, with a copy.
func (w *expiryWorld) send(state agentemail.SendState, days int) agentemail.Making {
	w.t.Helper()
	m := w.making("kim@elsewhere.test")
	m.Asked.Attachments = []string{"grn:acme/iam/document/x"}
	m.Files = []agentemail.OutFile{{Name: "a.txt", Type: "text/plain", Content: []byte("what goes with it")}}
	w.sent(m)
	execSQL(w.t, w.pool, `UPDATE email_sends SET state = $1, state_at = now() - make_interval(days => $2)
		WHERE id = $3`, string(state), days, m.Asked.ID)
	return m
}

func (w *expiryWorld) get(m agentemail.Making) agentemail.Send {
	w.t.Helper()
	got, err := w.sends.Get(context.Background(), w.a, w.cluster, m.Asked.ID)
	require.NoError(w.t, err)
	return got
}

func (w *expiryWorld) listed() int {
	w.t.Helper()
	return w.count(`email_object_deletions WHERE due_from <= now()`)
}

func TestAgentEmailExpiry_DeletesSpamThirtyDaysAfterItCame(t *testing.T) {
	w := newExpiryWorld(t)
	alone, mixed := w.thread(), w.thread()
	old := w.email(alone, 31, true)
	recent := w.email(w.thread(), 29, true)
	beside := w.email(mixed, 31, true)
	kept := w.email(mixed, 31, false)
	var sentIn uuid.UUID
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT thread_id FROM email_sends`).Scan(&sentIn))
	answered := w.email(sentIn, 31, true)

	w.pass()

	has := func(table string, id uuid.UUID) bool { return w.count(table+` WHERE id = '`+id.String()+`'`) == 1 }
	assert.False(t, has("emails", old))
	assert.False(t, has("emails", beside))
	assert.False(t, has("emails", answered))
	assert.True(t, has("emails", recent), "29 days")
	assert.True(t, has("emails", kept), "not spam")
	assert.False(t, has("email_threads", alone), "nothing is left in it")
	assert.True(t, has("email_threads", mixed))
	assert.True(t, has("email_threads", sentIn), "a send is in it")
	assert.Equal(t, 1, w.count(`email_sends`))
	assert.Equal(t, 2, w.count(`email_attachments`))
	assert.Zero(t, w.listed(), "the objects were deleted from the store")
}

func TestAgentEmailExpiry_ClearsWhatASendThatDidNotGoSaidThirtyDaysAfterItEnded(t *testing.T) {
	w := newExpiryWorld(t)
	var due, stays []agentemail.Making
	for _, state := range []agentemail.SendState{
		agentemail.SendRefused, agentemail.SendLapsed, agentemail.SendFailed,
	} {
		due = append(due, w.send(state, 31))
		stays = append(stays, w.send(state, 29))
	}
	for _, state := range []agentemail.SendState{
		agentemail.SendSent, agentemail.SendReturned, agentemail.SendUnclear, agentemail.SendWaiting, agentemail.SendDelayed,
		// One that was ended was unclear, and may have reached them.
		agentemail.SendEnded,
	} {
		stays = append(stays, w.send(state, 31))
	}
	require.Equal(t, 12, w.held())

	w.pass()

	assert.Equal(t, 9, w.held(), "the copies of the three are gone from the store")
	for _, m := range due {
		got := w.get(m)
		assert.False(t, got.ContentDeletedAt.IsZero(), "%s", got.State)
		assert.Empty(t, got.Content.To)
		assert.Empty(t, got.Content.Subject)
		assert.Empty(t, got.Content.Text)
		assert.Empty(t, got.Files)
		assert.NotEmpty(t, got.From, "the bot's own address stays")
		assert.Equal(t, 1, w.count(`email_sends WHERE content_sealed IS NULL AND key_version IS NULL
			AND id = '`+m.Asked.ID.String()+`'`))
		// The same request is answered as the send stands, and another
		// under its ID is still refused.
		again, created, err := w.ask(m)
		require.NoError(t, err)
		assert.False(t, created)
		assert.Equal(t, got.Key, again.Key)
		other := m
		other.Asked.Text = "something else"
		_, _, err = w.ask(other)
		assert.ErrorIs(t, err, agentemail.ErrSendReused)
		_, err = w.sends.Press(t.Context(), w.a, w.cluster, agentemail.Press{
			ID: m.Asked.ID, Kind: agentemail.PressSendAgain, Revision: got.Revision, Person: w.ada,
		})
		assert.Error(t, err, "it is not sent again")
	}
	for _, m := range stays {
		got := w.get(m)
		assert.True(t, got.ContentDeletedAt.IsZero(), "%s", got.State)
		assert.Contains(t, got.Content.Text, "in plain words")
		assert.Len(t, got.Files, 1)
	}
	assert.Zero(t, w.count(`email_send_addresses a JOIN email_sends s ON s.key = a.send_key
		WHERE s.cleared_at IS NOT NULL AND a.counted_at IS NULL`))
	states, err := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t)).Check(t.Context())
	require.NoError(t, err)
	for _, state := range states {
		if state.Table == "email_sends" {
			assert.Zero(t, state.Unopened, "a cleared row is no row that does not open")
		}
	}
}

func TestAgentEmailExpiry_KeepsACopyTwoSendsShareUntilBothAreCleared(t *testing.T) {
	w := newExpiryWorld(t)
	first := w.send(agentemail.SendRefused, 31)
	second := w.send(agentemail.SendSent, 31)
	// As one sent again holds what the one before it did.
	execSQL(t, w.pool, `UPDATE email_send_attachments SET copy = (SELECT a.copy FROM email_send_attachments a
		JOIN email_sends s ON s.key = a.send_key WHERE s.id = $1) WHERE send_key = (SELECT key FROM email_sends WHERE id = $2)`,
		first.Asked.ID, second.Asked.ID)
	before := w.held()

	w.pass()

	assert.Equal(t, before, w.held())

	execSQL(t, w.pool, `UPDATE email_sends SET state = 'failed' WHERE id = $1`, second.Asked.ID)
	w.pass()

	assert.Equal(t, before-1, w.held())
}

func TestAgentEmailExpiry_LeavesNothingHalfDeleted(t *testing.T) {
	w := newExpiryWorld(t)
	m := w.send(agentemail.SendRefused, 31)
	before := w.held()
	clear := w.expiry.Clear

	// The database fails after the content is cleared and before the rest.
	execSQL(t, w.pool, `CREATE FUNCTION expiry_test_fail() RETURNS trigger LANGUAGE plpgsql AS
		$$ BEGIN RAISE EXCEPTION 'stopped'; END $$`)
	t.Cleanup(func() { execSQL(t, w.pool, `DROP FUNCTION expiry_test_fail CASCADE`) })
	execSQL(t, w.pool, `CREATE TRIGGER expiry_test BEFORE DELETE ON email_send_addresses
		FOR EACH STATEMENT EXECUTE FUNCTION expiry_test_fail()`)
	require.Error(t, w.expiry.Pass(t.Context()))
	assert.True(t, w.get(m).ContentDeletedAt.IsZero())
	assert.Equal(t, before, w.held())
	execSQL(t, w.pool, `DROP TRIGGER expiry_test ON email_send_addresses`)

	// The server stops once the rows are committed, before the store.
	w.expiry.Clear = func(context.Context) error { return errors.New("the server is gone") }
	require.Error(t, w.expiry.Pass(t.Context()))
	assert.False(t, w.get(m).ContentDeletedAt.IsZero())
	assert.Equal(t, before, w.held())
	assert.Equal(t, 1, w.listed())

	w.expiry.Clear = clear
	w.pass()

	assert.Equal(t, before-1, w.held())
	assert.Zero(t, w.listed())
}

func TestAgentEmailExpiry_DeletesOnceWhereTwoServersDoItAtOnce(t *testing.T) {
	w := newExpiryWorld(t)
	var sends []agentemail.Making
	for range 6 {
		sends = append(sends, w.send(agentemail.SendRefused, 31))
		w.email(w.thread(), 31, true)
	}
	var wg sync.WaitGroup
	failed := make([]error, 2)
	for i := range failed {
		wg.Go(func() { failed[i] = w.expiry.Pass(context.Background()) })
	}
	wg.Wait()

	require.NoError(t, errors.Join(failed...))
	for _, m := range sends {
		assert.False(t, w.get(m).ContentDeletedAt.IsZero())
	}
	assert.Zero(t, w.count(`emails`))
	assert.Zero(t, w.listed())
}

func TestAgentEmailExpiry_LetsNoOrganizationsFailureHoldAnothers(t *testing.T) {
	w := newExpiryWorld(t)
	mine := w.email(w.thread(), 31, true)
	// Another organization's, due before it, that cannot be deleted.
	other := uuid.New()
	thread := uuid.New()
	execSQL(t, w.pool, `INSERT INTO email_threads (id, org_grn, bot_grn, created_at, last_at)
		VALUES ($1, $2, 'grn:globex/iam/bot/one', now(), now())`, thread, w.b.String())
	execSQL(t, w.pool, `INSERT INTO cowork_space_keys (org_grn, version, wrapped)
		SELECT $1, version, wrapped FROM cowork_space_keys WHERE owner_grn = $2 ON CONFLICT DO NOTHING`,
		w.b.String(), w.a.String())
	execSQL(t, w.pool, `INSERT INTO emails SELECT (jsonb_populate_record(e, jsonb_build_object('id', $1::uuid,
		'org_grn', $2::text, 'thread_id', $3::uuid, 'source_id', 'other', 'received_at', now() - interval '90 days'))).*
		FROM emails e LIMIT 1`, other, w.b.String(), thread)
	execSQL(t, w.pool, `CREATE FUNCTION expiry_test_org() RETURNS trigger LANGUAGE plpgsql AS
		$$ BEGIN IF OLD.source_id = 'other' THEN RAISE EXCEPTION 'stuck'; END IF; RETURN OLD; END $$`)
	t.Cleanup(func() { execSQL(t, w.pool, `DROP FUNCTION expiry_test_org CASCADE`) })
	execSQL(t, w.pool, `CREATE TRIGGER expiry_test BEFORE DELETE ON emails
		FOR EACH ROW EXECUTE FUNCTION expiry_test_org()`)

	// One that is another's is not deleted under this organization's name.
	require.NoError(t, agentemailpg.NewExpiry(w.pool).Delete(t.Context(),
		agentemail.Expired{Org: w.a, Of: other, Spam: true}, time.Now()))
	assert.Error(t, w.expiry.Pass(t.Context()))

	assert.Zero(t, w.count(`emails WHERE id = '`+mine.String()+`'`))
	assert.Equal(t, 1, w.count(`emails WHERE id = '`+other.String()+`'`))
}

func TestAgentEmailExpiry_TakesOrganizationsInTurn(t *testing.T) {
	w := newExpiryWorld(t)
	for range 3 {
		w.email(w.thread(), 60, true)
	}
	thread := uuid.New()
	execSQL(t, w.pool, `INSERT INTO email_threads (id, org_grn, bot_grn, created_at, last_at)
		VALUES ($1, $2, 'grn:globex/iam/bot/one', now(), now())`, thread, w.b.String())
	execSQL(t, w.pool, `INSERT INTO cowork_space_keys (org_grn, version, wrapped)
		SELECT $1, version, wrapped FROM cowork_space_keys WHERE owner_grn = $2 ON CONFLICT DO NOTHING`,
		w.b.String(), w.a.String())
	execSQL(t, w.pool, `INSERT INTO emails SELECT (jsonb_populate_record(e, jsonb_build_object('id', gen_random_uuid(),
		'org_grn', $1::text, 'thread_id', $2::uuid, 'source_id', 'other', 'received_at', now() - interval '31 days'))).*
		FROM emails e LIMIT 1`, w.b.String(), thread)

	due, err := agentemailpg.NewExpiry(w.pool).Due(t.Context(), time.Now().Add(-agentemail.SpamKeptFor),
		time.Now().Add(-agentemail.UnsentKeptFor), agentemail.Skipped{}, 2)

	require.NoError(t, err)
	require.Len(t, due, 2)
	assert.ElementsMatch(t, []string{w.a.String(), w.b.String()}, []string{due[0].Org.String(), due[1].Org.String()})
}

func expire(t *testing.T, p *pgxpool.Pool) {
	t.Helper()
	execSQL(t, p, `UPDATE email_sends SET state = 'refused', state_at = now() - interval '31 days'`)
	expiry := &agentemail.Expiry{
		Repo: agentemailpg.NewExpiry(p), Clear: func(context.Context) error { return nil }, Now: time.Now,
	}
	require.NoError(t, expiry.Pass(context.Background()))
}

func TestAgentEmailExpiry_AnswersAClearedSendWithoutWhatItSaid(t *testing.T) {
	h := newEmailHTTP(t)
	h.api.WithEmailSends(&agentemail.Outbound{
		Sends: agentemailpg.NewSends(h.p, keySpace(t, h.p),
			agentemail.SendLimits{Bot: 1, Org: 100, Deployment: 100}, stopAt, time.Now),
		Outbox: outboxmemory.New(), Logger: slog.New(slog.DiscardHandler),
	})
	_, body := h.privateBot("allow", nil)
	asked := body("kim@elsewhere.test")
	status, _, sent := h.do("bot", http.MethodPost, privateSends, asked)
	require.Less(t, status, 300, sent)
	expire(t, h.p)
	one := privateSends + "/" + sent["id"].(string)

	status, _, got := h.do("ada", http.MethodGet, one, nil)
	require.Equal(t, http.StatusOK, status, got)
	status, _, again := h.do("bot", http.MethodPost, privateSends, asked)
	require.Less(t, status, 300, again)
	for _, answered := range []map[string]any{got, again} {
		assert.Equal(t, "refused", answered["state"])
		for _, said := range []string{"fromName", "to", "replyTo", "subject", "text", "attachments"} {
			assert.NotContains(t, answered, said)
		}
	}
	status, _, _ = h.do("ada", http.MethodGet, one+"/attachments/0", nil)
	assert.Equal(t, http.StatusNotFound, status)
	status, _, pressed := h.do("ada", http.MethodPost, one+"/answer",
		map[string]any{"answer": "send_again", "revision": got["revision"]})
	assert.GreaterOrEqual(t, status, 400, pressed)
}

func TestOrgExport_RecordsAClearedSendAndHasNoEmailOfIt(t *testing.T) {
	w := newSealedWorld(t, "exportcleared")
	writeCompanyRows(t, w, "email_domains", 0, 1)
	k := keepCompanyEmail(t, w)
	expire(t, w.pool)

	out := exportedEmail(t, w)

	var records string
	for name, body := range out.files {
		assert.False(t, strings.HasSuffix(name, k.send.String()+".eml"), name)
		if name == orgexport.FolderEmail+"/sent.jsonl" {
			records = body.String()
		}
	}
	assert.Contains(t, records, k.send.String())
	assert.Contains(t, records, `"contentDeletedAt"`)
	assert.NotContains(t, records, w.word+" title")
	assert.Empty(t, out.passed, "nothing is passed over as unopened")
}

// What is no longer due by the time it is deleted, and what is another
// organization's, stays.
func TestAgentEmailExpiry_DeletesOnlyWhatIsDueWhenItIsDeleted(t *testing.T) {
	w := newExpiryWorld(t)
	recent := w.email(w.thread(), 29, true)
	kept := w.email(w.thread(), 31, false)
	old := w.email(w.thread(), 31, true)
	sent := w.send(agentemail.SendSent, 31)
	young := w.send(agentemail.SendRefused, 29)
	ended := w.send(agentemail.SendRefused, 31)
	keyOf := func(m agentemail.Making) uuid.UUID {
		var key uuid.UUID
		require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT key FROM email_sends WHERE id = $1`, m.Asked.ID).Scan(&key))
		return key
	}
	repo, before := agentemailpg.NewExpiry(w.pool), time.Now().Add(-agentemail.SpamKeptFor)

	for _, one := range []agentemail.Expired{
		{Org: w.a, Of: recent, Spam: true},
		{Org: w.a, Of: kept, Spam: true},
		{Org: w.b, Of: old, Spam: true},
		{Org: w.a, Of: keyOf(sent)},
		{Org: w.a, Of: keyOf(young)},
		{Org: w.b, Of: keyOf(ended)},
	} {
		require.NoError(t, repo.Delete(t.Context(), one, before))
	}

	assert.Equal(t, 3, w.count(`emails`))
	assert.Equal(t, 3, w.count(`email_attachments`))
	assert.Zero(t, w.count(`email_sends WHERE cleared_at IS NOT NULL`))
	for _, m := range []agentemail.Making{sent, young, ended} {
		assert.Len(t, w.get(m).Files, 1)
	}
}

func TestAgentEmailExpiry_KeepsWhatWasCountedAndWhenItWasDeleted(t *testing.T) {
	w := newExpiryWorld(t)
	counted := w.send(agentemail.SendFailed, 31)
	uncounted := w.send(agentemail.SendRefused, 31)
	address := func(m agentemail.Making) string {
		return `email_send_addresses WHERE send_key = (SELECT key FROM email_sends WHERE id = '` + m.Asked.ID.String() + `')`
	}
	execSQL(t, w.pool, `UPDATE email_send_addresses SET counted_at = now()
		WHERE send_key = (SELECT key FROM email_sends WHERE id = $1)`, counted.Asked.ID)
	execSQL(t, w.pool, `UPDATE email_send_addresses SET counted_at = NULL
		WHERE send_key = (SELECT key FROM email_sends WHERE id = $1)`, uncounted.Asked.ID)

	w.pass()

	assert.Equal(t, 1, w.count(address(counted)), "the limits read it")
	assert.Zero(t, w.count(address(uncounted)))

	// A second server that had listed it does not move when it was done.
	deleted := w.get(counted)
	var key uuid.UUID
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT key FROM email_sends WHERE id = $1`, counted.Asked.ID).Scan(&key))
	require.NoError(t, agentemailpg.NewExpiry(w.pool).Delete(t.Context(),
		agentemail.Expired{Org: w.a, Of: key}, time.Now()))
	assert.Equal(t, deleted.ContentDeletedAt, w.get(counted).ContentDeletedAt)
}

func TestAgentEmailExpiry_ListsOnlyWhatIsDue(t *testing.T) {
	w := newExpiryWorld(t)
	w.email(w.thread(), 29, true)
	w.email(w.thread(), 31, false)
	w.send(agentemail.SendRefused, 29)
	w.send(agentemail.SendSent, 31)

	due, err := agentemailpg.NewExpiry(w.pool).Due(t.Context(), time.Now().Add(-agentemail.SpamKeptFor),
		time.Now().Add(-agentemail.UnsentKeptFor), agentemail.Skipped{}, 10)

	require.NoError(t, err)
	assert.Empty(t, due)
}

// Two deletions of sends that share a copy each see the other's row
// unless they take turns, and then neither lists the object.
func TestAgentEmailExpiry_WaitsForWhoeverHoldsTheOrganizationsMailboxes(t *testing.T) {
	w := newExpiryWorld(t)
	w.email(w.thread(), 31, true)
	tx, err := w.pool.Begin(t.Context())
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	require.NoError(t, db.New(tx).HoldMailboxes(t.Context(), w.a.String()))
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()

	assert.Error(t, w.expiry.Pass(ctx))

	assert.Equal(t, 1, w.count(`emails`))
	require.NoError(t, tx.Rollback(t.Context()))
	w.pass()
	assert.Zero(t, w.count(`emails`))
}

// refusingStore is a store that does not delete one object.
type refusingStore struct {
	blob.Store
	keeps string
}

func (r refusingStore) Delete(ctx context.Context, names []string) error {
	rest := slices.DeleteFunc(slices.Clone(names), func(name string) bool { return name == r.keeps })
	if err := r.Store.Delete(ctx, rest); err != nil || len(rest) == len(names) {
		return err
	}
	return blob.NotDeleted([]string{r.keeps}, errors.New("refused"))
}

// What the store does not delete keeps nothing after it listed, however
// many batches follow.
func TestAgentEmailExpiry_GoesPastAnObjectTheStoreDoesNotDelete(t *testing.T) {
	w := newExpiryWorld(t)
	execSQL(t, w.pool, `INSERT INTO email_object_deletions (object, org_grn, due_from)
		SELECT 'object-' || lpad(n::text, 4, '0'), $1, now() - interval '1 hour' FROM generate_series(1, 1200) n`,
		w.a.String())
	inbox := agentemailpg.NewInbox(w.pool, keySpace(t, w.pool),
		refusingStore{Store: w.store, keeps: "object-0001"}, nil, 50)

	assert.Error(t, inbox.ClearObjects(t.Context()))

	assert.Equal(t, 1, w.listed())
	assert.Equal(t, 1, w.count(`email_object_deletions WHERE object = 'object-0001'`))
}

func TestAgentEmailExpiry_DeletesAllThatIsDueInOnePass(t *testing.T) {
	w := newExpiryWorld(t)
	thread := w.thread()
	for range 230 {
		w.email(thread, 31, true)
	}

	w.pass()

	assert.Zero(t, w.count(`emails`))
}

// theirs is another organization's spam.
func (w *expiryWorld) theirs() {
	w.t.Helper()
	thread := uuid.New()
	execSQL(w.t, w.pool, `INSERT INTO email_threads (id, org_grn, bot_grn, created_at, last_at)
		VALUES ($1, $2, 'grn:globex/iam/bot/one', now(), now())`, thread, w.b.String())
	execSQL(w.t, w.pool, `INSERT INTO cowork_space_keys (org_grn, version, wrapped)
		SELECT $1, version, wrapped FROM cowork_space_keys WHERE owner_grn = $2 ON CONFLICT DO NOTHING`,
		w.b.String(), w.a.String())
	execSQL(w.t, w.pool, `INSERT INTO emails SELECT (jsonb_populate_record(e, jsonb_build_object('id', gen_random_uuid(),
		'org_grn', $1::text, 'thread_id', $2::uuid, 'source_id', 'other', 'received_at', now() - interval '31 days'))).*
		FROM emails e LIMIT 1`, w.b.String(), thread)
}

// An organization whose mailboxes are not had in time is left for the
// next pass, and holds no other's.
func TestAgentEmailExpiry_LeavesAnOrganizationThatIsHeldForTheNextPass(t *testing.T) {
	w := newExpiryWorld(t)
	w.email(w.thread(), 60, true)
	w.email(w.thread(), 60, true)
	w.theirs()
	tx, err := w.pool.Begin(t.Context())
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.Background()) }()
	require.NoError(t, db.New(tx).HoldMailboxes(t.Context(), w.a.String()))
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	err = w.expiry.Pass(ctx)

	assert.ErrorIs(t, err, agentemail.ErrOrgBusy)
	require.NoError(t, ctx.Err(), "the wait has its own end")
	assert.Zero(t, w.count(`emails WHERE org_grn = '`+w.b.String()+`'`))
	assert.Equal(t, 2, w.count(`emails WHERE org_grn = '`+w.a.String()+`'`))
}

// Deleting an organization takes a thread before what is in it.
func TestAgentEmailExpiry_TakesTheThreadBeforeWhatIsInIt(t *testing.T) {
	for name, of := range map[string]func(*expiryWorld) (uuid.UUID, string){
		"spam": func(w *expiryWorld) (uuid.UUID, string) {
			thread := w.thread()
			w.email(thread, 31, true)
			// The thread stays, so only the email's deletion waits for it.
			w.email(thread, 31, false)
			return thread, `emails WHERE spam`
		},
		"a send": func(w *expiryWorld) (uuid.UUID, string) {
			m := w.send(agentemail.SendRefused, 31)
			var thread uuid.UUID
			require.NoError(w.t, w.pool.QueryRow(w.t.Context(),
				`SELECT thread_id FROM email_sends WHERE id = $1`, m.Asked.ID).Scan(&thread))
			return thread, `email_sends WHERE state = 'refused' AND cleared_at IS NULL`
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newExpiryWorld(t)
			thread, left := of(w)
			tx, err := w.pool.Begin(t.Context())
			require.NoError(t, err)
			defer func() { _ = tx.Rollback(context.Background()) }()
			_, err = tx.Exec(t.Context(), `SELECT id FROM email_threads WHERE id = $1 FOR UPDATE`, thread)
			require.NoError(t, err)
			ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
			defer cancel()

			assert.Error(t, w.expiry.Pass(ctx))

			assert.Equal(t, 1, w.count(left))
			require.NoError(t, tx.Rollback(t.Context()))
		})
	}
}

// A press on a send that answers an email reads that email.
func TestAgentEmailExpiry_KeepsSpamThatASendNotYetSettledAnswers(t *testing.T) {
	w := newExpiryWorld(t)
	spam := w.email(w.thread(), 31, true)
	m := w.send(agentemail.SendWaiting, 1)
	execSQL(t, w.pool, `UPDATE email_sends SET answers_email = $1 WHERE id = $2`, spam, m.Asked.ID)
	require.NoError(t, agentemailpg.NewExpiry(w.pool).Delete(t.Context(),
		agentemail.Expired{Org: w.a, Of: spam, Spam: true}, time.Now()))

	w.pass()

	assert.Equal(t, 1, w.count(`emails`))

	execSQL(t, w.pool, `UPDATE email_sends SET state = 'sent' WHERE id = $1`, m.Asked.ID)
	w.pass()
	assert.Zero(t, w.count(`emails`))
}

// Spam that came while its domain was stopped is in no thread.
func TestAgentEmailExpiry_DeletesSpamThatIsHeld(t *testing.T) {
	w := newExpiryWorld(t)
	id := w.email(w.thread(), 31, true)
	execSQL(t, w.pool, `UPDATE emails SET held = true, thread_id = NULL WHERE id = $1`, id)

	w.pass()

	assert.Zero(t, w.count(`emails`))
}

// A send sent again holds the copies of the one before it, which was
// ended and may have reached them.
func TestAgentEmailExpiry_KeepsWhatASendSentAgainAfterSaid(t *testing.T) {
	w := newExpiryWorld(t)
	first := w.send(agentemail.SendUnclear, 31)
	again, err := w.sends.Press(t.Context(), w.a, w.cluster, agentemail.Press{
		ID: first.Asked.ID, Kind: agentemail.PressSendAgain, Revision: w.get(first).Revision, Person: w.ada,
	})
	require.NoError(t, err)
	require.NotEqual(t, first.Asked.ID, again.ID)
	require.Len(t, again.Files, 1)
	before := w.held()
	execSQL(t, w.pool, `UPDATE email_sends SET state = 'failed', state_at = now() - interval '31 days'
		WHERE key = $1`, again.Key)

	w.pass()

	assert.Equal(t, before, w.held(), "the one that was ended holds the copy")
	assert.Equal(t, agentemail.SendEnded, w.get(first).State)
	assert.NotEmpty(t, w.get(first).Content.Text)
	assert.Equal(t, 1, w.count(`email_sends WHERE cleared_at IS NOT NULL`))
}

// A report that comes late still counts for a send that is cleared.
func TestAgentEmailExpiry_TakesALateReportOfAClearedSend(t *testing.T) {
	w := newExpiryWorld(t)
	m := w.send(agentemail.SendFailed, 31)
	execSQL(t, w.pool, `UPDATE email_send_addresses SET counted_at = now()
		WHERE send_key = (SELECT key FROM email_sends WHERE id = $1)`, m.Asked.ID)
	w.pass()
	got := w.get(m)
	require.False(t, got.ContentDeletedAt.IsZero())

	assert.True(t, w.came(got, agentemail.ReturnBounce, "kim@elsewhere.test"))

	assert.Equal(t, 1, w.count(`email_returns`))
	assert.Equal(t, 1, w.count(`email_send_addresses WHERE returned = 'bounce'`))
}

// Going down drops what was cleared, which the shape before holds no row
// of, and going up again takes what is left.
func TestMigrationEmailExpiry_GoesDownWithASendThatIsCleared(t *testing.T) {
	databaseURL := isolatedSchema(t, pool(t), "migrate_email_expiry")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	require.NoError(t, m.Up())
	p := connect(t, databaseURL, nil)
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ('grn:acme', 'acme', now(), now())`)
	thread := uuid.New()
	execSQL(t, p, `INSERT INTO email_threads (id, org_grn, bot_grn, created_at, last_at)
		VALUES ($1, 'grn:acme', 'grn:acme/iam/bot/one', now(), now())`, thread)
	execSQL(t, p, `INSERT INTO email_sends (key, id, org_grn, bot_grn, thread_id, address_id, state, revision, why,
		automatic, request_digest, size, attachments, created_at, state_at, cleared_at)
		VALUES (gen_random_uuid(), gen_random_uuid(), 'grn:acme', 'grn:acme/iam/bot/one', $1, gen_random_uuid(),
			'refused', 1, '{}', false, decode(repeat('00', 32), 'hex'), 0, 0, now(), now(), now())`, thread)

	if err := m.Migrate(emailExpiryMigration); !errors.Is(err, migrate.ErrNoChange) {
		require.NoError(t, err)
	}
	require.NoError(t, m.Steps(-1), "down")
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM email_sends`))
	require.NoError(t, m.Up(), "and up again")
}

// emailExpiryMigration is the migration that lets a send be cleared.
const emailExpiryMigration = 309
