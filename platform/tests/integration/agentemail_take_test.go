package integration_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-msgauth/dkim"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/letter"
	agentemailpg "github.com/garamsh/garam-server/platform/internal/agentemail/postgres"
	"github.com/garamsh/garam-server/platform/internal/agentemail/source"
	sourcememory "github.com/garamsh/garam-server/platform/internal/agentemail/source/memory"
	blobmemory "github.com/garamsh/garam-server/platform/internal/blob/memory"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam/lib/grn"
)

type room struct{ left, limit int64 }

func (r *room) Room(context.Context, grn.GRN) (int64, int64, error) { return r.left, r.limit, nil }

// takeWorld is an address world whose bot support@ takes email.
type takeWorld struct {
	*addressWorld
	source      *sourcememory.Source
	files       *blobmemory.Store
	room        *room
	inbox       *agentemailpg.Inbox
	taker       *agentemail.Taker
	clock       time.Time
	sent        int
	unaddressed int
	setAside    int
}

func newTakeWorld(t *testing.T) *takeWorld {
	t.Helper()
	w := &takeWorld{addressWorld: newAddressWorld(t), files: blobmemory.New(), room: &room{left: 1 << 30, limit: 1 << 30}}
	w.turnOn(w.cluster, "support")
	// After the domain's connection, whichever clock is ahead.
	w.clock = time.Now()
	if w.now.After(w.clock) {
		w.clock = w.now
	}
	w.clock = w.clock.Add(time.Second)
	w.source = sourcememory.New(func() time.Time { return w.clock })
	w.inbox = agentemailpg.NewInbox(w.pool, keySpace(t, w.pool), w.files, w.room, 20)
	w.taker = &agentemail.Taker{
		Source: w.source, Inbox: w.inbox, Lookup: func(string) ([]string, error) { return nil, nil },
		Limits: agentemail.Limits{PerAddress: 20, PerOrg: 100}, Now: func() time.Time { return w.clock },
		Unaddressed: func() { w.unaddressed++ }, SetAside: func() { w.setAside++ }, Logger: slog.New(slog.DiscardHandler),
	}
	return w
}

func rawEmail(id, subject, text string, headers ...string) []byte {
	all := append([]string{
		"From: Kim <kim@elsewhere.test>", "To: support@acme.example", "Message-ID: <" + id + "@elsewhere.test>",
		"Subject: " + subject,
	}, headers...)
	return []byte(strings.Join(all, "\r\n") + "\r\n\r\n" + text + "\r\n")
}

func withAttachment(id, content string) []byte {
	return []byte(strings.Join([]string{
		"From: kim@elsewhere.test", "Message-ID: <" + id + "@elsewhere.test>", "Content-Type: multipart/mixed; boundary=b",
		"", "--b", "Content-Type: text/plain", "", "see the file", "--b", "Content-Type: application/octet-stream",
		`Content-Disposition: attachment; filename="secret-plans.bin"`, "", content, "--b--", "",
	}, "\r\n"))
}

func (w *takeWorld) deliver(raw []byte, change ...func(*source.Taken)) string {
	w.sent++
	taken := source.Taken{ID: "email-" + string(rune('a'+w.sent)), To: []string{"Support@acme.example"}, ReceivedAt: w.clock}
	for _, c := range change {
		c(&taken)
	}
	w.source.Deliver(taken, raw)
	return taken.ID
}

func (w *takeWorld) take() {
	w.t.Helper()
	require.NoError(w.t, w.taker.TakeOne(context.Background()))
}

// sealedSize is what the sealed texts of the emails take.
func (w *takeWorld) sealedSize() int {
	w.t.Helper()
	return countRows(w.t, w.pool, `SELECT coalesce(sum(octet_length(content_sealed)), 0) FROM emails`)
}

// waiting says whether the source still has an email, however long it is
// hidden, and has it shown again at once.
func (w *takeWorld) waiting() bool {
	w.t.Helper()
	now := w.clock
	w.clock = now.Add(24 * time.Hour)
	taken, err := w.source.Take(context.Background())
	w.clock = now
	if err != nil {
		require.ErrorIs(w.t, err, source.ErrNone)
		return false
	}
	require.NoError(w.t, w.source.Later(context.Background(), taken, 0))
	return true
}

func (w *takeWorld) count(where string) int {
	w.t.Helper()
	return countRows(w.t, w.pool, "SELECT count(*) FROM "+where)
}

