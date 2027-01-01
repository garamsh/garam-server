package agentemail_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam/lib/errorx"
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
	due      []agentemail.DueSend
	permits  []agentemail.Permit
}

func (f *fakeSends) Admit(context.Context, grn.GRN, grn.GRN, agentemail.Asked) error { return nil }

func (f *fakeSends) Division(context.Context, grn.GRN) (string, error) { return "division", nil }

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
	sent  agentemail.Outgoing
}

func (f *fakeOutbox) Send(ctx context.Context, _ agentemail.FromRow, m agentemail.Outgoing) (string, error) {
	f.calls++
	f.sent = m
	return "service", errors.Join(ctx.Err(), f.err)
}

func outbound(sends *fakeSends, outbox *fakeOutbox) *agentemail.Outbound {
	return &agentemail.Outbound{
		Sends: sends, Outbox: outbox, Logger: slog.New(slog.DiscardHandler),
		May: func(context.Context, grn.GRN, grn.GRN) error { return nil },
	}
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

func TestOutbound_SendsNothingThatThePolicyWasNotAskedAbout(t *testing.T) {
	refused := errorx.New(errorx.KindPermissionDenied, "no")
	for name, may := range map[string]func(context.Context, grn.GRN, grn.GRN) error{
		"nobody to ask": nil,
		"refused":       func(context.Context, grn.GRN, grn.GRN) error { return refused },
	} {
		sends, outbox := &fakeSends{state: agentemail.SendSending, made: true}, &fakeOutbox{}
		out := outbound(sends, outbox)
		out.May = may
		_, err := out.Ask(t.Context(), grn.GRN{}, grn.GRN{}, toKim())
		assert.Error(t, err, name)
		assert.Empty(t, sends.making.Asked.To, name)
		for _, kind := range []agentemail.PressKind{agentemail.PressSend, agentemail.PressSendAgain} {
			_, err = out.Press(t.Context(), grn.GRN{}, grn.GRN{}, agentemail.Press{Kind: kind})
			assert.Error(t, err, name)
		}
		assert.Zero(t, outbox.calls, name)
	}
}

func TestOutbound_SweepAsksThePolicyOfWhatWasDelayed(t *testing.T) {
	for want, said := range map[agentemail.Permit]error{
		agentemail.PermitAllowed: nil,
		agentemail.PermitRefused: errorx.New(errorx.KindPermissionDenied, "no"),
		agentemail.PermitUnasked: errorx.New(errorx.KindUnavailable, "away"),
	} {
		sends := &fakeSends{due: []agentemail.DueSend{{ID: uuid.New(), Delayed: true}}}
		out := outbound(sends, &fakeOutbox{})
		out.May = func(context.Context, grn.GRN, grn.GRN) error { return said }
		// A pass reports only while the sweep goes on.
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		var failed []error
		out.Sweep(ctx, time.Hour, func(err error) { failed = append(failed, err) })
		assert.Equal(t, []agentemail.Permit{want}, sends.permits)
		assert.Equal(t, want == agentemail.PermitUnasked, len(failed) > 0)
	}
}

func TestOutbound_RefusesWhatNoSendCanBe(t *testing.T) {
	var eleven []string
	for i := range 11 {
		eleven = append(eleven, fmt.Sprintf("a%d@x.test", i))
	}
	for name, to := range map[string][]string{
		"to nobody":          nil,
		"a name beside":      {"Kim <kim@x.test>"},
		"two in one":         {"kim@x.test, lee@x.test"},
		"a line break":       {"kim@x.test\r\nBcc: lee@x.test"},
		"too many":           eleven,
		"an address literal": {"kim@[192.0.2.1]"},
		"a bare IP":          {"kim@192.0.2.1"},
		"a hidden character": {"kim\u200b@x.test"},
		"a long address":     {strings.Repeat("a", 320) + "@x.test"},
	} {
		sends := &fakeSends{state: agentemail.SendSending, made: true}
		_, err := outbound(sends, &fakeOutbox{}).Ask(t.Context(), grn.GRN{}, grn.GRN{},
			agentemail.Making{Asked: agentemail.Asked{To: to}})
		assert.Error(t, err, name)
		assert.Empty(t, sends.making.Asked.To, name)
	}
}

func TestOutbound_BoundsWhatASendSays(t *testing.T) {
	for name, asked := range map[string]agentemail.Asked{
		"a long subject":        {Subject: strings.Repeat("가", agentemail.MaxSubjectRunes+1)},
		"a long text":           {Text: strings.Repeat("a", agentemail.MaxTextBytes+1)},
		"too many files":        {Attachments: make([]string, agentemail.MaxAttachments+1)},
		"a subject's direction": {Subject: "invoice \u202efdp.exe"},
		"a subject's line":      {Subject: "a\r\nBcc: x"},
		"a text's direction":    {Text: "\u2066pay\u2069"},
		"a text's control":      {Text: "a\x00b"},
	} {
		asked.To = []string{"kim@x.test"}
		sends := &fakeSends{state: agentemail.SendSending, made: true}
		_, err := outbound(sends, &fakeOutbox{}).Ask(t.Context(), grn.GRN{}, grn.GRN{}, agentemail.Making{Asked: asked})
		assert.Error(t, err, name)
		assert.Empty(t, sends.making.Asked.To, name)
		// Refused before anything attached to it is read.
		assert.Error(t, outbound(sends, &fakeOutbox{}).Admit(t.Context(), grn.GRN{}, grn.GRN{}, asked), name)
	}
	sends := &fakeSends{state: agentemail.SendWaiting, made: true}
	_, err := outbound(sends, &fakeOutbox{}).Ask(t.Context(), grn.GRN{}, grn.GRN{}, agentemail.Making{Asked: agentemail.Asked{
		To: []string{"kim@x.test"}, Subject: strings.Repeat("가", agentemail.MaxSubjectRunes), Text: "a\r\n\tb",
	}})
	assert.NoError(t, err)
}

func TestOutbound_HandsOverUnderTheOrganizationsDivision(t *testing.T) {
	outbox := &fakeOutbox{}
	_, err := outbound(&fakeSends{state: agentemail.SendSending, made: true}, outbox).
		Ask(t.Context(), grn.GRN{}, grn.GRN{}, toKim())
	require.NoError(t, err)
	assert.Equal(t, "division", outbox.sent.Division)
}

func TestNormal_NamesADomainInASCII(t *testing.T) {
	assert.Equal(t, "kim@xn--80ak6aa92e.test", agentemail.Normal(" Kim@аррӏе.test "))
}

func (f *fakeSends) Due(context.Context) ([]agentemail.DueSend, error) {
	if f.due != nil {
		return f.due, nil
	}
	return []agentemail.DueSend{{ID: uuid.New()}, {ID: uuid.New()}, {ID: uuid.New()}}, nil
}

// Advance fails the first, lets the second go and leaves the third.
func (f *fakeSends) Advance(_ context.Context, one agentemail.DueSend) (agentemail.Send, bool, error) {
	if f.due != nil {
		f.permits = append(f.permits, one.Permit)
		return agentemail.Send{}, false, nil
	}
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
