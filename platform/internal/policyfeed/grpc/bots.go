package grpc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"google.golang.org/grpc/status"

	policyv1 "github.com/garamsh/garam-server/lib/policy-sdk-go/gen/garam/policy/v1"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// SendBotLinks writes each bot's worker link while it is live and its
// owner link while a member's registration of it is kept, and removes
// each it does not hold, one policy of the policy service per link
// (ADR-0351). Both are named by the bot, so a link written again is
// found there and one removed again is not, and neither is a fault, as
// SendLinks's. A bot the service refuses with a code in permanentCodes
// has both its links removed and is set aside, as a member's link is.
func (s *Sender) SendBotLinks(
	ctx context.Context, links []policyfeed.BotLink,
) ([]policyfeed.BotLinkRefusal, error) {
	var refused []policyfeed.BotLinkRefusal
	for _, l := range links {
		err := s.sendBotLink(ctx, l)
		switch {
		case err == nil:
		case permanent(err):
			if err := s.denyBotLink(ctx, l); err != nil {
				return nil, err
			}
			refused = append(refused, policyfeed.BotLinkRefusal{
				Link: l, Code: status.Code(err).String(), Reason: err.Error(),
			})
		default:
			return nil, err
		}
	}
	return refused, nil
}

func (s *Sender) sendBotLink(ctx context.Context, l policyfeed.BotLink) error {
	orgGRN, worker, owner, err := botPolicies(l.Bot)
	if err != nil {
		return err
	}
	bot := &policyv1.EntityRef{Type: "Iam::Bot", Id: l.Bot}
	if l.Worker {
		err = s.writePolicy(ctx, orgGRN, worker, "bot worker link", &policyv1.RoleLink{
			Role:      policyv1.Role_ROLE_WORKER,
			Scope:     policyv1.RoleScope_ROLE_SCOPE_ORGANIZATION,
			Principal: bot,
			Resource:  &policyv1.EntityRef{Type: "Iam::Org", Id: orgGRN.String()},
		})
	} else {
		err = s.removePolicy(ctx, orgGRN, worker)
	}
	if err != nil {
		return err
	}
	if l.Owner == "" {
		return s.removePolicy(ctx, orgGRN, owner)
	}
	return s.writePolicy(ctx, orgGRN, owner, "bot owner link", &policyv1.RoleLink{
		Role:      policyv1.Role_ROLE_OWNER,
		Scope:     policyv1.RoleScope_ROLE_SCOPE_BOT,
		Principal: &policyv1.EntityRef{Type: "Iam::User", Id: l.Owner},
		Resource:  bot,
	})
}

// denyBotLink removes both links of the bot, so a link the service
// would not write grants nothing. A removal refused for the reason the
// write was is not a fault of the removal, as denyLink's.
func (s *Sender) denyBotLink(ctx context.Context, l policyfeed.BotLink) error {
	orgGRN, worker, owner, err := botPolicies(l.Bot)
	if err != nil {
		return err
	}
	for _, policy := range []string{worker, owner} {
		if err := s.removePolicy(ctx, orgGRN, policy); err != nil && !permanent(err) {
			return err
		}
	}
	return nil
}

// botPolicies names the organization a bot is of and the two policies
// that hold its links: `link-worker-<hex>`, named as a member's link of
// the worker role is, and `link-bot-owner-<hex>`, where <hex> is the
// first 16 bytes of the SHA-256 of the bot's GRN. The policy service
// reserves both identifiers to the platform (ADR-0351).
func botPolicies(bot string) (orgGRN grn.GRN, worker, owner string, err error) {
	g, err := grn.Parse(bot)
	if err != nil {
		return grn.GRN{}, "", "", errorx.Wrap(err, "bot link bot", errorx.KindInternal)
	}
	if g.ServiceType != "bot" {
		return grn.GRN{}, "", "", errorx.New(errorx.KindInternal, "bot link names no bot")
	}
	sum := sha256.Sum256([]byte(bot))
	tail := hex.EncodeToString(sum[:16])
	return grn.Org(g.Organization),
		grn.New(g.Organization, "policy", "link-worker-"+tail).String(),
		grn.New(g.Organization, "policy", "link-bot-owner-"+tail).String(),
		nil
}
