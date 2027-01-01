package agentemail_test

import (
	"context"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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

func (o *oneKeyAway) Since(context.Context, string, agentemail.Recipient, time.Time) (int, int, error) {
	return 0, 0, nil
}

func (o *oneKeyAway) Tried(context.Context, string, agentemail.Recipient, time.Time) error {
	return nil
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

	now = now.Add(5 * time.Minute)
	_, err := src.Take(t.Context())
	assert.NoError(t, err, "what one could not take stays at the source")
}

// byOrg answers a recipient of the organization an address is on, and
// says what was kept.
type byOrg struct {
	agentemail.Inbound
	mu    sync.Mutex
	kept  []string
	tried int
	had   int
}

func (b *byOrg) Recipient(_ context.Context, address string, _ time.Time) (agentemail.Recipient, bool, error) {
	_, domain, _ := strings.Cut(address, "@")
	return agentemail.Recipient{Org: grn.New(grn.RootOwner, "org", domain), Address: address}, true, nil
}

func (b *byOrg) Taken(context.Context, string, agentemail.Recipient) (bool, bool, error) {
	return false, false, nil
}

func (b *byOrg) Since(context.Context, string, agentemail.Recipient, time.Time) (int, int, error) {
	return b.had, b.had, nil
}

func (b *byOrg) Tried(context.Context, string, agentemail.Recipient, time.Time) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.tried++
	return nil
}

func (b *byOrg) Keep(_ context.Context, to agentemail.Recipient, _ agentemail.Arrival) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.kept = append(b.kept, to.Address)
	return nil
}

func (b *byOrg) has(address string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Contains(b.kept, address)
}

// signedBy is an email that says a domain signed it, so that reading it
// asks for the domain's key.
func signedBy(domain string) []byte {
	return []byte("DKIM-Signature: v=1; a=rsa-sha256; d=" + domain + "; s=s; h=From; bh=aaaa; b=aaaa\r\n" +
		"From: a@" + domain + "\r\n\r\nt\r\n")
}

func TestTakerRun_OneOrganizationsFloodHoldsUpNoOthers(t *testing.T) {
	src := sourcememory.New(time.Now)
	for i := range 20 {
		src.Deliver(source.Taken{ID: "flood" + strconv.Itoa(i), To: []string{"a@acme.example"}, ReceivedAt: time.Now()},
			signedBy("slow.test"))
	}
	src.Deliver(source.Taken{ID: "one", To: []string{"b@globex.example"}, ReceivedAt: time.Now()}, signedBy("quick.test"))
	inbox := &byOrg{}
	slow := make(chan struct{})
	var held atomic.Int32
	taker := &agentemail.Taker{
		Source: src, Inbox: inbox, Takers: 4, Limits: agentemail.Limits{PerAddress: 100, PerOrg: 100}, Now: time.Now,
		Logger: slog.New(slog.DiscardHandler),
		Lookup: func(name string) ([]string, error) {
			if strings.HasSuffix(name, "slow.test") {
				held.Add(1)
				<-slow
			}
			return nil, nil
		},
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		taker.Run(ctx, time.Millisecond, func(error) {})
	}()

	assert.Eventually(t, func() bool { return inbox.has("b@globex.example") }, 5*time.Second, time.Millisecond)
	assert.LessOrEqual(t, held.Load(), int32(2), "one organization has half of the takers at the most")
	cancel()
	close(slow)
	<-done
}

func TestTakeOne_HidesAnUnfinishedEmailLongerEachTime(t *testing.T) {
	now := time.Now()
	src := sourcememory.New(func() time.Time { return now })
	src.Deliver(source.Taken{ID: "one", To: []string{"a@acme.example"}, ReceivedAt: now}, signedBy("slow.test"))
	inbox := &byOrg{}
	taker := &agentemail.Taker{
		Source: src, Inbox: inbox, Limits: agentemail.Limits{PerAddress: 1, PerOrg: 1},
		Now: func() time.Time { return now }, Logger: slog.New(slog.DiscardHandler),
		Lookup: func(string) ([]string, error) { return nil, &net.DNSError{IsTimeout: true, IsTemporary: true} },
	}
	// The key is waited for an hour from the receipt.
	for _, wait := range []time.Duration{5 * time.Minute, 10 * time.Minute, 20 * time.Minute, 40 * time.Minute} {
		require.NoError(t, taker.TakeOne(t.Context()))
		now = now.Add(wait - time.Second)
		require.ErrorIs(t, taker.TakeOne(t.Context()), source.ErrNone, wait)
		now = now.Add(time.Second)
	}
	require.NoError(t, taker.TakeOne(t.Context()))
	assert.True(t, inbox.has("a@acme.example"))
	assert.Equal(t, 5, inbox.tried, "each try is noted")
}

