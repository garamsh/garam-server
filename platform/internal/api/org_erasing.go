package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/staffaccess"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ErasingServices asks the services of an organization to erase it, and
// answers whether each has said done.
type ErasingServices interface {
	Ask(ctx context.Context, s orgservice.Subject) (bool, error)
}

// servicesWithin is how long one deletion waits for the services.
const servicesWithin = 20 * time.Second

// WithErasing has a deletion of an organization ask the services. Without
// it a deletion that reaches them is refused by the store.
func (s *Server) WithErasing(services ErasingServices) *Server {
	s.erasing = services
	return s
}

// askToErase asks every service to erase of, and waits servicesWithin.
// What was asked goes on past the wait and past the request, since a try
// cut off would begin from nothing.
func (s *Server) askToErase(ctx context.Context, of grn.GRN) error {
	if s.erasing == nil {
		return nil
	}
	type answer struct {
		done bool
		err  error
	}
	answered := make(chan answer, 1)
	go func() {
		done, err := s.erasing.Ask(context.WithoutCancel(ctx), orgservice.Subject{GRN: of, Org: true})
		answered <- answer{done, err}
	}()
	select {
	case a := <-answered:
		if a.err == nil && !a.done {
			a.err = org.ErrServicesBusy
		}
		return a.err
	case <-time.After(servicesWithin):
		return org.ErrServicesBusy
	case <-ctx.Done():
		return ctx.Err()
	}
}

// gone reports whether of is no organization any more.
func (s *Server) gone(ctx context.Context, of grn.GRN) bool {
	_, err := s.orgs.GetOrg(ctx, of)
	return errorx.IsKind(err, errorx.KindNotFound)
}

// refuseErased refuses what reaches an organization that is being erased.
func (s *Server) refuseErased(ctx context.Context, of grn.GRN) error {
	if s.orgs == nil {
		return nil
	}
	erasing, err := s.orgs.Erasing(ctx, of)
	if err == nil && erasing {
		err = pgxerr.ErrOrgDeleting
	}
	return err
}

// deletionRoute is the one route an organization being erased answers.
const deletionRoute = "DELETE /v1/orgs/{org}"

// Closed refuses every route of an organization that is being erased but
// the deletion's own (ADR-0467 decision 15).
func (s *Server) Closed(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if of := r.PathValue("org"); of != "" && r.Pattern != deletionRoute {
			if err := s.refuseErased(r.Context(), orgGRN(of)); err != nil {
				if errors.Is(err, pgxerr.ErrOrgDeleting) && ofStaffGrants(r.Pattern) {
					err = staffaccess.ErrNotFound
				}
				writeError(w, err)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

const (
	// erasingWithin bounds one try at one organization, so that one that
	// hangs holds up none behind it.
	erasingWithin = 5 * time.Minute
	// stuckAfter is how long after its erasing began an organization not
	// erased is one that is stuck.
	stuckAfter = time.Hour
	// stuckUnknown is answered in place of a count that could not be read.
	stuckUnknown = -1
)

// FinishErasing goes on with every deletion whose services were asked,
// and answers how many are stuck and what failed. One that waits for a
// service is not a failure: the service's own failures are told as they
// are asked. One another process finished is none either.
func (s *Server) FinishErasing(ctx context.Context) (stuck int, err error) {
	erasing, err := s.orgs.ErasingOrgs(ctx)
	if err != nil {
		return stuckUnknown, err
	}
	var failed []error
	for _, e := range erasing {
		err := s.finishErasing(ctx, e)
		if err == nil || errors.Is(err, org.ErrOrgNotFound) {
			continue
		}
		if time.Since(e.Since) >= stuckAfter {
			stuck++
		}
		if !errors.Is(err, orgservice.ErrStillErasing) {
			failed = append(failed, err)
		}
	}
	return stuck, errors.Join(failed...)
}

func (s *Server) finishErasing(ctx context.Context, e org.Erasing) error {
	ctx, cancel := context.WithTimeout(ctx, erasingWithin)
	defer cancel()
	if err := s.orgs.BeginErasing(ctx, e.Org, e.By); err != nil {
		return err
	}
	// Past the wait the base runs what each service declared, so a service
	// that hangs is not asked again first.
	if s.erasing != nil && time.Since(e.Since) < orgservice.DeclaredAfter {
		if _, err := s.erasing.Ask(ctx, orgservice.Subject{GRN: e.Org, Org: true}); err != nil {
			return err
		}
	}
	// What the request ended is ended again: it may have stopped here.
	if _, err := s.endOrgApps(ctx, e.By, e.Org); err != nil {
		return err
	}
	if s.connections != nil {
		if err := s.connections.DisconnectAll(ctx, e.Org, e.By); err != nil {
			return err
		}
	}
	ctx, _ = s.recording(ctx)
	return s.orgs.DeleteOrg(ctx, e.Org)
}
