package app

import (
	"context"
	"slices"

	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// DeploymentActor is who a purge a server command makes is recorded as.
var DeploymentActor = grn.NewIn(grn.RootOwner, "iam", "user", "server-command")

// BotTokens revokes the bot tokens an installation's instances hold,
// which a withdrawal of bot hosting does.
type BotTokens interface {
	RevokeInstallationBotTokens(ctx context.Context, installation grn.GRN) error
}

// Lifecycle takes away what an app's change or deletion ends, in every
// organization. A route and a server command run the same one.
type Lifecycle struct {
	Store     Store
	Policies  policyrelay.Service
	BotTokens BotTokens
	// ChangeNumber answers the number of the row of org that the
	// change under ctx has recorded, empty for none, which the
	// policies written and purged in org under it name. Unset names
	// none.
	ChangeNumber func(ctx context.Context, org grn.GRN) (string, error)
	// DrawNumber is ChangeNumber for what is purged before its row is
	// written: it may answer the number the row will have. Unset, it
	// is ChangeNumber.
	DrawNumber func(ctx context.Context, org grn.GRN) (string, error)
	// Unfinished records an uninstall that stopped after it took
	// policies away, so that the number they name has its row.
	Unfinished func(ctx context.Context, installation *Installation)
}

// change is what ChangeNumber answers.
func (l Lifecycle) change(ctx context.Context, org grn.GRN) (string, error) {
	if l.ChangeNumber == nil {
		return "", nil
	}
	return l.ChangeNumber(ctx, org)
}

// purge purges as part of the change ctx is recording.
func (l Lifecycle) purge(ctx context.Context, p policyrelay.Purge) ([]string, error) {
	change, err := l.change(ctx, p.Org)
	if err != nil {
		return nil, err
	}
	p.Change = change
	return l.Policies.Purge(ctx, p)
}

// Ending is why an installation ends.
type Ending string

// The endings of an installation. All but the first are its app owner's
// doing. EndedAppOwnerDeleted is told as EndedAppDeleted until the owner
// is gone.
const (
	EndedByItsOrganization Ending = ""
	EndedAppDeleted        Ending = "app_deleted"
	EndedAppUnpublished    Ending = "app_unpublished"
	EndedAppOwnerDeleted   Ending = "app_owner_deleted"
)

// Removed is an installation Lifecycle deleted, with its instances.
type Removed struct {
	Installation grn.GRN
	Instances    []grn.GRN
}

// Uninstall takes away, for actor, every policy naming the
// installation or one of its instances, whoever wrote it (ADR-0192
// decision 4), then deletes the installation with its instances, then
// purges again, for a policy written or an instance created between
// the two, and answers the instances it removed. A failure of the
// first purge leaves the installation standing, so the uninstall can
// be asked again.
func (l Lifecycle) Uninstall(ctx context.Context, actor grn.GRN, installation *Installation) ([]grn.GRN, error) {
	return l.end(ctx, actor, installation, EndedByItsOrganization)
}

func (l Lifecycle) end(ctx context.Context, actor grn.GRN, installation *Installation, why Ending) ([]grn.GRN, error) {
	held, err := l.Store.ListInstances(ctx, installation.GRN)
	if err != nil {
		return nil, err
	}
	entities := []grn.GRN{installation.GRN}
	for _, i := range held {
		entities = append(entities, i.GRN)
	}
	purge := policyrelay.Purge{Actor: actor, Org: installation.Organization, Entities: entities,
		// Another organization's app ending leaves what this one wrote
		// about it. A server command is nobody who may delete a
		// guardrail, and what it ends it ends whole.
		KeepsNaming: actor == DeploymentActor || why != EndedByItsOrganization &&
			installation.App.Organization != installation.Organization.Identifier}
	// Only an organization's own uninstall writes its row by deleting
	// the installation, so only it purges under a number yet to be
	// written.
	number := l.change
	if why == EndedByItsOrganization && l.DrawNumber != nil {
		number = l.DrawNumber
	}
	if purge.Change, err = number(ctx, installation.Organization); err != nil {
		return nil, err
	}
	unfinished := func() {
		if why == EndedByItsOrganization && l.Unfinished != nil {
			l.Unfinished(ctx, installation)
		}
	}
	gone, err := l.Policies.Purge(ctx, purge)
	if err != nil {
		// A request that ended does not tell whether its purge was
		// done.
		if ctx.Err() != nil {
			unfinished()
		}
		return nil, err
	}
	removed, err := l.Store.DeleteInstallation(ctx, installation.GRN, why)
	if err != nil {
		if len(gone) > 0 {
			unfinished()
		}
		return nil, err
	}
	purge.Entities = append([]grn.GRN{installation.GRN}, removed...)
	// The installation is gone: a refusal here would take nothing back.
	purge.KeepsNaming = true
	if _, err := l.purge(ctx, purge); err != nil {
		return nil, err
	}
	return removed, nil
}

// Withdraw takes from every installation of a what its approved
// request no longer holds: the permit of each dropped action, and bot
// hosting with the bot tokens minted under it (ADR-0192 decision 4). It
// adds nothing, and running it again completes one that failed.
func (l Lifecycle) Withdraw(ctx context.Context, actor grn.GRN, a *App) error {
	installations, err := l.Store.ListAppInstallations(ctx, a.GRN)
	if err != nil {
		return err
	}
	for _, i := range installations {
		if err := l.withdrawFrom(ctx, actor, a, i); err != nil {
			return err
		}
	}
	return nil
}

func (l Lifecycle) withdrawFrom(ctx context.Context, actor grn.GRN, a *App, i *Installation) error {
	purge := policyrelay.Purge{Actor: actor, Org: i.Organization, Entities: []grn.GRN{i.GRN}}
	kept := []string{}
	for _, action := range i.AcceptedActions {
		if slices.Contains(a.RequestedActions, action) {
			kept = append(kept, action)
			continue
		}
		purge.Within = i.grantIDPrefix(action)
		if _, err := l.purge(ctx, purge); err != nil {
			return err
		}
	}
	if len(kept) != len(i.AcceptedActions) {
		if err := l.Store.SetAcceptedActions(ctx, i.GRN, kept); err != nil {
			return err
		}
	}
	if a.RequestsBotHosting {
		return nil
	}
	purge.Within = i.BotHostGrantID()
	gone, err := l.purge(ctx, purge)
	if err != nil || len(gone) == 0 || l.BotTokens == nil {
		return err
	}
	return l.BotTokens.RevokeInstallationBotTokens(ctx, i.GRN)
}

// Accept makes actions, which name the app's whole approved request,
// what the installation accepted, writes the missing `permit`s as
// actor, and answers the installation (ADR-0192 decision 4). declared
// is as [Installation.Grants] reads it. Running it again completes one
// that failed part way.
func (l Lifecycle) Accept(ctx context.Context, actor grn.GRN, installation *Installation,
	actions []string, declared []grn.ActionInfo,
) (*Installation, error) {
	// First, so a withdrawal that failed earlier is completed before
	// the record it reads is overwritten.
	if err := l.withdrawCurrent(ctx, actor, installation.App); err != nil {
		return nil, err
	}
	installation, err := l.Store.GetInstallation(ctx, installation.GRN)
	if err != nil {
		return nil, err
	}
	a, err := l.Store.GetApp(ctx, installation.App)
	if err != nil {
		return nil, err
	}
	if err := installation.Accept(a, actions); err != nil {
		return nil, err
	}
	grants, err := installation.Grants(a, declared)
	if err != nil {
		return nil, err
	}
	// Recorded before the permits are written, so a withdrawal that
	// runs meanwhile finds what to take.
	if err := l.Store.SetAcceptedActions(ctx, installation.GRN, installation.AcceptedActions); err != nil {
		return nil, err
	}
	if err := l.GrantInstallation(ctx, actor, installation, grants, true); err != nil {
		return nil, err
	}
	return installation, l.withdrawCurrent(ctx, actor, installation.App)
}

// GrantInstallation writes the grants of an installation as writer and
// then reads the installation again. An installation gone by then was
// uninstalled, or deleted with its app or organization, while the
// grants were written, and the purge of that deletion may have run
// before them: the grants are purged here and the answer is
// ErrInstallationNotFound. A deletion that commits after the read
// purges after the grants were written, so no order leaves one behind.
func (l Lifecycle) GrantInstallation(ctx context.Context, writer grn.GRN, installation *Installation, grants []Grant, repeat bool) error {
	if err := l.WriteGrants(ctx, writer, installation.Organization, grants, repeat); err != nil {
		return err
	}
	_, err := l.Store.GetInstallation(ctx, installation.GRN)
	if err == nil {
		return nil
	}
	if !errorx.IsKind(err, errorx.KindNotFound) {
		return err
	}
	purge := policyrelay.Purge{Actor: writer, Org: installation.Organization, Entities: []grn.GRN{installation.GRN},
		// The installation is gone already.
		KeepsNaming: true}
	if _, err := l.purge(ctx, purge); err != nil {
		return err
	}
	return ErrInstallationNotFound
}

// EndOrg takes away, for actor, what the deletion of an organization
// ends in every organization: each app it owns is deleted as Delete
// does, and each installation it holds of another organization's app is
// uninstalled, so the permits that other organizations wrote for them
// leave with them. It deletes no organization record; the caller does,
// once this answered. Running it again completes one that failed.
func (l Lifecycle) EndOrg(ctx context.Context, actor, orgGRN grn.GRN) ([]Removed, error) {
	apps, err := l.Store.ListApps(ctx, orgGRN)
	if err != nil {
		return nil, err
	}
	var removed []Removed
	for _, a := range apps {
		if a.GRN.Organization != orgGRN.Identifier {
			continue
		}
		gone, err := l.delete(ctx, actor, a, EndedAppOwnerDeleted)
		removed = append(removed, gone...)
		if err != nil && !errorx.IsKind(err, errorx.KindNotFound) {
			return removed, err
		}
	}
	installations, err := l.Store.ListInstallations(ctx, orgGRN)
	if err != nil {
		return removed, err
	}
	for _, i := range installations {
		instances, err := l.Uninstall(ctx, actor, i)
		if errorx.IsKind(err, errorx.KindNotFound) {
			continue
		}
		if err != nil {
			return removed, err
		}
		removed = append(removed, Removed{Installation: i.GRN, Instances: instances})
	}
	return removed, nil
}

// WriteGrants writes and activates each grant as writer. repeat
// activates one already written instead of refusing it.
func (l Lifecycle) WriteGrants(ctx context.Context, writer, orgGRN grn.GRN, grants []Grant, repeat bool) error {
	change, err := l.change(ctx, orgGRN)
	if err != nil {
		return err
	}
	for _, g := range grants {
		write := policyrelay.Write{Writer: writer, Org: orgGRN, ID: g.ID, Change: change}
		err := l.Policies.Create(ctx, write, g.Name, policyrelay.Body{Kind: policyrelay.KindPermit, Text: g.Text})
		if err != nil && (!repeat || !errorx.IsKind(err, errorx.KindAlreadyExists)) {
			return err
		}
		if err := l.Policies.Activate(ctx, write); err != nil {
			return err
		}
	}
	return nil
}

// withdrawCurrent runs Withdraw on the app's record as it now stands.
func (l Lifecycle) withdrawCurrent(ctx context.Context, actor, appGRN grn.GRN) error {
	a, err := l.Store.GetApp(ctx, appGRN)
	if err != nil {
		return err
	}
	return l.Withdraw(ctx, actor, a)
}

// Change applies change to the app and then withdraws from every
// installation what its approved request no longer holds. Running it
// again completes a withdrawal that failed.
func (l Lifecycle) Change(ctx context.Context, actor, appGRN grn.GRN, force bool,
	change func(*App) error,
) (*App, error) {
	changed, err := l.Store.ChangeApp(ctx, appGRN, force, change)
	if err != nil {
		return nil, err
	}
	return changed, l.Withdraw(ctx, actor, changed)
}

// Unpublish makes the app private and uninstalls it from every
// organization but its owner's.
func (l Lifecycle) Unpublish(ctx context.Context, actor, appGRN grn.GRN) ([]Removed, error) {
	changed, err := l.Store.ChangeApp(ctx, appGRN, true, func(held *App) error {
		held.Unpublish()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return l.uninstallWhere(ctx, actor, changed, EndedAppUnpublished, func(i *Installation) bool {
		return i.Organization.Identifier != changed.GRN.Organization
	})
}

// Delete retires a, so no install lands behind it, uninstalls it from
// every organization and then deletes its record, which takes its keys
// and every token of it.
func (l Lifecycle) Delete(ctx context.Context, actor grn.GRN, a *App) ([]Removed, error) {
	return l.delete(ctx, actor, a, EndedAppDeleted)
}

func (l Lifecycle) delete(ctx context.Context, actor grn.GRN, a *App, why Ending) ([]Removed, error) {
	a, err := l.Store.ChangeApp(ctx, a.GRN, true, (*App).Retire)
	if err != nil {
		return nil, err
	}
	removed, err := l.uninstallWhere(ctx, actor, a, why, func(*Installation) bool { return true })
	if err != nil {
		return removed, err
	}
	return removed, l.Store.DeleteApp(ctx, a.GRN)
}

func (l Lifecycle) uninstallWhere(ctx context.Context, actor grn.GRN, a *App, why Ending, takes func(*Installation) bool) ([]Removed, error) {
	installations, err := l.Store.ListAppInstallations(ctx, a.GRN)
	if err != nil {
		return nil, err
	}
	var removed []Removed
	for _, i := range installations {
		if !takes(i) {
			continue
		}
		instances, err := l.end(ctx, actor, i, why)
		if err != nil {
			return removed, err
		}
		removed = append(removed, Removed{Installation: i.GRN, Instances: instances})
	}
	return removed, nil
}