func TestAgentEmailTake_KeepsAnEmailSealedWithARowForTheBotAndWhoIsResponsible(t *testing.T) {
	w := newTakeWorld(t)
	w.deliver(withAttachment("one", "the plans in plain words"))
	w.take()

	assert.False(t, w.waiting(), "a kept email is done with")
	assert.Equal(t, 1, w.count(`emails WHERE NOT spam AND NOT virus AND NOT held AND attachments = 1`))
	assert.Equal(t, 1, w.count(`email_threads`))
	for _, owner := range []grn.GRN{w.cluster, w.ada} {
		assert.Equal(t, 1, w.count(`inbox_rows WHERE kind = 'mail' AND of_type = 'email' AND owner_grn = '`+owner.String()+`'`), owner)
	}
	assert.Equal(t, 2, w.count(`inbox_rows`))
	assert.Zero(t, w.count(`emails e WHERE position('see the file'::bytea IN e.content_sealed) > 0
		OR position('secret-plans'::bytea IN e.content_sealed) > 0`))
	states, err := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t)).Check(t.Context())
	require.NoError(t, err)
	opened := map[string]bool{}
	for _, state := range states {
		if state.Table == "emails" || state.Table == "email_attachments" {
			opened[state.Table] = state.Unopened == 0
		}
	}
	assert.Equal(t, map[string]bool{"emails": true, "email_attachments": true}, opened)

	var stored []string
	for o, err := range w.files.List(t.Context()) {
		require.NoError(t, err)
		data, err := w.files.Get(t.Context(), o.Name)
		require.NoError(t, err)
		assert.NotContains(t, string(data), "the plans in plain words")
		stored = append(stored, o.Name)
	}
	require.Len(t, stored, 1)
	assert.True(t, strings.HasPrefix(stored[0], "email/"), "Cowork's sweep leaves the name alone")
	assert.Zero(t, w.count(`email_object_deletions`), "a written email's pieces are not to be deleted")
	taken, err := w.inbox.Bytes(t.Context(), w.a)
	require.NoError(t, err)
	assert.EqualValues(t, len("the plans in plain words")+w.sealedSize(), taken, "the attachment and the sealed text")

	// Deleted with their email, the pieces are listed by the trigger.
	execSQL(t, w.pool, `DELETE FROM email_threads`)
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM email_object_deletions WHERE object = $1`, stored[0]))
	assert.Zero(t, w.count(`inbox_rows`))
}

func TestAgentEmailTake_DropsAttachmentsPastEmailsShareAndSaysSo(t *testing.T) {
	for name, r := range map[string]room{
		"past a fifth of the storage": {left: 1000, limit: 100},
		"no storage left":             {left: 1, limit: 1000},
	} {
		t.Run(name, func(t *testing.T) {
			w := newTakeWorld(t)
			*w.room = r
			w.deliver(withAttachment("one", strings.Repeat("x", 30)))
			w.take()
			assert.Equal(t, 1, w.count(`emails WHERE attachments_dropped AND attachments = 1`))
			assert.Zero(t, w.count(`email_attachments`))
		})
	}
}

func TestAgentEmailTake_KeepsAVirusesHeadAloneAndMarksSpam(t *testing.T) {
	w := newTakeWorld(t)
	w.deliver(withAttachment("one", "payload"), func(t *source.Taken) { t.Virus = source.Failed })
	w.take()
	assert.Equal(t, 1, w.count(`emails WHERE virus AND attachments = 0 AND NOT spam`))
	assert.Zero(t, w.count(`email_attachments`))

	for _, spam := range []func(*source.Taken){
		func(t *source.Taken) { t.Spam = source.Failed },
		func(t *source.Taken) { t.DMARC, t.Asks = source.Failed, source.AsksQuarantine },
		func(t *source.Taken) { t.DMARC, t.Asks = source.Failed, source.AsksReject },
	} {
		w.deliver(rawEmail("spam", "s", "t"), spam)
		w.take()
	}
	assert.Equal(t, 3, w.count(`emails WHERE spam`))
	rows := w.count(`inbox_rows`)
	w.deliver(withAttachment("unwanted", "payload"), func(t *source.Taken) { t.Spam = source.Failed })
	w.take()
	assert.Equal(t, 1, w.count(`emails WHERE spam AND attachments = 1 AND attachments_dropped`))
	assert.Zero(t, w.count(`email_attachments`))
	assert.Zero(t, w.count(`email_object_deletions`), "none of its pieces is written")
	assert.Equal(t, rows, w.count(`inbox_rows`), "spam tells nobody")
	w.deliver(rawEmail("fine", "s", "t"), func(t *source.Taken) { t.DMARC = source.Failed })
	w.take()
	assert.Equal(t, 4, w.count(`emails WHERE spam`), "a failure the sender asks nothing for is not spam")
}

func TestAgentEmailTake_CountsAndDeletesEmailToNoAddress(t *testing.T) {
	w := newTakeWorld(t)
	w.deliver(rawEmail("one", "s", "t"), func(t *source.Taken) { t.To = []string{"nobody@acme.example", "x@other.test"} })
	w.take()
	assert.Equal(t, 1, w.unaddressed)
	assert.False(t, w.waiting())
	assert.Zero(t, w.count(`emails`))
}

func TestAgentEmailTake_LeavesAtTheSourceWhatIsPastTheHoursBound(t *testing.T) {
	for name, limits := range map[string]agentemail.Limits{
		"the address": {PerAddress: 1, PerOrg: 100}, "the organization": {PerAddress: 100, PerOrg: 1},
	} {
		t.Run(name, func(t *testing.T) {
			w := newTakeWorld(t)
			w.taker.Limits = limits
			w.deliver(rawEmail("one", "s", "t"))
			w.take()
			w.deliver(rawEmail("two", "s", "t"))
			w.take()
			assert.Equal(t, 1, w.count(`emails`))
			require.True(t, w.waiting())

			w.clock = w.clock.Add(time.Hour + time.Second)
			w.take()
			assert.Equal(t, 2, w.count(`emails`))
			assert.False(t, w.waiting())
		})
	}
}

func TestAgentEmailTake_SetsAsideAnEmailItCannotReadAndTellsWhoIsResponsible(t *testing.T) {
	w := newTakeWorld(t)
	id := w.deliver([]byte("no header here\r\n\r\n"))
	for range 4 {
		w.take()
		require.True(t, w.waiting())
	}
	assert.Zero(t, w.count(`inbox_rows`))
	w.take()
	assert.Equal(t, 1, w.count(`email_take_failures WHERE attempts = 5 AND set_aside_at IS NOT NULL`))
	assert.Equal(t, 1, w.count(`inbox_rows WHERE of_type = 'unread' AND owner_grn = '`+w.ada.String()+`'`))
	assert.Equal(t, 1, w.count(`inbox_rows`))

	assert.Equal(t, 1, w.setAside)

	// Set aside, it is not tried again and stays at the source.
	require.True(t, w.waiting())
	w.take()
	assert.Equal(t, 1, w.count(`email_take_failures WHERE attempts = 5`))
	require.True(t, w.waiting(), id)

	n, err := w.inbox.Retry(t.Context())
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
	w.take()
	assert.Equal(t, 1, w.count(`email_take_failures WHERE attempts = 1 AND set_aside_at IS NULL`))
}

func TestAgentEmailTake_TakesTheUnreadRowAwayOnceTheEmailIsRead(t *testing.T) {
	w := newTakeWorld(t)
	w.deliver(rawEmail("one", "s", "t"))
	var bot, org string
	var address uuid.UUID
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT h.org_grn, h.bot_grn, h.address_id FROM email_address_holders h`).
		Scan(&org, &bot, &address))
	to := agentemail.Recipient{Org: w.a, Bot: w.cluster, AddressID: address, Responsible: w.ada}
	for range 5 {
		_, err := w.inbox.Failed(t.Context(), "email-b", to, 5)
		require.NoError(t, err)
	}
	require.Equal(t, 1, w.count(`inbox_rows WHERE of_type = 'unread'`))
	_, err := w.inbox.Retry(t.Context())
	require.NoError(t, err)
	assert.Zero(t, w.count(`inbox_rows WHERE of_type = 'unread'`), "the source may not have it any more")

	w.take()
	assert.Zero(t, w.count(`inbox_rows WHERE of_type = 'unread'`))
	assert.Equal(t, 2, w.count(`inbox_rows WHERE of_type = 'email'`))
}

