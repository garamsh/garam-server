package machineapi

import (
	"context"

	"github.com/garamsh/garam-server/platform/internal/asking"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// WithSendPolicy makes the policy service the decision of every send
// inside the sender's organization, and reads bots through held and
// mailed: inside, to tell a recipient that names no bot from one the
// service can decide, and across the boundary, through held alone, to
// read whether the recipient's contact is public (ADR-0321). Without
// them a send is answered as unavailable rather than admitted: nothing
// else decides one.
func (s *Server) WithSendPolicy(decisions policydecision.Service, held BotReader, mailed MailedBots) *Server {
	s.decisions = asking.Service(decisions)
	s.held = held
	s.mailed = mailed
	return s
}

// errSendDenied is the denial of one send inside the sender's
// organization, which is a refusal garam records rather than a failure
// to decide.
var errSendDenied = errorx.New(errorx.KindPermissionDenied, "sender may not send to this recipient")

// errNoSendPolicy is what a send answers when no policy service is
// configured.
var errNoSendPolicy = errorx.New(errorx.KindUnavailable, "no policy service is configured to decide")

// crossingRefusal is what a post garam does not carry across the
// organization boundary stores instead. garam cannot route the message,
// so the answer is not a status: the refusal returns to the sender as
// an ordinary inbound message (ADR-0013), and the post is answered once
// that is stored, as for any other. It is sent under the intended
// recipient's identity because garam holds none of its own (ADR-0024);
// the body says neither that the recipient's contact is private nor
// that it is absent, so it tells the sender nothing about the other
// organization, and the key derives from the sender's so a retried
// post is answered with the refusal already stored rather than piling
// up one per retry. garam is its author, so its signature names garam
// as the sender it vouches for (ADR-0101), and its mark is unknown
// (ADR-0321).
func crossingRefusal(sender, recipient grn.GRN, key string) (from, to grn.GRN, refusalKey, body string, author message.Author) {
	body = "garam could not deliver your message to " + recipient.String() +
		": a message to this recipient is not permitted"
	return recipient, sender, "crossing-refused:" + sender.String() + ":" + key, body, message.AuthorGaram
}

// authorizeSend reports whether sender's post to recipient is admitted
// to the queue (ADR-0321). Being of one organization admits nothing by
// itself:
//
//   - inside the sender's organization, a recipient that names no bot,
//     neither one garam holds nor a registered or declared one, is
//     admitted unasked and stored as a routing failure (ADR-0013), and
//     every bot is the policy service's decision;
//   - across the boundary, a recipient is admitted where it is a bot
//     garam holds whose contact is public, and refused otherwise. The
//     service is not asked, since tenant isolation denies every
//     question across it; the recipient reads the mark the message is
//     handed out with and decides what it is worth.
//
// A refusal across the boundary is not an error: admitted is false, and
// the caller answers the post with the refusal message. A denial inside
// the organization is the error, recorded as a refused send before it
// is answered (ADR-0106). A service or a store that cannot answer is
// the error too, and nothing is stored.
//
// delegated is the token the post came with where it was a bot's
// delegated one, nil otherwise: the policy service is then asked for the
// owner and the bot both (ADR-0374 decision 4).
func (s *Server) authorizeSend(ctx context.Context, sender, recipient grn.GRN, fence *message.Fence, delegated *identity.Accepted) (bool, error) {
	if err := sender.Validate(); err != nil {
		return false, err
	}
	if err := recipient.Validate(); err != nil {
		return false, err
	}
	if sender.Organization != recipient.Organization {
		return s.publicContact(ctx, recipient)
	}
	named, err := s.namesBot(ctx, recipient)
	if err != nil {
		return false, err
	}
	if !named {
		return true, nil
	}
	allowed, err := s.decide(ctx, sender, recipient, delegated)
	if err != nil {
		return false, err
	}
	if allowed {
		return true, nil
	}
	if refused := s.messages.Refuse(ctx, sender, recipient, fence); refused != nil {
		return false, refused
	}
	return false, errSendDenied
}

// publicContact reports whether recipient names a bot garam holds
// whose contact its organization made public. A bot that is not
// there and one whose contact is private answer alike.
func (s *Server) publicContact(ctx context.Context, recipient grn.GRN) (bool, error) {
	held, err := s.heldBot(ctx, recipient)
	if err != nil || held == nil {
		return false, err
	}
	return held.ContactPublic, nil
}

// namesBot reports whether recipient names a bot: one garam holds, or a
// registered or declared one, which may have mail.
func (s *Server) namesBot(ctx context.Context, recipient grn.GRN) (bool, error) {
	held, err := s.heldBot(ctx, recipient)
	if err != nil || held != nil {
		return held != nil, err
	}
	if recipient.ServiceType != bot.ServiceType {
		return false, nil
	}
	if s.mailed == nil {
		return false, errNoSendPolicy
	}
	return s.mailed.HoldsMail(ctx, recipient)
}

// heldBot answers the bot recipient names, or nil where garam holds
// none. A recipient of another type names none, whatever its id.
func (s *Server) heldBot(ctx context.Context, recipient grn.GRN) (*bot.Bot, error) {
	if recipient.ServiceType != bot.ServiceType {
		return nil, nil
	}
	if s.held == nil {
		return nil, errNoSendPolicy
	}
	held, err := s.held.Get(ctx, recipient)
	if errorx.IsKind(err, errorx.KindNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return held, nil
}

// decide asks the policy service whether sender may send to recipient.
// For a bot's delegated token it asks as the owner with the bot as the
// actor, and the service allows only where both are allowed.
func (s *Server) decide(ctx context.Context, sender, recipient grn.GRN, delegated *identity.Accepted) (bool, error) {
	return s.allows(ctx, askedAs(sender, delegated), message.ActionSend, recipient)
}

// askedAs is the question's parties for sender: the sender itself, or
// the owner a delegated token speaks for with the bot as the actor
// (ADR-0374 decision 4).
func askedAs(sender grn.GRN, delegated *identity.Accepted) policydecision.Question {
	if delegated == nil {
		return policydecision.Question{Subject: sender}
	}
	return policydecision.Question{Subject: delegated.Owner, Actor: delegated.Bot}
}

// allows asks the policy service whether the question's parties may take
// action on resource.
func (s *Server) allows(ctx context.Context, parties policydecision.Question, action string, resource grn.GRN) (bool, error) {
	if s.decisions == nil {
		return false, errNoSendPolicy
	}
	parties.Action, parties.Resource = action, resource
	d, err := s.decisions.Evaluate(ctx, parties)
	if err != nil {
		return false, s.issuer.Undecided(ctx, parties, err)
	}
	return d.Allowed, nil
}
