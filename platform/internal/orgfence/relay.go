package orgfence

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/grn"
)

// Writes keeps what the policy service is asked to write.
type Writes interface {
	// Begin counts a write of the organization's policies that is about
	// to be asked for, and answers what is called once it was answered.
	Begin(ctx context.Context, org grn.GRN) (done func(), err error)
}

// Counted is relay with every write counted, so that a change of the
// organization that was asked about before it is asked about again. No
// caller holds the organization's lock.
func Counted(relay policyrelay.Service, writes Writes) policyrelay.Service {
	return &counted{Service: relay, writes: writes}
}

type counted struct {
	policyrelay.Service
	writes Writes
}

func (c *counted) in(ctx context.Context, org grn.GRN, write func() error) error {
	done, err := c.writes.Begin(ctx, org)
	if err != nil {
		return err
	}
	defer done()
	return write()
}

func (c *counted) Create(ctx context.Context, w policyrelay.Write, name string, body policyrelay.Body) error {
	return c.in(ctx, w.Org, func() error { return c.Service.Create(ctx, w, name, body) })
}

func (c *counted) AppendVersion(ctx context.Context, w policyrelay.Write, body policyrelay.Body) (version int32, err error) {
	err = c.in(ctx, w.Org, func() (err error) {
		version, err = c.Service.AppendVersion(ctx, w, body)
		return err
	})
	return version, err
}

func (c *counted) Activate(ctx context.Context, w policyrelay.Write) error {
	return c.in(ctx, w.Org, func() error { return c.Service.Activate(ctx, w) })
}

func (c *counted) RollBack(ctx context.Context, w policyrelay.Write, version int32) error {
	return c.in(ctx, w.Org, func() error { return c.Service.RollBack(ctx, w, version) })
}

func (c *counted) Delete(ctx context.Context, w policyrelay.Write) error {
	return c.in(ctx, w.Org, func() error { return c.Service.Delete(ctx, w) })
}

func (c *counted) Rename(ctx context.Context, w policyrelay.Write, name string) error {
	return c.in(ctx, w.Org, func() error { return c.Service.Rename(ctx, w, name) })
}

func (c *counted) Deactivate(ctx context.Context, w policyrelay.Write) error {
	return c.in(ctx, w.Org, func() error { return c.Service.Deactivate(ctx, w) })
}

func (c *counted) Purge(ctx context.Context, p policyrelay.Purge) (gone []string, err error) {
	err = c.in(ctx, p.Org, func() (err error) {
		gone, err = c.Service.Purge(ctx, p)
		return err
	})
	return gone, err
}
