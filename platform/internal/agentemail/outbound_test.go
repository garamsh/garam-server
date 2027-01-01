package agentemail_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam/lib/grn"
)

type fakeSends struct {
	agentemail.Sends
	state    agentemail.SendState
	made     bool
	making   agentemail.Making
	settled  []agentemail.SendState
	advanced int
	filesErr error
}

func (f *fakeSends) Files(context.Context, grn.GRN, uuid.UUID) ([]agentemail.OutFile, error) {
	return nil, f.filesErr
}

func (f *fakeSends) Ask(ctx context.Context, _, _ grn.GRN, m agentemail.Making) (agentemail.Send, bool, error) {
	f.making = m
	return agentemail.Send{Key: uuid.New(), State: f.state, From: "support@acme.example"}, f.made, nil
}

func (f *fakeSends) Settle(ctx context.Context, _ grn.GRN, _ uuid.UUID, state agentemail.SendState, _ string) error {
	f.settled = append(f.settled, state)
	return ctx.Err()
}

type fakeOutbox struct {
	err   error
	calls int
}

func (f *fakeOutbox) Send(ctx context.Context, _ agentemail.FromRow, _ agentemail.Outgoing) (string, error) {
	f.calls++
	return "service", errors.Join(ctx.Err(), f.err)
}

func outbound(sends *fakeSends, outbox *fakeOutbox) *agentemail.Outbound {
	return &agentemail.Outbound{Sends: sends, Outbox: outbox, Logger: slog.New(slog.DiscardHandler)}
}

func toKim() agentemail.Making {
	return agentemail.Making{Asked: agentemail.Asked{To: []string{"kim@x.test"}}}
}

func TestOutbound_RecordsHowAHandingOverEnded(t *testing.T) {
	for want, err := range map[agentemail.SendState]error{
		agentemail.SendSent:    nil,
		agentemail.SendUnclear: agentemail.ErrUnclear,
		agentemail.SendFailed:  errors.New("refused"),
	} {
		sends, outbox := &fakeSends{state: agentemail.SendSending, made: true}, &fakeOutbox{err: err}
		// The request being gone stops neither.
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		got, askErr := outbound(sends, outbox).Ask(ctx, grn.GRN{}, grn.GRN{}, toKim())
		require.NoError(t, askErr)
		assert.Equal(t, want, got.State)
		assert.Equal(t, []agentemail.SendState{want}, sends.settled)
		assert.True(t, sends.making.Automatic, "no person began it")
	}
}

func TestOutbound_HandsOverOnlyANewSendThatGoes(t *testing.T) {
	for _, sends := range []*fakeSends{
		{state: agentemail.SendWaiting, made: true},
		{state: agentemail.SendDelayed, made: true},
		{state: agentemail.SendSending, made: false},
	} {
		outbox := &fakeOutbox{}
		_, err := outbound(sends, outbox).Ask(t.Context(), grn.GRN{}, grn.GRN{}, toKim())
		require.NoError(t, err)
		assert.Zero(t, outbox.calls, sends.state)
		assert.Empty(t, sends.settled)
	}
}

func TestOutbound_RefusesWhatNoSendCanBe(t *testing.T) {
	var eleven []string
	for i := range 11 {
		eleven = append(eleven, fmt.Sprintf("a%d@x.test", i))
	}
	for name, to := range map[string][]string{
		"to nobody":     nil,
		"a name beside": {"Kim <kim@x.test>"},
		"two in one":    {"kim@x.test, lee@x.test"},
		"a line break":  {"kim@x.test\r\nBcc: lee@x.test"},
		"too many":      eleven,
	} {
		sends := &fakeSends{state: agentemail.SendSending, made: true}
		_, err := outbound(sends, &fakeOutbox{}).Ask(t.Context(), grn.GRN{}, grn.GRN{},
			agentemail.Making{Asked: agentemail.Asked{To: to}})
		assert.Error(t, err, name)
		assert.Empty(t, sends.making.Asked.To, name)
	}
}

func (f *fakeSends) Due(context.Context) ([]agentemail.DueSend, error) {
	return []agentemail.DueSend{{ID: uuid.New()}, {ID: uuid.New()}, {ID: uuid.New()}}, nil
}

// Advance fails the first, lets the second go and leaves the third.
func (f *fakeSends) Advance(context.Context, agentemail.DueSend) (agentemail.Send, bool, error) {
	f.advanced++
	if f.advanced == 1 {
		return agentemail.Send{}, false, errors.New("first")
	}
	return agentemail.Send{Key: uuid.New(), State: agentemail.SendSending}, f.advanced == 2, nil
}

func TestOutbound_SweepHandsOverWhatGoesAndOneFailureKeepsNoOtherWaiting(t *testing.T) {
	sends, outbox := &fakeSends{}, &fakeOutbox{}
	// One pass runs before a canceled context is seen.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	outbound(sends, outbox).Sweep(ctx, time.Hour, func(error) {})
	assert.Equal(t, 3, sends.advanced)
	assert.Equal(t, 1, outbox.calls)
	assert.Equal(t, []agentemail.SendState{agentemail.SendSent}, sends.settled)
}

// An email never goes without what it was asked to go with.
func TestOutboundHandOver_SendsNothingWhereTheCopiesCannotBeRead(t *testing.T) {
	sends, outbox := &fakeSends{filesErr: errors.New("the store is away")}, &fakeOutbox{}
	got, err := outbound(sends, outbox).HandOver(context.Background(), grn.GRN{},
		agentemail.Send{Files: []agentemail.SendFile{{Name: "a"}}})
	require.NoError(t, err)
	assert.Equal(t, agentemail.SendFailed, got.State)
	assert.Zero(t, outbox.calls)
}