func TestAgentEmailTake_ClearsTheStoreOfWhatNoEmailHolds(t *testing.T) {
	w := newTakeWorld(t)
	w.deliver(withAttachment("one", "bytes"))
	w.take()
	execSQL(t, w.pool, `DELETE FROM email_threads`)
	require.NoError(t, w.inbox.ClearObjects(t.Context()))
	for o, err := range w.files.List(t.Context()) {
		require.NoError(t, err)
		t.Errorf("%s is left", o.Name)
	}
	assert.Zero(t, w.count(`email_object_deletions`))
}

func TestAgentEmailTake_KeepsNothingOfAnEmailItAlreadyTook(t *testing.T) {
	w := newTakeWorld(t)
	w.deliver(rawEmail("one", "s", "t"))
	w.take()
	// The source shows it again where the end of the take was lost, and
	// the address has no room for another.
	w.taker.Limits.PerAddress = 1
	w.sent--
	w.deliver(rawEmail("one", "s", "t"))
	w.take()
	assert.Equal(t, 1, w.count(`emails`))
	assert.False(t, w.waiting())
}

func TestAgentEmailTake_JoinsNoThreadForASenderItDoesNotKnow(t *testing.T) {
	w := newTakeWorld(t)
	w.deliver(rawEmail("one", "s", "t"))
	w.take()
	w.deliver(rawEmail("two", "Re: s", "t", "In-Reply-To: <one@elsewhere.test>"))
	w.take()
	assert.Equal(t, 2, w.count(`email_threads`))
	assert.Zero(t, w.count(`email_thread_parties`))
}

