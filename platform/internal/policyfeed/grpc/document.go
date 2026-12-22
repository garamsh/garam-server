package grpc

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	policyv1 "github.com/garamsh/garam-server/lib/policy-sdk-go/gen/garam/policy/v1"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// SendDocumentAccess writes the permits and forbids each access names
// and removes the ones it does not (ADR-0373). Every policy is named by
// what it is for, a share by its page, principal and role, a page's
// listing and a bot's home by the page, and an organization's default
// by the organization and role, so one removed is found by its name and
// needs no record of what was written before, and one written or
// removed again is no fault, as SendLinks's. No writer is named: the
// service takes the caller `platform` alone to write under the prefix
// `doc-`.
func (s *Sender) SendDocumentAccess(ctx context.Context, access []policyfeed.DocumentAccess) ([]policyfeed.DocumentAccessRefusal, error) {
	var refused []policyfeed.DocumentAccessRefusal
	for _, a := range access {
		var err error
		switch a.Kind {
		case policyfeed.DocumentShare:
			err = s.sendDocumentShare(ctx, a)
		case policyfeed.DocumentRestrict:
			err = s.sendDocumentRestrict(ctx, a)
		case policyfeed.DocumentDefault:
			err = s.sendDocumentDefault(ctx, a)
		default:
			err = errorx.New(errorx.KindInternal, "document access names no kind")
		}
		switch {
		case err == nil:
		case permanent(err):
			refused = append(refused, policyfeed.DocumentAccessRefusal{
				Access: a, Code: status.Code(err).String(), Reason: err.Error(),
			})
		default:
			return nil, err
		}
	}
	return refused, nil
}

// documentRoles are the roles a share holds, in the order they are
// written and removed.
var documentRoles = cowork.Roles

