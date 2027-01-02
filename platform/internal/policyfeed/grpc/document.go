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
// what it is for, a share by its page, principal and role, one of the
// page alone apart from it, a page's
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
		case policyfeed.DocumentShare, policyfeed.DocumentPage:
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
		source, err := sharePermit(a.Kind, a.Principal, a.Doc, held)
		if err != nil {
			return err
		}
		err = s.writeBody(ctx, orgGRN, sharePolicy(a.Kind, doc, a.Doc, a.Principal, held),
			"document "+a.Kind+" "+string(held), &policyv1.PolicyBody{
				Body: &policyv1.PolicyBody_Permit{Permit: source},
			})
		if err != nil {
			return err
		}
	}
	for _, role := range documentRoles {
		if role == held {
			continue
		}
		if err := s.removePolicy(ctx, orgGRN, sharePolicy(a.Kind, doc, a.Doc, a.Principal, role)); err != nil {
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
	narrowed := grn.New(doc.Organization, "policy", docPolicyID("narrowed", "", a.Doc)).String()
	// What this forbid was written under while its text let no author
	// through. An identifier keeps its text for as long as it is held, so
	// the new one is there before the old one goes.
	listed := grn.New(doc.Organization, "policy", docPolicyID("listed", "", a.Doc)).String()
	home := grn.New(doc.Organization, "policy", docPolicyID("home", "", a.Doc)).String()
	if a.Listed {
		source := listedForbid(doc, a.Doc)
		err = s.writeBody(ctx, orgGRN, narrowed, "document listed only", &policyv1.PolicyBody{
			Body: &policyv1.PolicyBody_Guardrail{Guardrail: source},
		})
	} else {
		err = s.removePolicy(ctx, orgGRN, narrowed)
	}
	if err != nil {
		return err
	}
	if err := s.removePolicy(ctx, orgGRN, listed); err != nil {
		return err
	}
	if a.Bot == "" {
		return s.removePolicy(ctx, orgGRN, home)
	}
	// The home is held by the bot, and by the member who registered it
	// where one did. Neither changes for as long as the page is there.
	return s.writeBody(ctx, orgGRN, home, "document bot home", &policyv1.PolicyBody{
		Body: &policyv1.PolicyBody_Guardrail{Guardrail: homeForbid(a.Doc, a.Bot, a.Owner)},
	})
}

// homeForbid is the one forbid of a bot's home: every action on the page
// and what is under it, unless the principal is the bot or, where a
// member registered it, that member.
func homeForbid(doc, bot, owner string) string {
	except := fmt.Sprintf("principal == Iam::Bot::%q", bot)
	if owner != "" {
		except += fmt.Sprintf(" || principal == Iam::User::%q", owner)
	}
	return fmt.Sprintf(
		"forbid (principal, action, resource in Iam::Document::%q)\n  unless { %s };", doc, except)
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
	author := grn.New(orgGRN.Identifier, "policy", docPolicyID("author", "", orgGRN.String())).String()
	if held != "" {
		err = s.writeBody(ctx, orgGRN, author, "document author",
			&policyv1.PolicyBody{Body: &policyv1.PolicyBody_Permit{Permit: authorPermit(a.Org)}})
	} else {
		err = s.removePolicy(ctx, orgGRN, author)
	}
	if err != nil {
		return err
	}
	if held != "" {
		source := fmt.Sprintf(
			"permit (principal is Iam::User in Iam::OrgMembers::%q, action in [%s], resource in Iam::Org::%q);",
			a.Org, actionList(held), a.Org)
		err = s.writeBody(ctx, orgGRN, defaultPolicy(orgGRN, held), "document default "+string(held),
			&policyv1.PolicyBody{Body: &policyv1.PolicyBody_Permit{Permit: source}})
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

// authorPermit is the one permit of an organization's members on what
// they wrote: to read it, comment on it and write it, while it names them
// its author, and not what is under it (ADR-0507 decision 23).
func authorPermit(org string) string {
	return fmt.Sprintf("permit (principal is Iam::User in Iam::OrgMembers::%q, action in [%s], resource is Iam::Document in Iam::Org::%q)\n"+
		"  when { %s }\n  unless { %s };", org, actionList(cowork.RoleEdit), org, wroteIt, askedWhole)
}

// wroteIt is that the principal is the asked page's author. A page with
// none answers false rather than failing.
const wroteIt = "resource has author && principal == resource.author"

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

// askedWhole is a question about a page with what is under it
// (policydecision.WholePage), which a share of the page alone does not
// answer.
const askedWhole = "context has reach"

// sharePermit is the permit of a share: the principal, one user or bot
// or the members of one team, may take the role's actions on the page
// and the pages below it, or, for a share of the page alone, on it.
func sharePermit(kind, principal, doc string, role cowork.Role) (string, error) {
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
	if kind == policyfeed.DocumentPage {
		return fmt.Sprintf("permit (%s, action in [%s], resource == Iam::Document::%q)\n  unless { %s };",
			who, actionList(role), doc, askedWhole), nil
	}
	return fmt.Sprintf("permit (%s, action in [%s], resource in Iam::Document::%q);",
		who, actionList(role), doc), nil
}

// actionList is the actions a role carries, as the Cedar list a permit
// names.
func actionList(role cowork.Role) string {
	return actionNames(role.Actions())
}

func actionNames(actions []cowork.Action) string {
	var names []string
	for _, a := range actions {
		names = append(names, fmt.Sprintf("Iam::Action::%q", string(a)))
	}
	return strings.Join(names, ", ")
}

// listedForbid is the one forbid of a page shared only to those listed:
// every action on the page and what is under it, unless the principal is
// in the page's listing of a role that carries the action. A principal
// who is not listed is refused all of them, and one who is holds no more
// than the highest role the list gives them, whatever permit reaches the
// page: a share of a page above or under it, the default role, a role on
// the organization, or a permit the organization wrote (ADR-0373
// decision 2). A page under it with a scope of its own is not under it
// for the service (ADR-0507 decision 3). Who wrote a page that follows
// it passes on that page alone, and never to manage it: the author named
// is the asked page's own. Whom the page alone is shared with is in
// listings of their own, which pass on the page itself and on nothing
// under it, nor where it is asked about with that (garam ADR-0377). The
// role is told by the listing and not by the policy, so its text never
// changes.
func listedForbid(doc grn.GRN, docGRN string) string {
	all := cowork.RoleManage.Actions()
	var passes []string
	pass := func(role cowork.Role, in string) {
		held := fmt.Sprintf("principal in Iam::Listing::%q", grn.New(doc.Organization, "listing", in).String())
		if beyond := actionNames(all[len(role.Actions()):]); beyond != "" {
			held = fmt.Sprintf("(%s && !(action in [%s]))", held, beyond)
		}
		passes = append(passes, held)
	}
	for _, role := range cowork.Roles {
		pass(role, doc.Identifier+"-"+string(role))
	}
	whole := passes
	passes = nil
	for _, role := range pageRoles {
		pass(role, doc.Identifier+"-page-"+string(role))
	}
	passes = append(whole, fmt.Sprintf("(resource == Iam::Document::%q && !(%s) && (%s))", docGRN, askedWhole, strings.Join(passes, " || ")))
	author := fmt.Sprintf("(%s && !(action in [%s]) && !(%s))",
		wroteIt, actionNames(all[len(cowork.RoleEdit.Actions()):]), askedWhole)
	passes = append([]string{author}, passes...)
	return fmt.Sprintf("forbid (principal, action, resource in Iam::Document::%q)\n  unless { %s };",
		docGRN, strings.Join(passes, "\n    || "))
}

// pageRoles are the roles a share of a page alone holds.
var pageRoles = []cowork.Role{cowork.RoleView, cowork.RoleComment, cowork.RoleEdit}

func sharePolicy(kind string, doc grn.GRN, docGRN, principal string, role cowork.Role) string {
	return grn.New(doc.Organization, "policy", docPolicyID(kind, string(role), docGRN, principal)).String()
}

func defaultPolicy(orgGRN grn.GRN, role cowork.Role) string {
	return grn.New(orgGRN.Identifier, "policy", docPolicyID("default", string(role), orgGRN.String())).String()
}

// SharePrefix begins the identifier of every policy that is a page's
// share, and of no other: the policy service takes it from the platform
// alone.
const SharePrefix = "doc-"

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
	id := SharePrefix + kind + "-"
	if role != "" {
		id += role + "-"
	}
	return id + hex.EncodeToString(h.Sum(nil)[:16])
}

// writeBody creates the policy and activates it. A policy already
// created is not a fault: each identifier has one text for as long as it
// is held, as the service takes no new version of a policy with no
// writer, so a write sent again activates what is there.
func (s *Sender) writeBody(
	ctx context.Context, orgGRN grn.GRN, policy, name string, body *policyv1.PolicyBody,
) error {
	err := s.call(ctx, func(ctx context.Context) error {
		_, err := s.client.CreatePolicy(ctx, &policyv1.CreatePolicyRequest{
			Org: orgGRN.String(), Policy: policy, Name: name, Body: body,
		})
		return err
	})
	if err != nil && status.Code(err) != codes.AlreadyExists {
		return wrapCall(err, "CreatePolicy")
	}
	err = s.call(ctx, func(ctx context.Context) error {
		_, err := s.client.ActivatePolicy(ctx,
			&policyv1.ActivatePolicyRequest{Org: orgGRN.String(), Policy: policy})
		return err
	})
	return wrapCall(err, "ActivatePolicy")
}
