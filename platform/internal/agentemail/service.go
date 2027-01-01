package agentemail

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Config is what a deployment sets of its email domains.
type Config struct {
	// Own is the domain garam sends its own email from, or empty.
	Own string
	// MaxPending is the limit on all pending rows, since each takes
	// one of the names the mail service allows.
	MaxPending int
}

// Service connects, looks at and disconnects domains.
type Service struct {
	repo     Repository
	domains  Domains
	resolver Resolver
	config   Config
	now      func() time.Time
}

// NewService builds the service; now is its clock.
func NewService(repo Repository, domains Domains, resolver Resolver, config Config, now func() time.Time) *Service {
	return &Service{repo: repo, domains: domains, resolver: resolver, config: config, now: now}
}

// sweepBatch bounds the rows one Sweep looks at.
const sweepBatch = 100

// What is asked of the mail service and the DNS is bounded: a connecting,
// a look at one domain, and a name taken off or made again.
const (
	attachWithin = 20 * time.Second
	lookWithin   = 10 * time.Second
	askWithin    = 10 * time.Second
	// holdFor is when a connecting that has not come back is given up.
	holdFor = time.Minute
	// looksAtOnce is how many domains a Sweep looks at beside each
	// other, so that one that answers late keeps few back.
	looksAtOnce = 8
)

// Connect begins a connecting of a name by a person, pending until a
// look finds its value.
func (s *Service) Connect(
	ctx context.Context, org, by grn.GRN, given string, receives bool,
) (Domain, error) {
	name, err := Name(given, s.config.Own)
	if err != nil {
		return Domain{}, err
	}
	var proof [16]byte
	rand.Read(proof[:])
	now := s.now()
	d := Domain{
		ID: uuid.New(), Org: org, Name: name, Proof: hex.EncodeToString(proof[:]), Receives: receives,
		State: StatePending, Changes: []Change{{State: StatePending, At: now}}, CreatedAt: now, NextLookAt: now,
	}
	hold := Hold{ID: uuid.New(), Org: org, By: by, Name: name, At: now, Until: now.Add(holdFor)}
	if err := s.repo.Reserve(ctx, hold, s.config.MaxPending); err != nil {
		return Domain{}, err
	}
	attached, err := s.attach(ctx, name, receives)
	// The service has been told by now, whoever has gone away.
	ctx = context.WithoutCancel(ctx)
	if err == nil {
		d.Records = attached.Records
		err = s.repo.Confirm(ctx, hold, d, attached.Made)
	}
	if err == nil {
		return d, nil
	}
	// A failure of the service or the DNS does not count against the
	// hour; the limit on what is asked at once holds those.
	left := errors.Join(
		s.repo.Abandon(ctx, hold, !errorx.IsKind(err, errorx.KindUnavailable)),
		s.release(ctx, name),
	)
	if left != nil {
		slog.ErrorContext(ctx, "an email domain's name is left to settle", slog.String("error", left.Error()))
	}
	return Domain{}, err
}

// attach tells the service of a name and reads what it wants of it.
func (s *Service) attach(ctx context.Context, name string, receives bool) (Attached, error) {
	ctx, cancel := context.WithTimeout(ctx, attachWithin)
	defer cancel()
	made, err := s.domains.Add(ctx, name)
	if err != nil {
		return Attached{}, errorx.Wrap(err, "add the name at the mail service")
	}
	records, err := s.domains.Records(ctx, name)
	if err != nil {
		return Attached{}, errorx.Wrap(err, "read the records of the mail service")
	}
	if !receives {
		records.Receiving = nil
		return Attached{Records: records, Made: made}, nil
	}
	found, answer := values(ctx, s.resolver, Record{Type: RecordMX, Name: name})
	if answer == Unanswered {
		return Attached{}, errorx.New(errorx.KindUnavailable, "the DNS did not answer for this name")
	}
	for _, mx := range found {
		if !slices.ContainsFunc(records.Receiving, func(r Record) bool { return host(r.Value) == mx }) {
			return Attached{}, ErrInUse
		}
	}
	return Attached{Records: records, Made: made}, nil
}

// Press is a person's look at a domain now, once a minute at most.
func (s *Service) Press(ctx context.Context, org grn.GRN, id uuid.UUID) (Domain, error) {
	now := s.now()
	d, err := s.repo.Press(ctx, org, id, now, now.Add(-time.Minute))
	if err != nil {
		return Domain{}, err
	}
	d, asked, err := s.look(ctx, d)
	if asked != nil {
		slog.ErrorContext(ctx, "the mail service did not answer for an email domain",
			slog.String("domain_id", id.String()), slog.String("error", asked.Error()))
	}
	return d, err
}

// Disconnect ends a domain at a person's word. The domain has ended once
// the row says so: a name the mail service does not give up now is left
// for Sweep, and fails nothing.
func (s *Service) Disconnect(ctx context.Context, org grn.GRN, id uuid.UUID) error {
	d, err := s.repo.End(ctx, org, id, s.now())
	if err != nil {
		return err
	}
	if err := s.release(ctx, d.Name); err != nil {
		slog.ErrorContext(ctx, "an email domain's name is left at the mail service", slog.String("error", err.Error()))
	}
	return nil
}

