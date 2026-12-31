package app

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The principal types an action names for an installation to be
// granted it (ADR-0192 decision 6): the installation, which an app
// key's token is decided as, and the instance, which sits in it.
const (
	installationEntity = "Iam::Installation"
	instanceEntity     = "Iam::Instance"
)

// ErrUnrequestable refuses an action no installation may be granted.
// On a record already written the fault is garam's and not the
// installer's; registering wraps it as invalid argument.
var ErrUnrequestable = errorx.New(errorx.KindInternal, "the app requests an action no installation may be granted")

// Floor is the actions no app may request (ADR-0192 decision 6, as
// ADR-0193 holds and extends it): those that grant, delegate or change
// membership, roles, invitations, policies, a principal or its
// credentials, or the organization itself. Who may hold one is the
// schema's to say; that no app requests one is held here. A name no
// manifest declares yet stands for the action that will.
var Floor = []string{
	"iam:org.update", "iam:org.delete", "iam:org.invite",
	"iam:org.edit", "iam:org.invitation-manage",
	"iam:org.member-role", "iam:org.member-suspend", "iam:org.member-remove",
	"iam:group.create", "iam:group.update", "iam:group.delete",
	"iam:group.member-add", "iam:group.member-remove", "iam:group.grant",
	"iam:project.create", "iam:project.update", "iam:project.delete",
	"iam:project.member-add", "iam:project.member-remove", "iam:project.grant",
	"iam:policy.create", "iam:policy.update", "iam:policy.attach", "iam:policy.link",
	"iam:policy.detach", "iam:policy.delete", "iam:permit.write",
	"iam:operator.register", "iam:operator.update", "iam:operator.delete",
	"iam:operator.reissue", "iam:operator.delegate",
	"iam:bot.create", "iam:bot.recover", "iam:bot.replace",
	"iam:bot.activate",
	"iam:app.create", "iam:app.update", "iam:app.delete",
	"iam:installation.create", "iam:installation.update", "iam:installation.delete",
	"iam:instance.register", "iam:instance.update", "iam:instance.reissue",
	"iam:instance.delete",
	"iam:bot.host", "iam:bot.place",
	"iam:connection.manage", "iam:trust-policy.manage", "iam:plugin.manage",
}

// Requestable refuses an action an installation may not be granted:
// one of the Floor, one declared does not hold, or one it holds
// without both the installation and the instance among its
// principals. declared is what the manifests declare, grn.Actions().
func Requestable(action string, declared []grn.ActionInfo) error {
	if slices.Contains(Floor, action) {
		return errorx.Wrap(ErrUnrequestable, action+" is of the floor no app may request", errorx.KindInternal)
	}
	for _, a := range declared {
		if a.Name != action {
			continue
		}
		if slices.Contains(a.Principals, installationEntity) && slices.Contains(a.Principals, instanceEntity) {
			return nil
		}
		return errorx.Wrap(ErrUnrequestable, action+" does not apply to an installation and its instances",
			errorx.KindInternal)
	}
	return errorx.Wrap(ErrUnrequestable, action+" is declared by no manifest", errorx.KindInternal)
}

// Requestable refuses the app when any action it requests is not
// requestable among declared.
func (a *App) Requestable(declared []grn.ActionInfo) error {
	for _, action := range a.RequestedActions {
		if err := Requestable(action, declared); err != nil {
			return err
		}
	}
	return nil
}

// Grant is one `permit` an install writes: its policy identifier, the
// name it is listed under and its Cedar text.
type Grant struct {
	ID   string
	Name string
	Text string
}

// GrantPrefix opens the identifier of every policy an install writes,
// which an install's purge is limited to.
const GrantPrefix = "install-"

