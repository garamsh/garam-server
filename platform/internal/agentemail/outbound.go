package agentemail

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// settleWithin is how long recording the end of a handing over may take,
// which goes on where the request that asked for it is gone.
const settleWithin = 10 * time.Second

// Outbound takes what bots ask to send, and hands what goes to the mail
// service.
type Outbound struct {
	Sends  Sends
	Outbox Outbox
	Logger *slog.Logger
	// Standing takes what comes back, and Returned counts it; either may
	// be nil where no events are taken.
	Standing Standing
	// May answers whether the policy lets the bot send: nil, or an error
	// of KindPermissionDenied where it does not. Without it nothing goes.
	May      func(ctx context.Context, org, bot grn.GRN) error
	Returned func(kind ReturnKind, taken bool)
	// Clear deletes from the store what no email holds; it may be nil.
	Clear func(ctx context.Context) error
}

// may asks the policy whether the bot may send.
func (o *Outbound) may(ctx context.Context, org, bot grn.GRN) error {
	if o.May == nil {
		return errorx.New(errorx.KindUnavailable, "email is not sent here")
	}
	return o.May(ctx, org, bot)
}

// Admit refuses, before what is attached is read, a request that Ask
// would refuse for what it says or for where the bot stands.
func (o *Outbound) Admit(ctx context.Context, org, bot grn.GRN, asked Asked) error {
	if err := checkAsked(asked, nil); err != nil {
		return err
	}
	if err := o.may(ctx, org, bot); err != nil {
		return err
	}
	return o.Sends.Admit(ctx, org, bot, asked)
}

// Ask records the send and, where it goes at once, hands it over.
func (o *Outbound) Ask(ctx context.Context, org, bot grn.GRN, m Making) (Send, error) {
	if err := checkAsked(m.Asked, m.Files); err != nil {
		return Send{}, err
	}
	if err := o.may(ctx, org, bot); err != nil {
		return Send{}, err
	}
	m.Automatic = !m.Asking.PersonBegan
	send, created, err := o.Sends.Ask(ctx, org, bot, m)
	if err != nil || !created || send.State != SendSending {
		return send, err
	}
	return o.HandOver(ctx, org, send)
}

// HandOver gives a send that is recorded as sending to the service, once,
// and records how that ended (ADR-0476 decision 15). It goes on where
// ctx is canceled: a handing over that has begun is not left unrecorded.
func (o *Outbound) HandOver(ctx context.Context, org grn.GRN, send Send) (Send, error) {
	ctx = context.WithoutCancel(ctx)
	var files []OutFile
	var err error
	if len(send.Files) > 0 {
		files, err = o.Sends.Files(ctx, org, send.Key)
	}
	var division, serviceID string
	// An email never goes without what it was asked to go with, nor under
	// no organization's name.
	if err == nil {
		division, err = o.Sends.Division(ctx, org)
	}
	if err == nil {
		serviceID, err = o.Outbox.Send(ctx, FromRow{Address: send.From, Name: send.Content.FromName}, Outgoing{
			Attachments: files,
			ID:          send.Key, To: send.Content.To, Subject: send.Content.Subject, Text: send.Content.Text,
			InReplyTo: send.Content.InReplyTo, References: send.Content.References, Automatic: send.Automatic,
			Division: division,
		})
	}
	switch {
	case err == nil:
		send.State = SendSent
	case errors.Is(err, ErrUnclear):
		send.State = SendUnclear
	default:
		send.State = SendFailed
	}
	if err != nil {
		// The error of the service may name an address, which no log holds.
		o.Logger.WarnContext(ctx, "an email was not handed over",
			"send", send.Key, "state", send.State, "kind", errorx.KindOf(err))
	}
	settle, cancel := context.WithTimeout(ctx, settleWithin)
	defer cancel()
	if err := o.Sends.Settle(settle, org, send.Key, send.State, serviceID); err != nil {
		return Send{}, err
	}
	return send, nil
}

// checkAsked refuses what no send can be.
func checkAsked(a Asked, files []OutFile) error {
	subject := strings.TrimSpace(a.Subject)
	if utf8.RuneCountInString(subject) > MaxSubjectRunes || len(a.Text) > MaxTextBytes ||
		len(a.Attachments) > MaxAttachments {
		return ErrTooLarge
	}
	if strings.ContainsFunc(subject, func(r rune) bool { return unicode.IsControl(r) || reorders(r) }) {
		return errorx.New(errorx.KindInvalidArgument, "a subject holds no control or direction character")
	}
	if strings.ContainsFunc(a.Text, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' || reorders(r)
	}) {
		return errorx.New(errorx.KindInvalidArgument, "a text holds no control or direction character")
	}
	var to []string
	for _, written := range a.To {
		one, ok := recipient(written)
		if !ok {
			return errorx.New(errorx.KindInvalidArgument, "not an email address")
		}
		if !slices.Contains(to, one) {
			to = append(to, one)
		}
		if len(to) > MaxRecipients {
			return ErrTooLarge
		}
	}
	if len(to) == 0 {
		return errorx.New(errorx.KindInvalidArgument, "an email is to an address")
	}
	size := len(a.Subject) + len(a.Text)
	for _, f := range files {
		size += len(f.Content)
	}
	if size > MaxSendBytes {
		return ErrTooLarge
	}
	return nil
}

// Get answers one send of a bot. The caller has decided who may read it.
func (o *Outbound) Get(ctx context.Context, org, bot grn.GRN, id uuid.UUID) (Send, error) {
	return o.Sends.Get(ctx, org, bot, id)
}

// List answers a bot's sends. The caller has decided who may read them.
func (o *Outbound) List(ctx context.Context, org, bot grn.GRN, q SendQuery) ([]Send, error) {
	return o.Sends.List(ctx, org, bot, q)
}

// Press answers a send as its responsible person did, and hands over what
// then goes.
func (o *Outbound) Press(ctx context.Context, org, bot grn.GRN, p Press) (Send, error) {
	// What a press lets go is asked of the policy again: a rule may have
	// been written since the send was asked.
	if p.Kind == PressSend || p.Kind == PressSendAgain {
		if err := o.may(ctx, org, bot); err != nil && !errors.Is(err, ErrBotOff) {
			return Send{}, err
		}
	}
	send, err := o.Sends.Press(ctx, org, bot, p)
	if err != nil || send.State != SendSending {
		return send, err
	}
	return o.HandOver(ctx, org, send)
}

// Sweep does what is due of sends every so often until ctx ends.
func (o *Outbound) Sweep(ctx context.Context, every time.Duration, warn func(error)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := o.sweep(ctx); err != nil && ctx.Err() == nil {
			warn(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// sweep does what is due now. One send's failure keeps no other waiting.
func (o *Outbound) sweep(ctx context.Context) error {
	due, err := o.Sends.Due(ctx)
	if err != nil {
		return err
	}
	var failed error
	for _, one := range due {
		if one.Delayed {
			switch err := o.may(ctx, one.Org, one.Bot); {
			case err == nil:
				one.Permit = PermitAllowed
			case errors.Is(err, ErrBotOff):
				one.Permit = PermitOff
			case errorx.IsKind(err, errorx.KindPermissionDenied):
				one.Permit = PermitRefused
			default:
				// It stays delayed until the policy answers.
				failed = errors.Join(failed, err)
			}
		}
		send, handOver, err := o.Sends.Advance(ctx, one)
		if err == nil && handOver {
			_, err = o.HandOver(ctx, one.Org, send)
		}
		failed = errors.Join(failed, err)
	}
	if o.Clear != nil {
		failed = errors.Join(failed, o.Clear(ctx))
	}
	return failed
}
