package agentemail_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/source"
	sourcememory "github.com/garamsh/garam-server/platform/internal/agentemail/source/memory"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// oneKeyAway answers for two recipients, and cannot read for the first.
type oneKeyAway struct {
	agentemail.Inbound
	away grn.GRN
	kept []string
}

func (o *oneKeyAway) Recipient(_ context.Context, address string, _ time.Time) (agentemail.Recipient, bool, error) {
	to := agentemail.Recipient{Address: address}
	if address == "a@acme.example" {
		to.Org = o.away
	}
	return to, true, nil
}

func (o *oneKeyAway) Taken(_ context.Context, _ string, to agentemail.Recipient) (bool, bool, error) {
	if to.Org == o.away {
		return false, false, errorx.New(errorx.KindUnavailable, "the key is away")
	}
	return false, false, nil
}

func (o *oneKeyAway) Since(context.Context, agentemail.Recipient, time.Time) (int, int, error) {
	return 0, 0, nil
}

func (o *oneKeyAway) Keep(_ context.Context, to agentemail.Recipient, _ agentemail.Arrival) error {
	o.kept = append(o.kept, to.Address)
	return nil
}

func TestTakeOne_OneRecipientsMissingKeyHoldsUpNoOthers(t *testing.T) {
	now := time.Now()
	src := sourcememory.New(func() time.Time { return now })
	src.Deliver(source.Taken{ID: "one", To: []string{"a@acme.example", "b@globex.example"}, ReceivedAt: now},
		[]byte("From: kim@elsewhere.test\r\nMessage-ID: <one@elsewhere.test>\r\n\r\nt\r\n"))
	inbox := &oneKeyAway{away: grn.New(grn.RootOwner, "org", "acme")}
	taker := &agentemail.Taker{
		Source: src, Inbox: inbox, Lookup: func(string) ([]string, error) { return nil, nil },
		Limits: agentemail.Limits{PerAddress: 1, PerOrg: 1}, Now: func() time.Time { return now },
		Logger: slog.New(slog.DiscardHandler),
	}

	require.Error(t, taker.TakeOne(t.Context()))
	assert.Equal(t, []string{"b@globex.example"}, inbox.kept)

	now = now.Add(sourcememory.Hidden)
	_, err := src.Take(t.Context())
	assert.NoError(t, err, "what one could not take stays at the source")
}