// Anyone can write a Message-ID in another's name, so only what a known
// sender sent says that one was had already.
func TestAgentEmailTake_MarksOneItHadAlreadyFromAKnownSender(t *testing.T) {
	w := newTakeWorld(t)
	key := newDomainKey(t)
	w.taker.Lookup = func(string) ([]string, error) { return []string{key.txt}, nil }
	w.deliver(rawEmail("same", "s", "t"))
	w.take()
	w.deliver(key.sign(t, rawEmail("same", "s", "t")))
	w.take()
	assert.Zero(t, w.count(`emails WHERE repeated`), "the first was from nobody known")
	w.deliver(key.sign(t, rawEmail("same", "s", "t")))
	w.take()
	assert.Equal(t, 1, w.count(`emails WHERE repeated`))
	assert.Equal(t, 3, w.count(`emails`))
}

func TestAgentEmailTake_HoldsWhatComesWhileItsDomainDoesNotReceive(t *testing.T) {
	w := newTakeWorld(t)
	execSQL(t, w.pool, `UPDATE email_domains SET state = 'stopped',
		changes = changes || jsonb_build_array(jsonb_build_object('state', 'stopped', 'at', $1::timestamptz))`, w.clock)
	w.clock = w.clock.Add(time.Second)
	w.deliver(rawEmail("one", "s", "t"))
	w.take()
	assert.Equal(t, 1, w.count(`emails WHERE held AND thread_id IS NULL`))
	assert.Zero(t, w.count(`email_threads`))
	assert.Zero(t, w.count(`inbox_rows`))
}

// A domain in doubt sends nothing and receives as it did (garam ADR-0482
// decision 3).
func TestAgentEmailTake_ReceivesAsUsualWhileItsDomainIsInDoubt(t *testing.T) {
	w := newTakeWorld(t)
	execSQL(t, w.pool, `UPDATE email_domains SET state = 'doubted',
		changes = changes || jsonb_build_array(jsonb_build_object('state', 'doubted', 'at', $1::timestamptz))`, w.clock)
	w.clock = w.clock.Add(time.Second)
	w.deliver(rawEmail("one", "s", "t"))
	w.take()
	assert.Equal(t, 1, w.count(`emails WHERE NOT held AND thread_id IS NOT NULL`))
	assert.Equal(t, 2, w.count(`inbox_rows`))
}

// Cowork counts what email takes with its own files (ADR-0476 decision 8).
func TestAgentEmailTake_ItsAttachmentsCountInTheOrganizationsStorage(t *testing.T) {
	w := newTakeWorld(t)
	w.deliver(withAttachment("one", strings.Repeat("x", 30)))
	w.take()

	files := filesIn(w.files)
	files.Beside = w.inbox.Bytes
	usage, err := documentpg.New(w.pool, nil, spaceKeys(t)).WithFiles(files).FilesUsage(t.Context(), w.a)
	require.NoError(t, err)
	assert.EqualValues(t, 30+w.sealedSize(), usage.Used)
}

// domainKey signs as a sender's domain does, and answers the record of its
// key.
type domainKey struct {
	key *rsa.PrivateKey
	txt string
}

