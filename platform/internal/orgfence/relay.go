package orgfence

import (
	"context"
	"errors"

	"github.com/garamsh/garam-server/platform/internal/asking"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Writes keeps what the policy service is asked to write.
type Writes interface {
	// Begin counts a write of the organization's policies that is about
	// to be asked for, and answers what is called once it was answered.
	// Until then the write is waited for, and not past when it lapses.
	// needs is the number of the last change of who, or of a team or a
	// project they are in, that the policy service has yet to be told of,
	// and 0 where it was told of all.
	Begin(ctx context.Context, org grn.GRN, who ...grn.GRN) (needs int64, done func(), err error)
}

// Counted is relay with every write counted, so that a change of the
// organization that was asked about before it is asked about again. A
// write that is decided on its writer's rights names the last change of
// them that is still on its way, and is refused ErrBusy where the policy
// service was not told of it (ADR-0473 decision 7). No caller holds the
// organization's lock.
func Counted(relay policyrelay.Service, writes Writes) policyrelay.Service {
	return &counted{Service: relay, writes: writes}
}

type counted struct {
	policyrelay.Service
	writes Writes
}

// in makes the write once the changes it rests on are counted. Those who
// asked in a bot's run are named for that count alone: no right of
// theirs is asked here.
func (c *counted) in(ctx context.Context, w policyrelay.Write, write func(policyrelay.Write) error) error {
	needs, done, err := c.writes.Begin(ctx, w.Org, append(asking.Askers(ctx), w.Writer)...)
	if err != nil {
		return err
	}
	w.NeedsCarried = needs
	err = write(w)
	if answered(err) {
		done()
	}
	if !errors.Is(err, policyrelay.ErrBehind) {
		return err
	}
	if change := In(ctx); change != nil {
		return change.refuse()
	}
	return ErrBusy
}

// answered is whether err is an answer of the policy service, which
// wrote or refused. After any other, as a call that ended or was cut
// off, it may still write.
func answered(err error) bool {
	if err == nil {
		return true
	}
	switch errorx.KindOf(err) {
	case errorx.KindInvalidArgument, errorx.KindNotFound, errorx.KindAlreadyExists, errorx.KindFailedPrecondition,
		errorx.KindPermissionDenied, errorx.KindUnauthenticated, errorx.KindUnimplemented:
		return true
	default:
		return false
	}
}

func (c *counted) Create(ctx context.Context, w policyrelay.Write, name string, body policyrelay.Body) error {
	return c.in(ctx, w, func(w policyrelay.Write) error { return c.Service.Create(ctx, w, name, body) })
}

func (c *counted) AppendVersion(ctx context.Context, w policyrelay.Write, body policyrelay.Body) (version int32, err error) {
	err = c.in(ctx, w, func(w policyrelay.Write) (err error) {
		version, err = c.Service.AppendVersion(ctx, w, body)
		return err
	})
	return version, err
}

func (c *counted) Activate(ctx context.Context, w policyrelay.Write) error {
	return c.in(ctx, w, func(w policyrelay.Write) error { return c.Service.Activate(ctx, w) })
}

func (c *counted) RollBack(ctx context.Context, w policyrelay.Write, version int32) error {
	return c.in(ctx, w, func(w policyrelay.Write) error { return c.Service.RollBack(ctx, w, version) })
}

func (c *counted) Delete(ctx context.Context, w policyrelay.Write) error {
	return c.in(ctx, w, func(w policyrelay.Write) error { return c.Service.Delete(ctx, w) })
}

func (c *counted) Rename(ctx context.Context, w policyrelay.Write, name string) error {
	return c.in(ctx, w, func(w policyrelay.Write) error { return c.Service.Rename(ctx, w, name) })
}

func (c *counted) Deactivate(ctx context.Context, w policyrelay.Write) error {
	return c.in(ctx, w, func(w policyrelay.Write) error { return c.Service.Deactivate(ctx, w) })
}

// Undo counts the changes an undoing rests on, as the write it makes.
func (c *counted) Undo(ctx context.Context, w policyrelay.Write, line int64) (policyrelay.Undone, error) {
	var out policyrelay.Undone
	err := c.in(ctx, w, func(w policyrelay.Write) (err error) {
		out, err = c.Service.Undo(ctx, w, line)
		return err
	})
	return out, err
}

// Purge names the actor's last change where it may judge a guardrail,
// one that names what goes, and none where it keeps them all, which
// decides nothing and so is not refused for being early.
func (c *counted) Purge(ctx context.Context, p policyrelay.Purge) ([]string, error) {
	needs, done, err := c.writes.Begin(ctx, p.Org, append(asking.Askers(ctx), p.Actor)...)
	if err != nil {
		return nil, err
	}
	if !p.KeepsNaming {
		p.NeedsCarried = needs
	}
	gone, err := c.Service.Purge(ctx, p)
	if answered(err) {
		done()
	}
	if !errors.Is(err, policyrelay.ErrBehind) {
		return gone, err
	}
	if change := In(ctx); change != nil {
		return nil, change.refuse()
	}
	return nil, ErrBusy
}
