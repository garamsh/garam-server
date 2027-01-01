package agentemail

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"slices"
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

// attachWithin bounds what connecting asks of the mail service and the
// DNS.
const attachWithin = 20 * time.Second

// Connect begins a connecting of a name, pending until a look finds
// its value.
func (s *Service) Connect(ctx context.Context, org grn.GRN, given string, receives bool) (Domain, error) {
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
	var made bool
	d, err = s.repo.Connect(ctx, d, s.config.MaxPending, func(ctx context.Context) (Attached, error) {
		attached, err := s.attach(ctx, name, receives)
		made = attached.Made
		return attached, err
	})
	if err != nil && made {
		// No row may be left that would have the name taken off later.
		err = errors.Join(err, s.repo.Discard(context.WithoutCancel(ctx), name, s.remove(name)))
	}
	if err != nil {
		return Domain{}, err
	}
	return d, nil
}

// attach tells the service of a name, and takes it off again where the
// connecting cannot go on.
func (s *Service) attach(ctx context.Context, name string, receives bool) (_ Attached, err error) {
	// The name's lock and a database connection are held meanwhile.
	ctx, cancel := context.WithTimeout(ctx, attachWithin)
	defer cancel()
	made, err := s.domains.Add(ctx, name)
	if err != nil {
		return Attached{}, errorx.Wrap(err, "add the name at the mail service")
	}
	defer func() {
		if err != nil && made {
			err = errors.Join(err, s.domains.Remove(context.WithoutCancel(ctx), name))
		}
	}()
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
	return s.look(ctx, d)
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

// Sweep looks at the domains that are due and takes off the service the
// names nobody has any more. One that fails does not keep the others
// back.
func (s *Service) Sweep(ctx context.Context) error {
	due, err := s.repo.Due(ctx, s.now(), sweepBatch)
	if err != nil {
		return err
	}
	var failed []error
	for _, d := range due {
		if _, err := s.look(ctx, d); err != nil {
			failed = append(failed, err)
		}
	}
	unused, err := s.repo.Unused(ctx)
	if err != nil {
		return errors.Join(append(failed, err)...)
	}
	for _, name := range unused {
		if err := s.release(ctx, name); err != nil {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

func (s *Service) release(ctx context.Context, name string) error {
	return s.repo.Release(ctx, name, s.remove(name))
}

// remove takes name off the mail service.
func (s *Service) remove(name string) func(context.Context) error {
	return func(ctx context.Context) error { return s.domains.Remove(ctx, name) }
}

// look asks the DNS and the service of one domain and applies what
// they answered.
func (s *Service) look(ctx context.Context, d Domain) (Domain, error) {
	pending, err := s.repo.Pending(ctx, d.Name)
	if err != nil {
		return Domain{}, err
	}
	rivals := slices.DeleteFunc(pending, func(p Domain) bool { return p.Org == d.Org })
	f := look(ctx, s.resolver, d, rivals)
	// A service that does not answer has not said that it sees them.
	seen, err := s.domains.Seen(ctx, d.Name)
	f.Seen = err == nil && seen
	return s.repo.Apply(ctx, d.ID, d.LookedAt, f, s.now())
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
