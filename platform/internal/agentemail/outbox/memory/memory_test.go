package memory_test

import (
	"strings"
	"testing"

	"github.com/garamsh/garam-server/platform/internal/agentemail/outbox/memory"
	"github.com/garamsh/garam-server/platform/internal/agentemail/outbox/outboxtest"
)

func TestOutbox_KeepsTheContract(t *testing.T) {
	outboxtest.Run(t, func(*testing.T) outboxtest.Harness {
		o := memory.New()
		return outboxtest.Harness{Outbox: o, Got: func() []outboxtest.Received {
			var out []outboxtest.Received
			for _, s := range o.Sent() {
				r := outboxtest.Received{From: s.From.Address, To: s.Mail.To, Subject: s.Mail.Subject,
					Text: strings.ReplaceAll(s.Mail.Text, "\r\n", "\n"), Attachments: map[string]string{}}
				for _, a := range s.Mail.Attachments {
					r.Attachments[a.Name] = string(a.Content)
				}
				out = append(out, r)
			}
			return out
		}}
	})
}