func (s *Sender) sendDocumentShare(ctx context.Context, a policyfeed.DocumentAccess) error {
	doc, err := grn.Parse(a.Doc)
	if err != nil {
		return errorx.Wrap(err, "document share page", errorx.KindInternal)
	}
	orgGRN := grn.Org(doc.Organization)
	held, err := heldRole(a.Role, cowork.Roles)
	if err != nil {
		return err
	}
	if held != "" {
		source, err := sharePermit(a.Principal, a.Doc, held)
		if err != nil {
			return err
		}
		err = s.writeBody(ctx, orgGRN, sharePolicy(doc, a.Doc, a.Principal, held),
			"document share "+string(held), &policyv1.PolicyBody{
				Body: &policyv1.PolicyBody_Permit{Permit: source},
			}, false)
		if err != nil {
			return err
		}
	}
	for _, role := range documentRoles {
		if role == held {
			continue
		}
		if err := s.removePolicy(ctx, orgGRN, sharePolicy(doc, a.Doc, a.Principal, role)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Sender) sendDocumentRestrict(ctx context.Context, a policyfeed.DocumentAccess) error {
	doc, err := grn.Parse(a.Doc)
	if err != nil {
		return errorx.Wrap(err, "document restriction page", errorx.KindInternal)
	}
	orgGRN := grn.Org(doc.Organization)
	listed := grn.New(doc.Organization, "policy", docPolicyID("listed", "", a.Doc)).String()
	home := grn.New(doc.Organization, "policy", docPolicyID("home", "", a.Doc)).String()
	if a.Listed {
		source := fmt.Sprintf(
			"forbid (principal, action, resource in Iam::Document::%q)\n  unless { principal in Iam::Listing::%q };",
			a.Doc, listingOf(doc))
		err = s.writeBody(ctx, orgGRN, listed, "document listed only", &policyv1.PolicyBody{
			Body: &policyv1.PolicyBody_Guardrail{Guardrail: source},
		}, false)
	} else {
		err = s.removePolicy(ctx, orgGRN, listed)
	}
	if err != nil {
		return err
	}
	if a.Bot == "" {
		return s.removePolicy(ctx, orgGRN, home)
	}
	// The home is held by the bot, and by the member who registered it
	// where one did. The text names both, so it is written again as a
	// new version where either changed.
	except := fmt.Sprintf("principal == Iam::Bot::%q", a.Bot)
	if a.Owner != "" {
		except += fmt.Sprintf(" || principal == Iam::User::%q", a.Owner)
	}
	source := fmt.Sprintf(
		"forbid (principal, action, resource in Iam::Document::%q)\n  unless { %s };", a.Doc, except)
	return s.writeBody(ctx, orgGRN, home, "document bot home", &policyv1.PolicyBody{
		Body: &policyv1.PolicyBody_Guardrail{Guardrail: source},
	}, true)
}

// defaultRoles are the roles an organization may give its members.
var defaultRoles = cowork.DefaultRoles

func (s *Sender) sendDocumentDefault(ctx context.Context, a policyfeed.DocumentAccess) error {
	orgGRN, err := grn.Parse(a.Org)
	if err != nil {
		return errorx.Wrap(err, "document default organization", errorx.KindInternal)
	}
	held, err := heldRole(a.Role, defaultRoles)
	if err != nil {
		return err
	}
	if held != "" {
		source := fmt.Sprintf(
			"permit (principal is Iam::User in Iam::OrgMembers::%q, action in [%s], resource in Iam::Org::%q)\n  unless { resource in Iam::OrgMembers::%q };",
			a.Org, actionList(held), a.Org, a.Org)
		err = s.writeBody(ctx, orgGRN, defaultPolicy(orgGRN, held), "document default "+string(held),
			&policyv1.PolicyBody{Body: &policyv1.PolicyBody_Permit{Permit: source}}, true)
		if err != nil {
			return err
		}
	}
	for _, role := range defaultRoles {
		if role == held {
			continue
		}
		if err := s.removePolicy(ctx, orgGRN, defaultPolicy(orgGRN, role)); err != nil {
			return err
		}
	}
	return nil
}

// heldRole reads the role a share or a default names, empty where it
// names none, which is the removal.
func heldRole(role string, allowed []cowork.Role) (cowork.Role, error) {
	if role == "" {
		return "", nil
	}
	for _, r := range allowed {
		if string(r) == role {
			return r, nil
		}
	}
	return "", errorx.New(errorx.KindInternal, "document access role is none of the roles it may hold")
}

// sharePermit is the permit of a share: the principal, one user or bot
// or the members of one team, may take the role's actions on the page
// and the pages below it.
func sharePermit(principal, doc string, role cowork.Role) (string, error) {
	g, err := grn.Parse(principal)
	if err != nil {
		return "", errorx.Wrap(err, "document share principal", errorx.KindInternal)
	}
	var who string
	switch g.ServiceType {
	case "user":
		who = fmt.Sprintf("principal == Iam::User::%q", principal)
	case "bot":
		who = fmt.Sprintf("principal == Iam::Bot::%q", principal)
	case "group":
		who = fmt.Sprintf("principal in Iam::Team::%q", principal)
	default:
		return "", errorx.New(errorx.KindInternal, "document share principal is no user, bot or team")
	}
	return fmt.Sprintf("permit (%s, action in [%s], resource in Iam::Document::%q);",
		who, actionList(role), doc), nil
}

// actionList is the actions a role carries, as the Cedar list a permit
// names.
func actionList(role cowork.Role) string {
	var names []string
	for _, a := range role.Actions() {
		names = append(names, fmt.Sprintf("Iam::Action::%q", string(a)))
	}
	return strings.Join(names, ", ")
}

// listingOf is the entity ID of the listing of a page's principals.
func listingOf(doc grn.GRN) string {
	return grn.New(doc.Organization, "listing", doc.Identifier).String()
}

func sharePolicy(doc grn.GRN, docGRN, principal string, role cowork.Role) string {
	return grn.New(doc.Organization, "policy", docPolicyID("share", string(role), docGRN, principal)).String()
}

func defaultPolicy(orgGRN grn.GRN, role cowork.Role) string {
	return grn.New(orgGRN.Identifier, "policy", docPolicyID("default", string(role), orgGRN.String())).String()
}

// docPolicyID is `doc-<kind>[-<role>]-<hex>`, where <hex> is the first
// 16 bytes of the SHA-256 of the fields, each written as its length in
// 8 bytes, big-endian, and then its bytes, so no two sets of fields
// share an input. The prefix reserves the identifier to the platform.
func docPolicyID(kind, role string, fields ...string) string {
	h := sha256.New()
	for _, field := range fields {
		var length [8]byte
		binary.BigEndian.PutUint64(length[:], uint64(len(field)))
		h.Write(length[:])
		h.Write([]byte(field))
	}
	id := "doc-" + kind + "-"
	if role != "" {
		id += role + "-"
	}
	return id + hex.EncodeToString(h.Sum(nil)[:16])
}

// writeBody creates the policy and activates it. A policy already
// created is not a fault, so a write sent again activates what is
// there; where its text may differ from what is there, replace appends
// the text as a version first.
func (s *Sender) writeBody(
	ctx context.Context, orgGRN grn.GRN, policy, name string, body *policyv1.PolicyBody, replace bool,
) error {
	err := s.call(ctx, func(ctx context.Context) error {
		_, err := s.client.CreatePolicy(ctx, &policyv1.CreatePolicyRequest{
			Org: orgGRN.String(), Policy: policy, Name: name, Body: body,
		})
		return err
	})
	switch {
	case err == nil:
	case status.Code(err) == codes.AlreadyExists && replace:
		err = s.call(ctx, func(ctx context.Context) error {
			_, err := s.client.AppendPolicyVersion(ctx, &policyv1.AppendPolicyVersionRequest{
				Org: orgGRN.String(), Policy: policy, Body: body,
			})
			return err
		})
		if err != nil {
			return wrapCall(err, "AppendPolicyVersion")
		}
	case status.Code(err) != codes.AlreadyExists:
		return wrapCall(err, "CreatePolicy")
	}
	err = s.call(ctx, func(ctx context.Context) error {
		_, err := s.client.ActivatePolicy(ctx,
			&policyv1.ActivatePolicyRequest{Org: orgGRN.String(), Policy: policy})
		return err
	})
	return wrapCall(err, "ActivatePolicy")
}
