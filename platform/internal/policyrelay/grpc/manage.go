package grpc

import (
	"context"

	policyv1 "github.com/garamsh/garam-server/lib/policy-sdk-go/gen/garam/policy/v1"
	feedgrpc "github.com/garamsh/garam-server/platform/internal/policyfeed/grpc"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/errorx"
)

// Rename gives the policy another name.
func (c *Client) Rename(ctx context.Context, w policyrelay.Write, name string) error {
	if err := personWrote(w.ID); err != nil {
		return err
	}
	writer, err := subject(w.Writer)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	_, err = c.client.RenamePolicy(ctx, &policyv1.RenamePolicyRequest{
		Writer: writer, Org: w.Org.String(), Policy: policyGRN(w), Name: name,
	})
	return relayed(err)
}

// Deactivate takes the policy out of what decides.
func (c *Client) Deactivate(ctx context.Context, w policyrelay.Write) error {
	if err := personWrote(w.ID); err != nil {
		return err
	}
	writer, err := subject(w.Writer)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	_, err = c.client.DeactivatePolicy(ctx, &policyv1.DeactivatePolicyRequest{
		Writer: writer, Org: w.Org.String(), Policy: policyGRN(w),
	})
	return relayed(err)
}

// personWrote refuses a policy the platform wrote. Its source writes it
// again, so a name given or a deactivation would be undone without a
// word the next time that happens.
func personWrote(id string) error {
	if managedBy(id) != "" {
		return errorx.New(errorx.KindFailedPrecondition,
			"the platform wrote this policy: it is changed where it comes from")
	}
	return nil
}
