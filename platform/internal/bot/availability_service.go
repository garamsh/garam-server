package bot

import (
	"context"
	"errors"
	"time"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// AvailabilityReadsPerBot bounds the reads and watch polls sent for one
// bot per operator.ExchangeWindow (ADR-0197 decision 5): five a second,
// far past one held poll's pace.
const AvailabilityReadsPerBot = 300

// ErrBotNotFound answers a bot no live Bot declaration of the
// organization names, and one of another organization's.
var ErrBotNotFound = errorx.New(errorx.KindNotFound, "bot not found")

// AvailabilityStore keeps what garam judged of each bot (ADR-0197).
type AvailabilityStore interface {
	// BotPlace answers the instance the live Bot declaration bot names
	// is placed on, or ErrBotNotFound.
	BotPlace(ctx context.Context, bot grn.GRN) (grn.GRN, error)
	// BotPlaces answers, for many bots at once, the instance each is
	// placed on, with the store's time now. A bot no live Bot
	// declaration names is left out.
	BotPlaces(ctx context.Context, bots []grn.GRN) (map[grn.GRN]grn.GRN, time.Time, error)
	// ReportArrivals answers the report kept of each of places that
	// has one, by place.
	ReportArrivals(ctx context.Context, places []grn.GRN) (map[grn.GRN]ReportArrival, error)
	// EvaluateAvailability judges every live Bot declaration of g on
	// its kept report and contact by the store's clock, writes each
	// judgement that differs from the kept one in status or reason with
	// a new version and since, and announces it to the polls held on
	// the bot. app.ErrInstanceNotFound where the record is gone.
	EvaluateAvailability(ctx context.Context, g grn.GRN, contact *time.Time) error
	// Availability answers what was last judged of bot, or
	// ErrBotNotFound. Its LastContactAt is not the store's.
	Availability(ctx context.Context, bot grn.GRN) (Availability, error)
	// InstancesWithBots answers the instances a live Bot declaration is
	// placed on.
	InstancesWithBots(ctx context.Context) ([]grn.GRN, error)
}

// ContactReader answers an instance's last contact, which the app
// system records (ADR-0193); app.Store is one.
type ContactReader interface {
	LastContact(ctx context.Context, g grn.GRN) (*time.Time, error)
	// LastContacts answers the latest contact of each of gs that has
	// made one.
	LastContacts(ctx context.Context, gs []grn.GRN) (map[grn.GRN]time.Time, error)
}

// ReportArrival is the report kept of one place and when it arrived by
// the store's clock, or why it cannot be read.
type ReportArrival struct {
	Report     *Report
	ReceivedAt time.Time
	Err        error
}

// AvailabilityConfig holds what an AvailabilityService waits on.
type AvailabilityConfig struct {
	// Now supplies the current time for the rate limits; zero takes
	// time.Now.
	Now func() time.Time
	// Wakes is where a held poll waits for a change to its bot; nil
	// holds each poll until its recheck.
	Wakes *Wakes
	// Recheck is how often a held poll reads again unwoken; zero takes
	// DeclarationRecheck.
	Recheck time.Duration
}

// AvailabilityService answers each bot's availability and judges it
// again on every read, so an answer is true whether or not a sweep has
// run (ADR-0197 decision 4).
type AvailabilityService struct {
	store    AvailabilityStore
	contacts ContactReader
	cfg      AvailabilityConfig
	limit    *operator.Limiter
}

// NewAvailabilityService constructs the service over the store of
// judgements and the app system's contacts.
func NewAvailabilityService(store AvailabilityStore, contacts ContactReader, cfg AvailabilityConfig) *AvailabilityService {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Wakes == nil {
		cfg.Wakes = NewWakes()
	}
	if cfg.Recheck == 0 {
		cfg.Recheck = DeclarationRecheck
	}
	return &AvailabilityService{store: store, contacts: contacts, cfg: cfg,
		limit: operator.NewLimiter(operator.LimiterConfig{Limit: AvailabilityReadsPerBot,
			Window: operator.ExchangeWindow, MaxKeys: operator.TrackedClients, Now: cfg.Now})}
}

// Evaluate judges the live Bot declarations of g now: on each report
// and by Sweep (ADR-0197 decision 4).
func (a *AvailabilityService) Evaluate(ctx context.Context, g grn.GRN) error {
	contact, err := a.contacts.LastContact(ctx, g)
	if err != nil {
		return err
	}
	return a.store.EvaluateAvailability(ctx, g, contact)
}

// Read answers bot's availability after judging it again, or
// ErrBotNotFound for a bot of another organization or none.
func (a *AvailabilityService) Read(ctx context.Context, bot grn.GRN) (Availability, error) {
	if err := a.limit.Check(bot.String()); err != nil {
		return Availability{}, err
	}
	place, err := a.place(ctx, bot)
	if err != nil {
		return Availability{}, err
	}
	return a.judged(ctx, bot, place)
}

// Watch answers bot's availability once its version is not after,
// holding up to wait for a change, and answers the current state where
// the cursor is behind or the wait is out (ADR-0197 decision 5). A nil
// after is a read.
func (a *AvailabilityService) Watch(ctx context.Context, bot grn.GRN, after *int64, wait time.Duration) (Availability, error) {
	if wait < 0 || wait > MaxWait {
		return Availability{}, errorx.New(errorx.KindInvalidArgument, "wait is not from 0 to 50 seconds")
	}
	if err := a.limit.Check(bot.String()); err != nil {
		return Availability{}, err
	}
	place, err := a.place(ctx, bot)
	if err != nil {
		return Availability{}, err
	}
	// Subscribed before the first read, so a change between the read
	// and the wait still wakes it.
	woken, stop := a.cfg.Wakes.Subscribe(bot)
	defer stop()
	held := time.NewTimer(wait)
	defer held.Stop()
	recheck := time.NewTicker(a.cfg.Recheck)
	defer recheck.Stop()
	for expired := false; ; {
		current, err := a.judged(ctx, bot, place)
		if err != nil {
			return Availability{}, err
		}
		if after == nil || current.Version != *after || expired {
			return current, nil
		}
		select {
		case <-woken:
		case <-recheck.C:
		case <-held.C:
			expired = true
		case <-ctx.Done():
			return Availability{}, errorx.Wrap(ctx.Err(), "watch availability", errorx.KindCanceled)
		}
	}
}

// Judged answers the verdict of each of bots, judged now, for a list
// that shows many at once. It reads the store the same number of times
// however many there are, waits for nothing, spends none of a bot's
// reads and keeps no judgement: Read, a report and Sweep do that. A bot
// named by no live Bot declaration of its organization is left out, and
// so is one whose facts cannot be read, which warn is told of.
func (a *AvailabilityService) Judged(ctx context.Context, bots []grn.GRN, warn func(grn.GRN, error)) (map[grn.GRN]Verdict, error) {
	verdicts := make(map[grn.GRN]Verdict, len(bots))
	if len(bots) == 0 {
		return verdicts, nil
	}
	places, now, err := a.store.BotPlaces(ctx, bots)
	if err != nil {
		return nil, err
	}
	held := make([]grn.GRN, 0, len(places))
	seen := map[grn.GRN]bool{}
	for b, place := range places {
		if place.Organization != b.Organization {
			delete(places, b)
			continue
		}
		if !seen[place] {
			seen[place] = true
			held = append(held, place)
		}
	}
	contacts, err := a.contacts.LastContacts(ctx, held)
	if err != nil {
		return nil, err
	}
	reports, err := a.store.ReportArrivals(ctx, held)
	if err != nil {
		return nil, err
	}
	for b, place := range places {
		kept := reports[place]
		if kept.Err != nil {
			warn(b, kept.Err)
			continue
		}
		evidence := AvailabilityEvidence{Report: kept.Report, ReceivedAt: kept.ReceivedAt}
		if at, ok := contacts[place]; ok {
			evidence.LastContactAt = &at
		}
		verdicts[b] = Judge(b.Identifier, evidence, now)
	}
	return verdicts, nil
}

// Known answers nil where a live Bot declaration of the bot's
// organization names bot, and ErrBotNotFound for one of another
// organization's and one that does not exist.
func (a *AvailabilityService) Known(ctx context.Context, bot grn.GRN) error {
	_, err := a.place(ctx, bot)
	return err
}

// Place answers the instance the live Bot declaration bot names is
// placed on, the record whose live channel reaches its workspaces, and
// ErrBotNotFound for one of another organization's and one that does
// not exist. It judges nothing.
func (a *AvailabilityService) Place(ctx context.Context, bot grn.GRN) (grn.GRN, error) {
	return a.place(ctx, bot)
}

func (a *AvailabilityService) place(ctx context.Context, bot grn.GRN) (grn.GRN, error) {
	place, err := a.store.BotPlace(ctx, bot)
	if err != nil {
		return grn.GRN{}, err
	}
	if place.Organization != bot.Organization {
		return grn.GRN{}, ErrBotNotFound
	}
	return place, nil
}

// judged judges bot's place and answers bot's availability with the
// place's last contact.
func (a *AvailabilityService) judged(ctx context.Context, bot, place grn.GRN) (Availability, error) {
	contact, err := a.contacts.LastContact(ctx, place)
	if errors.Is(err, app.ErrInstanceNotFound) {
		return Availability{}, ErrBotNotFound
	}
	if err != nil {
		return Availability{}, err
	}
	if err := a.store.EvaluateAvailability(ctx, place, contact); err != nil {
		if errors.Is(err, app.ErrInstanceNotFound) {
			return Availability{}, ErrBotNotFound
		}
		return Availability{}, err
	}
	current, err := a.store.Availability(ctx, bot)
	if err != nil {
		return Availability{}, err
	}
	current.LastContactAt = contact
	return current, nil
}

// Sweep judges every instance holding a Bot declaration each every
// until ctx is done, so a place that went silent is answered within
// AvailabilityRecheck of its deadline with nothing received (ADR-0197
// decision 4). A failure is handed to warn and the sweep goes on.
func (a *AvailabilityService) Sweep(ctx context.Context, every time.Duration, warn func(error)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		places, err := a.store.InstancesWithBots(ctx)
		if err != nil && ctx.Err() == nil {
			warn(err)
		}
		for _, place := range places {
			if err := a.Evaluate(ctx, place); err != nil && ctx.Err() == nil &&
				!errors.Is(err, app.ErrInstanceNotFound) {
				warn(err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