func TestTakeOne_LeavesOnePastABoundForAnHourAndWorksOnNothingOfIt(t *testing.T) {
	now := time.Now()
	src := sourcememory.New(func() time.Time { return now })
	src.Deliver(source.Taken{ID: "one", To: []string{"a@acme.example"}, ReceivedAt: now}, signedBy("quick.test"))
	inbox := &byOrg{had: 1}
	taker := &agentemail.Taker{
		Source: src, Inbox: inbox, Limits: agentemail.Limits{PerAddress: 1, PerOrg: 1},
		Now: func() time.Time { return now }, Logger: slog.New(slog.DiscardHandler),
		Lookup: func(string) ([]string, error) {
			t.Error("a key was asked for")
			return nil, nil
		},
	}

	require.NoError(t, taker.TakeOne(t.Context()))

	assert.Zero(t, inbox.tried)
	now = now.Add(time.Hour - time.Second)
	assert.ErrorIs(t, taker.TakeOne(t.Context()), source.ErrNone)
}

// refusing fails to keep, as a store that has a fault does.
type refusing struct{ byOrg }

func (*refusing) Keep(context.Context, agentemail.Recipient, agentemail.Arrival) error {
	return errorx.New(errorx.KindInvalidArgument, "a row is refused")
}

// The email is counted against itself only where reading it fails. The
// fake has no Failed, so a count of the failed keep would panic.
func TestTakeOne_ARefusedWriteIsNotTheEmailsFailure(t *testing.T) {
	now := time.Now()
	src := sourcememory.New(func() time.Time { return now })
	src.Deliver(source.Taken{ID: "one", To: []string{"a@acme.example"}, ReceivedAt: now}, signedBy("quick.test"))
	taker := &agentemail.Taker{
		Source: src, Inbox: &refusing{}, Limits: agentemail.Limits{PerAddress: 1, PerOrg: 1},
		Now: func() time.Time { return now }, Logger: slog.New(slog.DiscardHandler),
		Lookup: func(string) ([]string, error) { return nil, nil },
	}

	assert.ErrorContains(t, taker.TakeOne(t.Context()), "a row is refused")
}

// counted says how often an email was counted as not read.
type counted struct {
	byOrg
	failed int
}

func (c *counted) Failed(context.Context, string, agentemail.Recipient, int) (bool, error) {
	c.failed++
	return false, nil
}

func TestTakeOne_AnEmailThatBreaksTheReaderIsCountedAndStopsNothing(t *testing.T) {
	now := time.Now()
	src := sourcememory.New(func() time.Time { return now })
	src.Deliver(source.Taken{ID: "one", To: []string{"a@acme.example"}, ReceivedAt: now}, signedBy("broken.test"))
	inbox := &counted{}
	taker := &agentemail.Taker{
		Source: src, Inbox: inbox, Limits: agentemail.Limits{PerAddress: 1, PerOrg: 1},
		Now: func() time.Time { return now }, Logger: slog.New(slog.DiscardHandler),
		Lookup: func(string) ([]string, error) { panic("broken") },
	}

	require.NoError(t, taker.TakeOne(t.Context()))

	assert.Equal(t, 1, inbox.failed)
}

// Each recipient judging for itself would ask for the keys again, and the
// email could be shown to another replica meanwhile.
func TestTakeOne_ChecksTheSignaturesOnceForAllWhoItCameTo(t *testing.T) {
	now := time.Now()
	src := sourcememory.New(func() time.Time { return now })
	src.Deliver(source.Taken{ID: "one", To: []string{"a@acme.example", "b@globex.example"}, ReceivedAt: now},
		signedBy("quick.test"))
	var asked int
	inbox := &byOrg{}
	taker := &agentemail.Taker{
		Source: src, Inbox: inbox, Limits: agentemail.Limits{PerAddress: 1, PerOrg: 1},
		Now: func() time.Time { return now }, Logger: slog.New(slog.DiscardHandler),
		Lookup: func(string) ([]string, error) {
			asked++
			return nil, nil
		},
	}

	require.NoError(t, taker.TakeOne(t.Context()))

	assert.Len(t, inbox.kept, 2)
	assert.Equal(t, 1, asked)
}
