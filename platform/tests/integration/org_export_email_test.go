package integration_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/emersion/go-message/mail"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam/lib/cowork"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	agentemailpg "github.com/garamsh/garam-server/platform/internal/agentemail/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/seal"
)

// sealEmail seals said as the mail store does, for the row of.
func sealEmail(t *testing.T, w sealedWorld, of uuid.UUID, column, said string, more ...string) (sealed []byte, version int32) {
	t.Helper()
	require.NoError(t, w.store.WithSpaceKeys(t.Context(), "seal a test's email", func(_ pgx.Tx, keys seal.Keys) error {
		key, err := keys.Write(t.Context(), seal.Owner{GRN: w.org.String()})
		if err != nil {
			return err
		}
		derived, err := key.Derive(seal.Emails, of.String())
		if err != nil {
			return err
		}
		row := w.org.String()
		for _, part := range more {
			row += " " + part
		}
		version = key.Version()
		sealed, err = derived.SealText(seal.Place{Column: column, Row: row}, said)
		return err
	}))
	return sealed, version
}

// storedFile puts content in the store as one sealed piece of a file,
// and answers its sealed key.
func storedFile(t *testing.T, w sealedWorld, of uuid.UUID, column, object, file string, content []byte) []byte {
	t.Helper()
	key := cowork.NewFileKey()
	sealed, err := cowork.SealPiece(key, cowork.Piece{File: file, Size: int64(len(content)), Object: object}, content)
	require.NoError(t, err)
	require.NoError(t, w.files.Store.Put(t.Context(), object, sealed))
	fileKey, _ := sealEmail(t, w, of, column, base64.StdEncoding.EncodeToString(key[:]), "0")
	return fileKey
}

// companyEmail is what keepCompanyEmail wrote.
type companyEmail struct {
	thread, address, email, send uuid.UUID
}

// keepReceived writes an email that came, whose words say kind.
func keepReceived(t *testing.T, w sealedWorld, k companyEmail, id uuid.UUID, kind string, spam, held bool) {
	t.Helper()
	// The subject of one that is out says its kind, which the file is
	// searched for.
	subject := w.word + " heading"
	if spam || held {
		subject = w.word + " " + kind
	}
	content, err := json.Marshal(map[string]any{
		"from":    []map[string]string{{"Name": w.word + " writer", "Address": "writer@example.com"}},
		"to":      []map[string]string{{"Address": "bot@example.com"}},
		"subject": subject, "text": w.word + " " + kind, "message_id": "a@example.com",
		"attachments": []map[string]string{{"name": w.word + " paper.txt", "type": "text/plain"}},
	})
	require.NoError(t, err)
	sealed, version := sealEmail(t, w, id, agentemail.ColumnEmail, string(content))
	execSQL(t, w.pool, `INSERT INTO emails (id, org_grn, bot_grn, thread_id, address_id, source_id, received_at, size,
		attachments, spam, virus, sender_known, automatic, cut, attachments_dropped, repeated, held, kept_at,
		virus_checked, subject_signed, content_sealed, key_version)
		VALUES ($1, $2, $3, $4, $5, $6, now(), 10, 1, $7, false, true, false, false, false, false, $8, now(), true, true, $9, $10)`,
		id, w.org.String(), w.keeper.String(), k.thread, k.address, w.word+"-source-"+id.String(), spam, held, sealed, version)
}