// Grants are the `permit`s of the actions the installation's owner
// accepted (ADR-0192 decision 4): one per action and per entity of the
// scope, its principal `in` the installation and its resource in the
// organization or in the project. `in` and not `==`: an instance's
// token is decided with the instance, whose parent is its
// installation, so each instance holds what the installation does
// (decision 6). Each identifier is the installation's incarnation, the
// action's digest and the scope's place, so one action's grants are
// withdrawn alone and a reinstall names others. declared is as
// Requestable reads it.
func (i *Installation) Grants(a *App, declared []grn.ActionInfo) ([]Grant, error) {
	if a.GRN != i.App {
		return nil, errorx.New(errorx.KindInternal, "app: grants of "+a.GRN.String()+" for an installation of "+i.App.String())
	}
	scopes := []string{entityOf("Iam::Org", i.Organization)}
	if !i.Scope.IsOrganization() {
		scopes = scopes[:0]
		for _, p := range i.Scope.Projects() {
			scopes = append(scopes, entityOf("Iam::Project", p))
		}
	}
	grants := make([]Grant, 0, len(i.AcceptedActions)*len(scopes))
	for _, action := range i.AcceptedActions {
		if err := Requestable(action, declared); err != nil {
			return nil, err
		}
		cedarAction, err := cedarActionOf(action)
		if err != nil {
			return nil, err
		}
		for n, scope := range scopes {
			grants = append(grants, Grant{
				ID:   i.grantIDPrefix(action) + strconv.Itoa(n),
				Name: a.Slug + " " + action,
				Text: fmt.Sprintf("permit (principal in %s, action == %s, resource in %s);",
					entityOf(installationEntity, i.GRN), cedarAction, scope),
			})
		}
	}
	return grants, nil
}

// actionDigestBytes keeps a grant's identifier within the 64
// characters a policy's identifier may be.
const actionDigestBytes = 6

// grantIDPrefix opens the identifier of every grant of action.
func (i *Installation) grantIDPrefix(action string) string {
	sum := sha256.Sum256([]byte(action))
	return GrantPrefix + i.Incarnation + "-" + hex.EncodeToString(sum[:actionDigestBytes]) + "-"
}

// ErrAcceptStale refuses an acceptance of a set that is not the app's
// approved one, so an owner accepts nothing it did not see.
var ErrAcceptStale = errorx.New(errorx.KindFailedPrecondition,
	"the actions named are not the app's approved requested actions")

// Accept records that the owner accepts actions, which must be the
// approved requested set of a.
func (i *Installation) Accept(a *App, actions []string) error {
	if a.GRN != i.App || !sameSet(actions, a.RequestedActions) {
		return ErrAcceptStale
	}
	i.AcceptedActions = slices.Clone(a.RequestedActions)
	return nil
}

// BotHostGrantID is the identifier of the installation's grant of bot
// hosting, which a withdrawal deletes whatever its app now asks.
func (i *Installation) BotHostGrantID() string {
	return GrantPrefix + i.Incarnation + "-bot-host"
}

// ErrBotHostingNotRequested refuses bot hosting for an installation
// whose app does not ask to host bots.
var ErrBotHostingNotRequested = errorx.New(errorx.KindInvalidArgument, "the app does not ask to host bots")

// BotHostGrant is the `permit` of iam:bot.host on the installation
// itself that its owner's grant of bot hosting writes (ADR-0192
// decision 10). Its identifier is under GrantPrefix and names the
// incarnation, so a reinstall's purge and an uninstall's take it, and
// it names the installation alone, so no instance holds it of its own.
// A refusal is ErrBotHostingNotRequested.
func (i *Installation) BotHostGrant(a *App) (Grant, error) {
	if a.GRN != i.App {
		return Grant{}, errorx.New(errorx.KindInternal, "app: bot hosting of "+a.GRN.String()+" for an installation of "+i.App.String())
	}
	if !a.RequestsBotHosting {
		return Grant{}, ErrBotHostingNotRequested
	}
	installation := entityOf(installationEntity, i.GRN)
	return Grant{
		ID:   i.BotHostGrantID(),
		Name: a.Slug + " iam:bot.host",
		Text: fmt.Sprintf("permit (principal == %s, action == Iam::Action::%q, resource == %s);",
			installation, "bot.host", installation),
	}, nil
}

// entityOf is the Cedar literal of the entity of typ named g.
func entityOf(typ string, g grn.GRN) string {
	return typ + "::" + strconv.Quote(g.String())
}

// cedarActionOf is the Cedar literal of a wire-form action,
// `iam:org.read` being `Iam::Action::"org.read"`: its namespace is the
// one every type of its service is declared under.
func cedarActionOf(action string) (string, error) {
	service, id, ok := strings.Cut(action, ":")
	if !ok {
		return "", errorx.New(errorx.KindInternal, "app: action "+action+" names no service")
	}
	for _, info := range grn.Types(service) {
		namespace, _, ok := strings.Cut(info.Entity, "::")
		if ok {
			return namespace + "::Action::" + strconv.Quote(id), nil
		}
	}
	return "", errorx.New(errorx.KindInternal, "app: no namespace for "+service)
}
