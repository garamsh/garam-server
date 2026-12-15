package machineapi

import (
	"context"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/platform/internal/agent"
	"github.com/garamsh/garam/platform/internal/message"
	"github.com/garamsh/garam/platform/internal/policydecision"
)

// WithSendPolicy makes the policy service the decision of every send
// inside the sender's organization, and reads the agents garam holds
// through held: inside, to tell a recipient that names no agent from
// one the service can decide, and across the boundary, to read whether
// the recipient's contact is public (ADR-0321). Without them a send is
// answered as unavailable rather than admitted: nothing else decides
// one.
func (s *Server) WithSendPolicy(decisions policydecision.Service, held AgentReader) *Server {
	s.decisions = decisions
	s.held = held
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
//   - inside the sender's organization, a recipient that names no agent
//     garam holds is admitted unasked and stored as a routing failure
//     (ADR-0013), and every other recipient is the policy service's
//     decision;
//   - across the boundary, a recipient is admitted where it is an agent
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
func (s *Server) authorizeSend(ctx context.Context, sender, recipient grn.GRN, fence *message.Fence) (bool, error) {
	if err := sender.Validate(); err != nil {
		return false, err
	}
	if err := recipient.Validate(); err != nil {
		return false, err
	}
	if sender.Organization != recipient.Organization {
		return s.publicContact(ctx, recipient)
	}
	held, err := s.heldAgent(ctx, recipient)
	if err != nil {
		return false, err
	}
	if held == nil {
		return true, nil
	}
	allowed, err := s.decide(ctx, sender, recipient)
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

// publicContact reports whether recipient names an agent garam holds
// whose contact its organization made public. An agent that is not
// there and one whose contact is private answer alike.
func (s *Server) publicContact(ctx context.Context, recipient grn.GRN) (bool, error) {
	held, err := s.heldAgent(ctx, recipient)
	if err != nil || held == nil {
		return false, err
	}
	return held.ContactPublic, nil
}

// heldAgent answers the agent recipient names, or nil where garam holds
// none. A recipient of another type names none, whatever its id.
func (s *Server) heldAgent(ctx context.Context, recipient grn.GRN) (*agent.Agent, error) {
	if recipient.ServiceType != agent.ServiceType {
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
func (s *Server) decide(ctx context.Context, sender, recipient grn.GRN) (bool, error) {
	return s.allows(ctx, sender, message.ActionSend, recipient)
}

// allows asks the policy service whether subject may take action on
// resource.
func (s *Server) allows(ctx context.Context, subject grn.GRN, action string, resource grn.GRN) (bool, error) {
	if s.decisions == nil {
		return false, errNoSendPolicy
	}
	d, err := s.decisions.Evaluate(ctx, policydecision.Question{Subject: subject, Action: action, Resource: resource})
	if err != nil {
		// Whatever the service's status, a decision it did not make is
		// unavailable, never a permission denial the caller could read
		// as the policy's answer.
		return false, errorx.Wrap(err, "policy service", errorx.KindUnavailable)
	}
	return d.Allowed, nil
}