// keepCompanyEmail writes an email of each kind into w, sealed.
func keepCompanyEmail(t *testing.T, w sealedWorld) companyEmail {
	t.Helper()
	k := companyEmail{thread: uuid.New(), address: uuid.New(), email: uuid.New(), send: uuid.New()}
	org, bot := w.org.String(), w.keeper.String()
	execSQL(t, w.pool, `INSERT INTO email_threads (id, org_grn, bot_grn, created_at, last_at) VALUES ($1, $2, $3, now(), now())`,
		k.thread, org, bot)
	name, version := sealEmail(t, w, k.address, agentemail.ColumnAddress, w.word+"-mailbox")
	execSQL(t, w.pool, `INSERT INTO email_addresses (id, org_grn, domain_id, kind, name_sealed, name_digest, key_version, created_at)
		SELECT $1, $2, id, 'own', $3, sha256($3), $4, now() FROM email_domains WHERE org_grn = $2 LIMIT 1`,
		k.address, org, name, version)

	keepReceived(t, w, k, k.email, "letter", false, false)
	keepReceived(t, w, k, uuid.New(), "junk", true, false)
	keepReceived(t, w, k, uuid.New(), "parked", false, true)
	file := k.email.String() + "/0"
	fileKey := storedFile(t, w, k.email, agentemail.ColumnFileKey, "email/"+file+"/0", file, []byte("what came with it"))
	execSQL(t, w.pool, `INSERT INTO email_attachments (email_id, number, org_grn, size, file_key_sealed, key_version)
		VALUES ($1, 0, $2, $3, $4, $5)`, k.email, org, len("what came with it"), fileKey, version)

	content, err := json.Marshal(agentemail.SendContent{
		FromName: w.word + " sender", To: []string{"writer@example.com"}, Subject: w.word + " title", Text: w.word + " posted",
		InReplyTo: "<a@example.com>",
	})
	require.NoError(t, err)
	sealed, version := sealEmail(t, w, k.send, agentemail.ColumnSend, string(content))
	execSQL(t, w.pool, `INSERT INTO email_sends (key, id, org_grn, bot_grn, thread_id, address_id, state, revision, why,
		automatic, answers_email, request_digest, size, attachments, created_at, state_at, again, service_id,
		content_sealed, key_version)
		VALUES ($1, $2, $3, $4, $5, $6, 'sent', 1, ARRAY['first_time'], false, $7, sha256('a request'), 10, 1,
			now(), now(), $8, $9, $10, $11)`,
		k.send, uuid.New(), org, bot, k.thread, k.address, k.email, uuid.New(), w.word+"-service", sealed, version)
	what, version := sealEmail(t, w, k.send, agentemail.ColumnSendAttachment,
		`{"name": "`+w.word+` enclosure.txt", "type": "text/plain"}`, strconv.Itoa(0))
	copied := uuid.New()
	file = copied.String() + "/0"
	fileKey = storedFile(t, w, k.send, agentemail.ColumnSendFileKey, "email-send/"+file+"/0", file, []byte("what went with it"))
	execSQL(t, w.pool, `INSERT INTO email_send_attachments (send_key, number, org_grn, size, copy, what_sealed, file_key_sealed, key_version)
		VALUES ($1, 0, $2, $3, $4, $5, $6, $7)`, k.send, org, len("what went with it"), copied, what, fileKey, version)
	execSQL(t, w.pool, `INSERT INTO email_sending_states (org_grn, stopped_at, resumed_at)
		VALUES ($1, now() - interval '9 hours', now() - interval '10 hours')`, org)
	return k
}

// written is an export's Writer that keeps what a part writes.
type written struct {
	older  int
	files  map[string]*bytes.Buffer
	passed []orgexport.Item
}

func (w *written) Read(ctx context.Context, read func(context.Context) error) error { return read(ctx) }
func (w *written) Pass(item orgexport.Item)                                         { w.passed = append(w.passed, item) }
func (w *written) LeaveOutOlder(n int)                                              { w.older += n }
func (w *written) Create(name string, _ bool) (io.Writer, error) {
	w.files[name] = &bytes.Buffer{}
	return w.files[name], nil
}

// attached are the names and contents of an .eml's attachments.
func attached(t *testing.T, eml []byte) map[string]string {
	t.Helper()
	r, err := mail.CreateReader(bytes.NewReader(eml))
	require.NoError(t, err)
	out := map[string]string{}
	for {
		part, err := r.NextPart()
		if err == io.EOF {
			return out
		}
		require.NoError(t, err)
		if h, ok := part.Header.(*mail.AttachmentHeader); ok {
			name, err := h.Filename()
			require.NoError(t, err)
			body, err := io.ReadAll(part.Body)
			require.NoError(t, err)
			out[name] = string(body)
		}
	}
}

func exportedEmail(t *testing.T, w sealedWorld) *written {
	t.Helper()
	out := &written{files: map[string]*bytes.Buffer{}}
	require.NoError(t, agentemailpg.NewExport(w.pool, w.store, w.files.Store).WriteExport(t.Context(), w.org, out))
	return out
}

func TestOrgExport_HoldsTheNewestEmailsAndSaysHowManyItLeavesOut(t *testing.T) {
	w := newSealedWorld(t, "exportmost")
	writeCompanyRows(t, w, "email_domains", 0, 1)
	k := keepCompanyEmail(t, w)
	execSQL(t, w.pool, `UPDATE email_sends SET created_at = now() - interval '1 day'`)
	export := agentemailpg.NewExport(w.pool, w.store, w.files.Store)
	export.Most = 1
	out := &written{files: map[string]*bytes.Buffer{}}
	require.NoError(t, export.WriteExport(t.Context(), w.org, out))

	assert.Equal(t, 1, out.older)
	out.emlOf(t, k.email)
	var records string
	for name, body := range out.files {
		assert.False(t, strings.HasSuffix(name, k.send.String()+".eml"), "the older one has no file")
		if name == orgexport.FolderEmail+"/sent.jsonl" {
			records = body.String()
		}
	}
	assert.Contains(t, records, k.send.String(), "its record stays")
}

