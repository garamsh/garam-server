package integration_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// inserted inserts a row no route of this test writes and answers its ID.
func (h *coworkHTTP) inserted(q string, args ...any) string {
	h.t.Helper()
	var id string
	require.NoError(h.t, h.db.QueryRow(context.Background(), q+` RETURNING id::text`, args...).Scan(&id), q)
	return id
}

// A task is made from a message or a mail of its maker's own, and from a
// page or a part of one they may read, named and never quoted.
func TestTaskOrigin_OnlyWhatTheMakerMayRead(t *testing.T) {
	h, open, kept := newReferenceHTTP(t)
	ada, bob := h.user("ada"), h.user("bob")
	org := h.acme.String()

	chat := h.inserted(`INSERT INTO org_messages (org_grn, sender_grn, recipient_grn, body)
		VALUES ($1, $2, $3, 'between them')`, org, ada, bob)
	own := h.inserted(`INSERT INTO org_messages (org_grn, sender_grn, recipient_grn, body)
		VALUES ($1, $2, $2, 'to myself')`, org, ada)
	sent := h.inserted(`INSERT INTO org_mail (org_grn, sender_grn, subject, body) VALUES ($1, $2, 'S', 'B')`, org, ada)
	execSQL(t, h.db, `INSERT INTO org_mail_recipients (mail_id, user_grn, sent_at) VALUES ($1, $2, now())`, sent, bob)
	unsent := h.inserted(`INSERT INTO org_mail (org_grn, sender_grn, subject, body) VALUES ($1, $2, 'S', 'B')`, org, ada)
	mail := h.inserted(`INSERT INTO registered_bot_mail (bot_grn, person_grn, direction, body)
		VALUES ($1, $2, 'in', 'to the bot')`, h.serviceBot().String(), ada)
	h.write(open, "Soup\n")
	blocks, err := h.store.Blocks(context.Background(), h.acme, open, "")
	require.NoError(t, err)
	require.NotEmpty(t, blocks.Blocks)
	block := blocks.Blocks[0].ID
	commented := func(page string) string {
		status, _, c := h.do("ada", http.MethodPost, "/v1/orgs/acme/cowork/nodes/"+page+"/comments", map[string]any{"body": "noted"})
		require.Equal(t, http.StatusCreated, status, c)
		return "comment/" + page + "/" + c["id"].(string)
	}
	said, hidden := commented(open), commented(kept)

	made := func(who, origin string) (int, map[string]any) {
		status, _, body := h.do(who, http.MethodPost, orgTasks, draftOf(map[string]any{"origin": origin}))
		return status, body
	}
	for who, origins := range map[string][]string{
		"ada": {"mail/" + mail, "chat/" + chat, "chat/" + own, "org-mail/" + unsent, "page/" + kept},
		"bob": {"chat/" + chat, "org-mail/" + sent, "page/" + open, "page/" + open + "/" + block, said},
	} {
		for _, origin := range origins {
			status, body := made(who, origin)
			require.Equal(t, http.StatusCreated, status, "%s %s: %v", who, origin, body)
			assert.Equal(t, origin, body["origin"], "%s %s", who, origin)
		}
	}
	for _, origin := range []string{
		"mail/" + mail, "chat/" + own, "org-mail/" + unsent, "page/" + kept, "page/" + kept + "/" + block,
		"page/" + open + "/" + uuid.NewString(), "page/" + uuid.NewString(), "chat/" + uuid.NewString(),
		"mail/" + uuid.NewString(), "chat/x", "comment/" + open + "/" + uuid.NewString(),
		"room/" + open + "/" + uuid.NewString(), "comment/menu/x", hidden,
	} {
		status, body := made("bob", origin)
		assert.Equal(t, http.StatusNotFound, status, "%s: %v", origin, body)
	}
	status, body := made("bob", "web/x")
	assert.Equal(t, http.StatusBadRequest, status, body)
	assert.Equal(t, "task.origin", body["reason"], body)
}