// Sweep looks at the domains that are due, those an organization has
// before those that wait, and takes off the service the names nobody has
// any more. One that fails does not keep the others back.
func (s *Service) Sweep(ctx context.Context) error {
	due, err := s.repo.Due(ctx, s.now(), sweepBatch)
	if err != nil {
		return err
	}
	var (
		mu     sync.Mutex
		failed []error
		looks  sync.WaitGroup
	)
	places := make(chan struct{}, looksAtOnce)
	for _, d := range due {
		places <- struct{}{}
		looks.Go(func() {
			defer func() { <-places }()
			_, asked, err := s.look(ctx, d)
			switch {
			case errorx.IsKind(asked, errorx.KindNotFound):
				// Taken off outside garam, or garam now asks another
				// region or account.
				asked = errorx.Wrap(asked,
					"the mail service has no name of email domain "+d.ID.String())
			case asked != nil:
				asked = errorx.Wrap(asked,
					"the mail service, of email domain "+d.ID.String())
			}
			mu.Lock()
			defer mu.Unlock()
			failed = append(failed, asked, err)
		})
	}
	looks.Wait()
	unused, err := s.repo.Unused(ctx, s.now())
	if err != nil {
		return errors.Join(append(failed, err)...)
	}
	for _, name := range unused {
		failed = append(failed, s.release(ctx, name))
	}
	return errors.Join(failed...)
}

// Occupied answers how many pending places are taken, of how many.
func (s *Service) Occupied(ctx context.Context) (taken, most int, err error) {
	taken, err = s.repo.Occupied(ctx, s.now())
	return taken, s.config.MaxPending, err
}

func (s *Service) release(ctx context.Context, name string) error {
	return s.repo.Release(ctx, name, s.now(), func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, askWithin)
		defer cancel()
		return s.domains.Remove(ctx, name)
	})
}

// look asks the DNS and the service of one domain and applies what they
// answered. asked is the service's failure to answer, which has not said
// that it sees the records.
func (s *Service) look(ctx context.Context, d Domain) (_ Domain, asked, err error) {
	pending, err := s.repo.Pending(ctx, d.Name)
	if err != nil {
		return Domain{}, nil, err
	}
	rivals := slices.DeleteFunc(pending, func(p Domain) bool { return p.Org == d.Org })
	bounded, cancel := context.WithTimeout(ctx, lookWithin)
	defer cancel()
	var sight Sight
	seeing := make(chan struct{})
	go func() {
		defer close(seeing)
		sight, asked = s.domains.Seen(bounded, d.Name)
	}()
	f := look(bounded, s.resolver, d, rivals)
	<-seeing
	if asked == nil {
		f.Service, f.Seen = sight, sight == SightSeen
	}
	looked, err := s.repo.Apply(ctx, d.ID, d.LookedAt, f, s.now())
	if err != nil {
		return Domain{}, asked, err
	}
	if looked.State == StateEnded || f.Value != Present || (f.Service != SightFailed && !looked.RenewalOwed) {
		return looked, asked, nil
	}
	if err := s.renew(ctx, looked, f.Service); err != nil {
		return looked, asked, errorx.Wrap(err, "make an email domain's name again")
	}
	looked, err = s.repo.Get(ctx, looked.Org, looked.ID)
	return looked, asked, err
}

// renew makes a name the service has given up on again, for a row whose
// value has been seen, and gives its rows the new records.
func (s *Service) renew(ctx context.Context, d Domain, sight Sight) error {
	now := s.now()
	hold := Hold{ID: uuid.New(), Name: d.Name, At: now, Until: now.Add(holdFor)}
	claimed, err := s.repo.ClaimRenewal(ctx, hold, d.RenewalOwed)
	if err != nil || !claimed {
		return err
	}
	signing, made, err := s.again(ctx, d.Name, sight)
	ctx = context.WithoutCancel(ctx)
	if err != nil || !made {
		// A name somebody else put there is left as it is.
		return errors.Join(err, s.repo.Unrenewed(ctx, hold, err == nil))
	}
	return s.repo.Renewed(ctx, hold, signing)
}

// again takes a failed name off and puts it there anew.
func (s *Service) again(ctx context.Context, name string, sight Sight) ([]Record, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, attachWithin)
	defer cancel()
	if sight == SightFailed {
		if err := s.domains.Remove(ctx, name); err != nil {
			return nil, false, err
		}
	}
	made, err := s.domains.Add(ctx, name)
	if err != nil || !made {
		return nil, false, err
	}
	records, err := s.domains.Records(ctx, name)
	return records.Signing, true, err
}

// Get answers one of an organization's domains.
func (s *Service) Get(ctx context.Context, org grn.GRN, id uuid.UUID) (Domain, error) {
	return s.repo.Get(ctx, org, id)
}

// List answers a page of an organization's domains, the ended ones too,
// as Repository.List does.
func (s *Service) List(ctx context.Context, org grn.GRN, after uuid.UUID, limit int) ([]Domain, error) {
	return s.repo.List(ctx, org, after, limit)
}

// Live answers an organization's domains that have not ended.
func (s *Service) Live(ctx context.Context, org grn.GRN) ([]Domain, error) {
	return s.repo.Live(ctx, org)
}

// BotsOn answers the bots that hold an address on a domain.
func (s *Service) BotsOn(ctx context.Context, org grn.GRN, id uuid.UUID) ([]grn.GRN, error) {
	return s.repo.BotsOn(ctx, org, id)
}
