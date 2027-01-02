package integration_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	outboxmemory "github.com/garamsh/garam-server/platform/internal/agentemail/outbox/memory"
	agentemailpg "github.com/garamsh/garam-server/platform/internal/agentemail/postgres"
	blobmemory "github.com/garamsh/garam-server/platform/internal/blob/memory"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/registration"
)

func TestAgentEmailHTTP_ABotSendsCopiesOfWhatItMayRead(t *testing.T) {
	h := newEmailHTTP(t)
	outbox, files, space := outboxmemory.New(), blobmemory.New(), &room{left: 1 << 30, limit: 1 << 30}
	sends := agentemailpg.NewSends(h.p, keySpace(t, h.p),
		agentemail.SendLimits{Bot: 100, Org: 100, Deployment: 100}, stopAt, time.Now).WithFiles(files, space)
	h.api.WithEmailSends(&agentemail.Outbound{
		Sends: sends, Standing: sends, Outbox: outbox, Logger: slog.New(slog.DiscardHandler),
	})
	_, body := h.privateBot("allow", nil)

	page := h.page("Plan", "page")["id"].(string)
	h.write(page, "as it was")
	file := h.page("numbers.csv", "file")
	_, err := h.store.PutFile(context.Background(), h.acme, adaGRN, file["id"].(string), versionOf(file), []byte("1,2,3\n"))
	require.NoError(t, err)
	link := func(id string) string { return "grn:acme/iam/document/" + id }
	with := func(links ...string) map[string]any {
		b := body("kim@elsewhere.test")
		b["attachments"] = links
		return b
	}
	ask := func(b map[string]any) (int, map[string]any) {
		status, _, got := h.do("bot", http.MethodPost, privateSends, b)
		return status, got
	}

	thrown := h.page("Old", "page")["id"].(string)
	_, err = h.store.TrashNode(context.Background(), h.acme, adaGRN, thrown, nil)
	require.NoError(t, err)
	for what, refused := range map[string]struct {
		link string
		want int
	}{
		"another organization's":  {"grn:other/iam/document/" + page, http.StatusBadRequest},
		"what is no page or file": {"grn:acme/iam/bot/support", http.StatusBadRequest},
		"an address":              {"https://elsewhere.test/a", http.StatusBadRequest},
		"one that is not there":   {link("00000000-0000-0000-0000-000000000000"), http.StatusNotFound},
		"one in the trash":        {link(thrown), http.StatusNotFound},
	} {
		status, got := ask(with(refused.link))
		assert.Equal(t, refused.want, status, "%s: %v", what, got)
	}
	// A page the owner may not read is not sent, and the bot is asked of it
	// with its owner.
	owner := mustGRN(t, adaGRN)
	resource := mustGRN(t, link(page))
	h.decisions.forbidOn(owner, org.ActionDocumentRead, resource)
	status, unread := ask(with(link(page)))
	assert.Equal(t, http.StatusNotFound, status, "the owner may not read it: %v", unread)
	assert.True(t, slices.ContainsFunc(h.decisions.questions(), func(q policydecision.Question) bool {
		return q.Subject == owner && q.Actor == registration.NewBotGRN(h.acme, "private") &&
			q.Action == org.ActionDocumentRead && q.Resource == resource
	}), "the bot is asked with its owner")
	h.decisions.forbidOns = nil

	// What the email would be refused for anyway is answered before what
	// is attached is read.
	execSQL(t, h.p, `INSERT INTO email_sending_states (org_grn, stopped_at) VALUES ($1, now())`, h.acme.String())
	status, early := ask(with(link("00000000-0000-0000-0000-000000000000")))
	assert.Equal(t, "email.sending_stopped", early["reason"], "%d %v", status, early)
	execSQL(t, h.p, `DELETE FROM email_sending_states`)

	space.left = 1
	status, got := ask(with(link(page)))
	assert.Equal(t, http.StatusConflict, status, "no storage for it: %v", got)
	space.left = 1 << 30

	status, sent := ask(with(link(page), link(file["id"].(string))))
	require.Equal(t, http.StatusCreated, status, sent)
	listed, _ := sent["attachments"].([]any)
	require.Len(t, listed, 2, sent)
	assert.Equal(t, "Plan.md", listed[0].(map[string]any)["name"])
	assert.Equal(t, "numbers.csv", listed[1].(map[string]any)["name"])

	// A page changed or thrown away later changes nothing of what waits.
	h.write(page, "changed since")
	one := privateSends + "/" + sent["id"].(string)
	download := func(who, number string) (int, http.Header, string) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, h.server.URL+one+"/attachments/"+number, nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+h.tokens[who])
		res, err := h.server.Client().Do(req)
		require.NoError(t, err)
		defer func() { _ = res.Body.Close() }()
		data, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		return res.StatusCode, res.Header, string(data)
	}
	status, header, data := download("ada", "0")
	require.Equal(t, http.StatusOK, status, data)
	assert.Contains(t, data, "as it was")
	assert.Equal(t, "application/octet-stream", header.Get("Content-Type"))
	assert.Contains(t, header.Get("Content-Disposition"), "attachment")
	assert.Equal(t, "nosniff", header.Get("X-Content-Type-Options"))
	status, _, data = download("bob", "0")
	assert.Equal(t, http.StatusNotFound, status, data)
	status, _, data = download("ada", "2")
	assert.Equal(t, http.StatusNotFound, status, data)

	outbox.Fail = agentemail.ErrUnclear
	status, _, got = h.do("ada", http.MethodPost, one+"/answer", map[string]any{"answer": "send", "revision": 1})
	require.Equal(t, http.StatusOK, status, got)
	outbox.Fail = nil
	status, _, again := h.do("ada", http.MethodPost, one+"/answer", map[string]any{"answer": "send_again", "revision": 1})
	require.Equal(t, http.StatusOK, status, again)
	require.Equal(t, "sent", again["state"])
	require.Len(t, again["attachments"], 2)
	require.Len(t, outbox.Sent(), 2)
	for _, handed := range outbox.Sent() {
		require.Len(t, handed.Mail.Attachments, 2)
		assert.Contains(t, string(handed.Mail.Attachments[0].Content), "as it was")
		assert.Equal(t, "1,2,3\n", string(handed.Mail.Attachments[1].Content))
	}

	// The content is sealed in the store, and stays while either send does.
	listedPieces := func() int {
		var n int
		for object, err := range files.List(t.Context()) {
			require.NoError(t, err)
			data, err := files.Get(t.Context(), object.Name)
			require.NoError(t, err)
			assert.NotContains(t, string(data), "1,2,3")
			n++
		}
		return n
	}
	due := func() int {
		return countRows(t, h.p, `SELECT count(*) FROM email_object_deletions WHERE object LIKE 'email-send/%' AND due_from <= now()`)
	}
	assert.NotZero(t, listedPieces())
	execSQL(t, h.p, `DELETE FROM email_sends WHERE id = $1`, sent["id"])
	assert.Zero(t, due(), "the other send names the same content")
	execSQL(t, h.p, `DELETE FROM email_sends WHERE id = $1`, again["id"])
	assert.Equal(t, 2, due())
}
