package agentemail

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/garamsh/garam-server/platform/internal/agentemail/letter"
	"github.com/garamsh/garam-server/platform/internal/agentemail/source"
	"github.com/garamsh/garam/lib/errorx"
)

const (
	// takeFailures is how often an email is tried before it is set aside.
	takeFailures = 5
	// keyWait is how long after receipt a key that cannot be read is
	// tried again before the sender is not known.
	keyWait = time.Hour
)

// Limits bound what comes in an hour.
type Limits struct{ PerAddress, PerOrg int }

// Taker takes email from the source.
type Taker struct {
	Source source.Source
	Inbox  Inbound
	Lookup func(string) ([]string, error)
	Limits Limits
	Now    func() time.Time
	// Unaddressed counts an email to an address nobody had.
	Unaddressed func()
	// SetAside counts an email that is tried no more.
	SetAside func()
	Logger   *slog.Logger
}

// Run takes email until ctx ends, and waits idle where none waits or a
// take failed.
func (t *Taker) Run(ctx context.Context, idle time.Duration, report func(error)) {
	for ctx.Err() == nil {
		err := t.TakeOne(ctx)
		if err == nil {
			continue
		}
		if !errors.Is(err, source.ErrNone) && ctx.Err() == nil {
			report(err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(idle):
		}
	}
}

// TakeOne takes one email, or answers source.ErrNone. Where an error is
// answered, or a recipient has to wait, the email stays at the source and
// comes again. Nothing it logs names an address or a word of the email.
func (t *Taker) TakeOne(ctx context.Context) error {
	taken, err := t.Source.Take(ctx)
	if err != nil {
		return err
	}
	// An address that cannot be looked up holds up no other's.
	recipients, failed := t.recipients(ctx, taken)
	if len(recipients) == 0 && len(failed) == 0 {
		t.Unaddressed()
		return t.Source.Done(ctx, taken)
	}
	var raw []byte
	var read bool
	var readErr error
	done := len(failed) == 0
	// One recipient's failure holds up no other's: the key of one
	// organization may be out of reach.
	for _, to := range recipients {
		kept, setAside, err := t.Inbox.Taken(ctx, taken.ID, to)
		if err != nil {
			done, failed = false, append(failed, err)
			continue
		}
		if kept {
			continue
		}
		if setAside {
			done = false
			continue
		}
		address, org, err := t.Inbox.Since(ctx, to, t.Now().Add(-time.Hour))
		if err != nil {
			done, failed = false, append(failed, err)
			continue
		}
		if address >= t.Limits.PerAddress || org >= t.Limits.PerOrg {
			done = false
			continue
		}
		if !read {
			raw, readErr = t.read(ctx, taken)
			read = true
		}
		later, err := t.keep(ctx, taken, to, raw, readErr)
		if later || err != nil {
			done = false
		}
		if err != nil {
			failed = append(failed, err)
		}
	}
	if done {
		return t.Source.Done(ctx, taken)
	}
	return errors.Join(failed...)
}

func (t *Taker) recipients(ctx context.Context, taken source.Taken) ([]Recipient, []error) {
	var out []Recipient
	var failed []error
	seen := map[string]bool{}
	for _, address := range taken.To {
		address = strings.ToLower(address)
		if seen[address] {
			continue
		}
		seen[address] = true
		to, found, err := t.Inbox.Recipient(ctx, address, taken.ReceivedAt)
		if err != nil {
			failed = append(failed, err)
			continue
		}
		if found {
			out = append(out, to)
		}
	}
	return out, failed
}

func (t *Taker) read(ctx context.Context, taken source.Taken) ([]byte, error) {
	body, err := t.Source.Open(ctx, taken)
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	raw, err := io.ReadAll(body)
	if err != nil {
		return nil, errorx.Wrap(err, "read the raw email", errorx.KindUnavailable)
	}
	return raw, nil
}

// keep judges one email for one recipient and keeps it, or answers that it
// is to be tried later.
func (t *Taker) keep(ctx context.Context, taken source.Taken, to Recipient, raw []byte, readErr error) (later bool, err error) {
	var read letter.Letter
	if err = readErr; err == nil {
		read, err = letter.Read(raw)
	}
	// An email that cannot be read is counted; a source or a store that
	// is away is not the email's failure.
	if errorx.IsKind(err, errorx.KindUnavailable) {
		return true, err
	}
	if err != nil {
		return t.failed(ctx, taken, to, err)
	}
	judged := Judgement{
		Spam: taken.Spam == source.Failed || (taken.DMARC == source.Failed &&
			(taken.Asks == source.AsksQuarantine || taken.Asks == source.AsksReject)),
		Virus: taken.Virus == source.Failed,
	}
	signed := letter.Sender(raw, read, []string{to.Address}, t.Lookup)
	if signed.Later && t.Now().Before(taken.ReceivedAt.Add(keyWait)) {
		return true, nil
	}
	judged.SenderKnown, judged.Covers = signed.Known, signed.Covers
	if judged.Virus {
		// A virus keeps the head alone.
		read.Text, read.Attachments = "", nil
	}
	err = t.Inbox.Keep(ctx, to, Arrival{
		SourceID: taken.ID, ReceivedAt: taken.ReceivedAt, Size: taken.Size, Letter: read, Judgement: judged,
	})
	if errorx.IsKind(err, errorx.KindUnavailable) {
		return true, err
	}
	if err != nil {
		return t.failed(ctx, taken, to, err)
	}
	return false, nil
}

func (t *Taker) failed(ctx context.Context, taken source.Taken, to Recipient, cause error) (bool, error) {
	setAside, err := t.Inbox.Failed(ctx, taken.ID, to, takeFailures)
	if err != nil {
		return true, err
	}
	if setAside {
		t.SetAside()
	}
	// The cause is not logged: it may quote the email.
	t.Logger.ErrorContext(ctx, "an email is not read", slog.String("source_id", taken.ID),
		slog.String("org", to.Org.String()), slog.Bool("set_aside", setAside),
		slog.String("kind", errorx.KindOf(cause).String()))
	return true, nil
}