func newDomainKey(t *testing.T) domainKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	public, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	require.NoError(t, err)
	return domainKey{key: key, txt: "v=DKIM1; k=rsa; p=" + base64.StdEncoding.EncodeToString(public)}
}

func (k domainKey) sign(t *testing.T, raw []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	require.NoError(t, dkim.Sign(&out, bytes.NewReader(raw), &dkim.SignOptions{
		Domain: "elsewhere.test", Selector: "s", Signer: k.key,
		HeaderKeys: []string{"From", "To", "Message-ID", "In-Reply-To", "Subject"},
	}))
	return out.Bytes()
}

func TestAgentEmailTake_JoinsAThreadOnlyForAKnownSenderWhoTookPart(t *testing.T) {
	w := newTakeWorld(t)
	key := newDomainKey(t)
	w.taker.Lookup = func(string) ([]string, error) { return []string{key.txt}, nil }
	w.deliver(key.sign(t, rawEmail("one", "s", "t")))
	w.take()
	require.Equal(t, 1, w.count(`emails WHERE sender_known`))
	var thread uuid.UUID
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT id FROM email_threads`).Scan(&thread))
	require.NoError(t, w.inbox.KeepID(t.Context(), w.a, w.cluster, thread, "drawn@garam.test"))

	answer := func(id, from string) []byte {
		raw := rawEmail(id, "Re: s", "t", "In-Reply-To: <drawn@anywhere.test>")
		return bytes.Replace(raw, []byte("Kim <kim@elsewhere.test>"), []byte(from), 1)
	}
	inThread := func() int { return countRows(t, w.pool, `SELECT count(*) FROM emails WHERE thread_id = $1`, thread) }

	w.deliver(answer("unsigned", "Kim <kim@elsewhere.test>"))
	w.take()
	assert.Equal(t, 1, inThread(), "a sender nobody signed for starts its own")

	w.deliver(key.sign(t, answer("stranger", "lee@elsewhere.test")))
	w.take()
	assert.Equal(t, 1, inThread(), "a stranger who names the ID starts its own")

	w.deliver(key.sign(t, answer("two", "Kim <kim@elsewhere.test>")))
	w.take()
	assert.Equal(t, 2, inThread())
	assert.Equal(t, 3, w.count(`email_threads`))
}

// Either alone is no reason to join: a sender garam knows, and a header
// the signature covers.
func TestAgentEmailTake_AsksBothThatTheSenderIsKnownAndTheHeaderCovered(t *testing.T) {
	w := newTakeWorld(t)
	to, found, err := w.inbox.Recipient(t.Context(), "support@acme.example", w.clock)
	require.NoError(t, err)
	require.True(t, found)
	keep := func(id string, known bool, covers map[string]bool) {
		read, err := letter.Read(rawEmail(id, "s", "t", "In-Reply-To: <drawn@garam.test>"))
		require.NoError(t, err)
		require.NoError(t, w.inbox.Keep(t.Context(), to, agentemail.Arrival{
			SourceID: id, ReceivedAt: w.clock, KeptAt: w.clock, Letter: read,
			Judgement: agentemail.Judgement{SenderKnown: known, Covers: covers},
		}))
	}
	covered := map[string]bool{"in-reply-to": true}
	keep("first", true, nil)
	var thread uuid.UUID
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT id FROM email_threads`).Scan(&thread))
	require.NoError(t, w.inbox.KeepID(t.Context(), w.a, w.cluster, thread, "drawn@garam.test"))

	keep("unknown", false, covered)
	keep("uncovered", true, nil)
	assert.Equal(t, 3, w.count(`email_threads`))
	keep("both", true, covered)
	assert.Equal(t, 3, w.count(`email_threads`))
}

// The address was the bot's and the domain was not yet the
// organization's: what came then was for whoever had it.
func TestAgentEmailTake_ShowsNothingReceivedBeforeTheDomainWasTheOrganizations(t *testing.T) {
	w := newTakeWorld(t)
	connected := w.clock.Add(10 * time.Second)
	execSQL(t, w.pool, `UPDATE email_domains
		SET changes = jsonb_build_array(jsonb_build_object('state', 'connected', 'at', $1::timestamptz))`, connected)
	w.deliver(rawEmail("before", "s", "t"))
	w.take()
	assert.Equal(t, 1, w.unaddressed)
	assert.Zero(t, w.count(`emails`))

	w.clock = connected.Add(time.Second)
	w.deliver(rawEmail("after", "s", "t"))
	w.take()
	assert.Equal(t, 1, w.count(`emails`))
}