// A send's file says that it was made again and how the send stood.
func TestOrgExport_AnEmlSaysItWasMadeAgain(t *testing.T) {
	w := newSealedWorld(t, "exportremade")
	writeCompanyRows(t, w, "email_domains", 0, 1)
	k := keepCompanyEmail(t, w)
	out := exportedEmail(t, w)

	for id, state := range map[uuid.UUID]string{k.email: "", k.send: "sent"} {
		r, err := mail.CreateReader(bytes.NewReader(out.emlOf(t, id)))
		require.NoError(t, err)
		assert.Equal(t, "yes", r.Header.Get("X-Garam-Remade"))
		assert.Equal(t, state, r.Header.Get("X-Garam-State"))
	}
}

// The times of a file are in UTC whatever zone the database's session is
// in.
func TestOrgExport_EmailSaysItsTimesInUTC(t *testing.T) {
	w := newSealedWorld(t, "exportzone")
	writeCompanyRows(t, w, "email_domains", 0, 1)
	keepCompanyEmail(t, w)
	zoned := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(c *pgxpool.Config) {
		c.ConnConfig.RuntimeParams["timezone"] = "Asia/Seoul"
	})
	out := &written{files: map[string]*bytes.Buffer{}}
	require.NoError(t, agentemailpg.NewExport(zoned, w.store, w.files.Store).WriteExport(t.Context(), w.org, out))

	var records strings.Builder
	for name, body := range out.files {
		if strings.HasSuffix(name, ".jsonl") {
			records.WriteString(body.String())
		}
	}
	assert.Contains(t, records.String(), "+00:00")
	assert.NotContains(t, records.String(), "+09:00")
}

// emlOf is the .eml whose name ends with the ID.
func (w *written) emlOf(t *testing.T, id uuid.UUID) []byte {
	t.Helper()
	for name, body := range w.files {
		if strings.HasSuffix(name, id.String()+".eml") {
			return body.Bytes()
		}
	}
	require.Fail(t, "no .eml", "of %s", id)
	return nil
}

func TestOrgExport_EmailGoesWithItsAttachmentsAndPassesWhatDoesNotOpen(t *testing.T) {
	w := newSealedWorld(t, "exportmail")
	writeCompanyRows(t, w, "email_domains", 0, 1)
	k := keepCompanyEmail(t, w)
	execSQL(t, w.pool, `INSERT INTO email_domains (id, org_grn, name, proof, receives, records, state, changes, created_at,
		next_look_at, made_at_service, org_gone) VALUES (gen_random_uuid(), $1, 'former.example.com', 'p', true, '[]', 'ended',
		'[]', now(), now(), false, true)`, w.org.String())
	// More than one page of rows, each of which has to be reached.
	var more []uuid.UUID
	for range orgexport.PageSize + 1 {
		id := uuid.New()
		keepReceived(t, w, k, id, "letter", false, false)
		more = append(more, id)
	}

	states, err := documentpg.New(w.pool, yjsEngine(t), spaceKeys(t)).Check(t.Context())
	require.NoError(t, err)
	opened := map[string]bool{}
	for _, state := range states {
		if state.Table == "email_sends" || state.Table == "email_send_attachments" {
			opened[state.Table] = state.Unopened == 0
		}
	}
	assert.Equal(t, map[string]bool{"email_sends": true, "email_send_attachments": true}, opened)

	out := exportedEmail(t, w)
	assert.Empty(t, out.passed)
	assert.Equal(t, "what came with it", attached(t, out.emlOf(t, k.email))[w.word+" paper.txt"])
	assert.Equal(t, "what went with it", attached(t, out.emlOf(t, k.send))[w.word+" enclosure.txt"])
	assert.Contains(t, string(out.emlOf(t, k.send)), "-mailbox@", "a send is from the bot's address")
	emls := 0
	for name := range out.files {
		if strings.HasSuffix(name, ".eml") {
			emls++
		}
	}
	// The one that came, the more of them and the send: no spam and none held.
	assert.Equal(t, len(more)+2, emls)
	assert.Len(t, strings.Split(strings.TrimSpace(out.files["email/received.jsonl"].String()), "\n"), len(more)+1)
	assert.NotContains(t, out.files["organization/email-domains.json"].String(), "former.example.com",
		"a former organization's domain of the same name")

	var copied uuid.UUID
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT copy FROM email_send_attachments`).Scan(&copied))
	require.NoError(t, w.files.Store.Delete(t.Context(), []string{"email-send/" + copied.String() + "/0/0"}))
	execSQL(t, w.pool, `UPDATE emails SET content_sealed = set_byte(content_sealed, length(content_sealed) - 1,
		(get_byte(content_sealed, length(content_sealed) - 1) + 1) % 256) WHERE id = $1`, more[0])
	out = exportedEmail(t, w)
	assert.ElementsMatch(t, []orgexport.Item{
		{Kind: orgexport.KindEmail, ID: more[0].String()},
		{Kind: orgexport.KindEmail, ID: k.send.String()},
	}, out.passed)
	assert.Contains(t, string(out.emlOf(t, k.send)), w.word+" posted", "the words of one whose file is gone")
}
