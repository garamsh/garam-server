package grpc

import (
	"context"

	policyv1 "github.com/garamsh/garam-server/lib/policy-sdk-go/gen/garam/policy/v1"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	feedgrpc "github.com/garamsh/garam-server/platform/internal/policyfeed/grpc"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/errorx"
)

// Rename gives the policy another name.
func (c *Client) Rename(ctx context.Context, w policyrelay.Write, name string) error {
	writer, err := subject(w.Writer)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	_, err = c.client.RenamePolicy(ctx, &policyv1.RenamePolicyRequest{
		Writer: writer, Org: w.Org.String(), Policy: policyGRN(w), Name: name, NeedsCarried: w.NeedsCarried,
	})
	return relayed(err)
}

// Deactivate takes the policy out of what decides.
func (c *Client) Deactivate(ctx context.Context, w policyrelay.Write) error {
	writer, err := subject(w.Writer)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	_, err = c.client.DeactivatePolicy(ctx, &policyv1.DeactivatePolicyRequest{
		Writer: writer, Org: w.Org.String(), Policy: policyGRN(w), NeedsCarried: w.NeedsCarried,
	})
	return relayed(err)
}

// PersonWrote refuses a policy the platform wrote. Its source writes it
// again, so a change made by hand would be undone without a word, and a
// removal would leave that source believing in a policy that is gone.
// The calls above send what they are given: the platform changes its
// own policies through them.
func (c *Client) PersonWrote(id string) error {
	if managedBy(id) != "" {
		return errorx.New(errorx.KindFailedPrecondition,
			"the platform wrote this policy: it is changed where it comes from")
	}
	return nil
}

// CheckMembership asks whether a change of who is in what leaves every
// guardrail on the writer where it was, or whether they may lift it.
func (c *Client) CheckMembership(ctx context.Context, w policyrelay.Write, moved []policyfeed.Entry) error {
	writer, err := subject(w.Writer)
	if err != nil {
		return err
	}
	changes := make([]*policyv1.EntityChange, len(moved))
	for i, e := range moved {
		changes[i] = feedgrpc.Proposed(e)
	}
	ctx, cancel := context.WithTimeout(ctx, feedgrpc.CallTimeout)
	defer cancel()
	_, err = c.client.CheckMembershipChange(ctx, &policyv1.CheckMembershipChangeRequest{
		Writer: writer, Org: w.Org.String(), Changes: changes,
	})
	return relayed(err)
}
