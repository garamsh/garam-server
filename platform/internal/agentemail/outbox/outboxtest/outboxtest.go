// Package outboxtest holds every Outbox to one contract.
package outboxtest

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
)

// Received is what the service behind an Outbox got.
type Received struct {
	From, Subject, Text string
	To                  []string
	Attachments         map[string]string
}

// Harness is one Outbox and what its service got.
type Harness struct {
	Outbox agentemail.Outbox
	// Got answers the emails the service took, in order.
	Got func() []Received
}

// Run holds the Outbox of each call of fresh to the contract.
func Run(t *testing.T, fresh func(t *testing.T) Harness) {
	from := agentemail.FromRow{Address: "support@acme.example", Name: "지원 - Acme"}
	t.Run("what is handed over is what arrives", func(t *testing.T) {
		h := fresh(t)
		id, err := h.Outbox.Send(context.Background(), from, agentemail.Outgoing{
			ID: uuid.New(), To: []string{"kim@elsewhere.test", "lee@elsewhere.test"}, Subject: "견적 보냅니다",
			Text:        "안녕하세요.\n.\n끝.\n",
			Attachments: []agentemail.OutFile{{Name: "견적.txt", Type: "text/plain", Content: []byte("1,000\n")}},
		})
		require.NoError(t, err)
		assert.NotEmpty(t, id)
		assert.Equal(t, []Received{{
			From: "support@acme.example", To: []string{"kim@elsewhere.test", "lee@elsewhere.test"},
			Subject: "견적 보냅니다", Text: "안녕하세요.\n.\n끝.\n", Attachments: map[string]string{"견적.txt": "1,000\n"},
		}}, h.Got())
	})
	t.Run("a header of the caller's choosing is refused", func(t *testing.T) {
		for name, m := range map[string]agentemail.Outgoing{
			"in an address":  {To: []string{"kim@elsewhere.test\r\nBcc: x@elsewhere.test"}},
			"in a reference": {To: []string{"kim@elsewhere.test"}, InReplyTo: "<a@b>\r\nBcc: x@elsewhere.test"},
		} {
			t.Run(name, func(t *testing.T) {
				h := fresh(t)
				m.ID, m.Subject, m.Text = uuid.New(), "s", "t"
				_, err := h.Outbox.Send(context.Background(), from, m)
				require.Error(t, err)
				assert.NotErrorIs(t, err, agentemail.ErrUnclear)
				assert.Empty(t, h.Got())
			})
		}
	})
}
