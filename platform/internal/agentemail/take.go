package agentemail

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/garamsh/garam-server/platform/internal/agentemail/letter"
	"github.com/garamsh/garam-server/platform/internal/agentemail/source"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const (
	// takeFailures is how often an email is tried before it is set aside.
	takeFailures = 5
	// keyWait is how long after receipt a key that cannot be read is
	// tried again before the sender is not known.
	keyWait = time.Hour
	// An email that is not finished is hidden for firstWait, twice as
	// long each time after, and longestWait at the most, which is also
	// how long one that is set aside is hidden. The source has to keep an
	// email longer than that.
	firstWait   = 5 * time.Minute
	longestWait = 6 * time.Hour
	// boundWait hides one past a bound of the hour, and busyWait one
	// whose organization has its share of the takers.
	boundWait = time.Hour
	busyWait  = time.Minute
)

// wait is how long an email taken tries times and not finished is hidden.
func wait(tries int) time.Duration {
	d := firstWait
	for i := 1; i < tries && d < longestWait; i++ {
		d *= 2
	}
	return min(d, longestWait)
}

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
	// Takers is how many take at once, and one where it is not set. One
	// organization's email has half of them at the most, so that its
	// flood, or its senders' slow name servers, hold up no other's.
	Takers int

	mu     sync.Mutex
	taking map[grn.GRN]int
}

// Run takes email until ctx ends, and waits idle where none waits or a
// take failed.
func (t *Taker) Run(ctx context.Context, idle time.Duration, report func(error)) {
	var all sync.WaitGroup
	for range max(t.Takers, 1) {
		all.Go(func() {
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
		})
	}
	all.Wait()
}

// hold takes one of an organization's share of the takers, where one is
// free.
func (t *Taker) hold(org grn.GRN) (release func(), held bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.taking[org] >= max(t.Takers/2, 1) {
		return nil, false
	}
	if t.taking == nil {
		t.taking = map[grn.GRN]int{}
	}
	t.taking[org]++
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.taking[org]--; t.taking[org] == 0 {
			delete(t.taking, org)
		}
	}, true
}

// text is the raw email as every recipient of one take is judged by it.
type text struct {
	done   bool
	letter letter.Letter
	signed letter.Signed
	err    error
}

// TakeOne takes one email, or answers source.ErrNone. Where an error is
// answered, or a recipient has to wait, the email stays at the source,
// hidden longer the more often it was taken. Nothing it logs names an
// address or a word of the email.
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
	var read text
	// later is the soonest any recipient is worth another take, or zero
	// where all are done with.
	var later time.Duration
	again := func(after time.Duration) {
		if later == 0 || after < later {
			later = after
		}
	}
	if len(failed) > 0 {
		again(wait(taken.Tries))
	}
	// One recipient's failure holds up no other's: the key of one
	// organization may be out of reach.
	for _, to := range recipients {
		after, err := t.one(ctx, taken, to, &read)
		if err != nil {
			failed = append(failed, err)
		}
		if after > 0 {
			again(after)
		}
	}
	if later == 0 {
		return t.Source.Done(ctx, taken)
	}
	return errors.Join(append(failed, t.Source.Later(ctx, taken, later))...)
}

// one takes an email for one recipient, and answers how long until it is
// worth another take, or zero where it is done with.
func (t *Taker) one(ctx context.Context, taken source.Taken, to Recipient, read *text) (time.Duration, error) {
	release, held := t.hold(to.Org)
	if !held {
		return busyWait, nil
	}
	defer release()
	kept, setAside, err := t.Inbox.Taken(ctx, taken.ID, to)
	switch {
	case err != nil:
		return wait(taken.Tries), err
	case kept:
		return 0, nil
	case setAside:
		return longestWait, nil
	}
	address, org, err := t.Inbox.Since(ctx, taken.ID, to, t.Now().Add(-time.Hour))
	if err != nil {
		return wait(taken.Tries), err
	}
	if address >= t.Limits.PerAddress || org >= t.Limits.PerOrg {
		return boundWait, nil
	}
	// Counted before the work, which is what the bounds are of.
	if err := t.Inbox.Tried(ctx, taken.ID, to, t.Now()); err != nil {
		return wait(taken.Tries), err
	}
	return t.keep(ctx, taken, to, read)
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

// errPanic says that reading an email broke the reader.
var errPanic = errorx.New(errorx.KindInvalidArgument, "the reader broke on the email")

// read reads the raw email and checks its signatures, once for a take.
func (t *Taker) read(ctx context.Context, taken source.Taken, out *text) {
	if out.done {
		return
	}
	out.done = true
	defer func() {
		if recover() != nil {
			out.err = errPanic
		}
	}()
	body, err := t.Source.Open(ctx, taken)
	if err != nil {
		out.err = err
		return
	}
	defer func() { _ = body.Close() }()
	raw, err := io.ReadAll(body)
	if err != nil {
		out.err = errorx.Wrap(err, "read the raw email", errorx.KindUnavailable)
		return
	}
	if out.letter, out.err = letter.Read(raw); out.err == nil {
		out.signed = letter.Sender(raw, out.letter, nil, t.Lookup)
	}
}

// keep judges one email for one recipient and keeps it, or answers how
// long until it is to be tried again.
func (t *Taker) keep(ctx context.Context, taken source.Taken, to Recipient, read *text) (time.Duration, error) {
	t.read(ctx, taken, read)
	// Only an email that cannot be read, or is too large, is counted
	// against itself; a source or a store that is away is not its
	// failure.
	switch {
	case errorx.IsKind(read.err, errorx.KindInvalidArgument), errorx.IsKind(read.err, errorx.KindResourceExhausted):
		return t.failed(ctx, taken, to, read.err)
	case read.err != nil:
		return wait(taken.Tries), read.err
	}
	found, signed := read.letter, read.signed
	// A bot is never its own known sender.
	if len(found.From) == 1 && strings.EqualFold(found.From[0].Address, to.Address) {
		signed = letter.Signed{}
	}
	if signed.Later && t.Now().Before(taken.ReceivedAt.Add(keyWait)) {
		return wait(taken.Tries), nil
	}
	judged := Judgement{
		Spam: taken.Spam == source.Failed || (taken.DMARC == source.Failed &&
			(taken.Asks == source.AsksQuarantine || taken.Asks == source.AsksReject)),
		Virus: taken.Virus == source.Failed, VirusChecked: taken.Virus != source.NotKnown,
		SenderKnown: signed.Known, Covers: signed.Covers,
	}
	if judged.Virus {
		// A virus keeps the head alone.
		found.Text, found.Attachments = "", nil
	}
	err := t.Inbox.Keep(ctx, to, Arrival{
		SourceID: taken.ID, ReceivedAt: taken.ReceivedAt, KeptAt: t.Now(), Size: taken.Size, Letter: found,
		Judgement: judged,
	})
	if err != nil {
		return wait(taken.Tries), err
	}
	return 0, nil
}

func (t *Taker) failed(ctx context.Context, taken source.Taken, to Recipient, cause error) (time.Duration, error) {
	setAside, err := t.Inbox.Failed(ctx, taken.ID, to, takeFailures)
	if err != nil {
		return wait(taken.Tries), err
	}
	// The cause is not logged: it may quote the email.
	t.Logger.ErrorContext(ctx, "an email is not read", slog.String("source_id", taken.ID),
		slog.String("org", to.Org.String()), slog.Bool("set_aside", setAside),
		slog.String("kind", errorx.KindOf(cause).String()))
	if setAside {
		t.SetAside()
		return longestWait, nil
	}
	return wait(taken.Tries), nil
}
