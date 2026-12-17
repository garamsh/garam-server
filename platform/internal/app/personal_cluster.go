package app

import (
	"slices"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ErrPersonalAppAsksActions refuses a person installing an app that
// requests actions: installing writes a `permit` for each, the policy
// service holds only organizations' entities, and a person's own
// installation is decided by the person (ADR-0254 decision 2).
var ErrPersonalAppAsksActions = errorx.New(errorx.KindFailedPrecondition,
	"app: the app requests actions an organization's policy decides, so a person cannot install it")

// Owner is the organization or the person that owns the installation.
func (i *Installation) Owner() grn.GRN {
	if i.User != (grn.GRN{}) {
		return i.User
	}
	return i.Organization
}

// OwnerSegment is the segment every GRN beneath the installation
// carries in place of an organization: the organization's identifier,
// or `user-<id>` for a person.
func (i *Installation) OwnerSegment() (string, error) {
	return grn.OwnerSegment(i.Owner().String())
}

// InstallableByPerson reports whether a person may install the app:
// any may install a public one, and none a private one or a retiring
// one. A person is no organization, so no app is their own.
func (a *App) InstallableByPerson() bool {
	return !a.Retiring && a.Visibility == VisibilityPublic
}

// NewPersonalInstallation installs a for the person user, whole, as a
// person has no projects to narrow it by. An app the person may not
// install is ErrAppNotFound, as one they may not see is; one that asks
// for actions is ErrPersonalAppAsksActions.
func NewPersonalInstallation(user grn.GRN, a *App) (*Installation, error) {
	if !a.InstallableByPerson() {
		return nil, ErrAppNotFound
	}
	if a.AutomaticInstall {
		return nil, ErrAutomaticInstallation
	}
	if len(a.RequestedActions) > 0 {
		return nil, ErrPersonalAppAsksActions
	}
	segment, err := grn.OwnerSegment(user.String())
	if err != nil {
		return nil, errorx.Wrap(err, "installation: owner", errorx.KindInvalidArgument)
	}
	g := grn.New(segment, InstallationType, a.Slug)
	if err := g.Validate(); err != nil {
		return nil, errorx.Wrap(err, "installation: slug", errorx.KindInvalidArgument)
	}
	return &Installation{GRN: g, User: user, App: a.GRN,
		AcceptedActions: slices.Clone(a.RequestedActions),
		CreatedBy:       user, CreatedAt: time.Now().UTC()}, nil
}

// PersonalInstallationGRN names the installation of the app under slug
// that the person user holds. A service derives it from the person with
// no lookup.
func PersonalInstallationGRN(user grn.GRN, slug string) (grn.GRN, error) {
	segment, err := grn.OwnerSegment(user.String())
	if err != nil {
		return grn.GRN{}, errorx.Wrap(err, "installation: owner", errorx.KindInvalidArgument)
	}
	g := grn.New(segment, InstallationType, slug)
	if err := g.Validate(); err != nil {
		return grn.GRN{}, errorx.Wrap(err, "installation: slug", errorx.KindInvalidArgument)
	}
	return g, nil
}

// PersonalInstanceGRN names the instance of the person user under
// identifier, the form NewInstance mints for a person's installation.
func PersonalInstanceGRN(user grn.GRN, identifier string) (grn.GRN, error) {
	segment, err := grn.OwnerSegment(user.String())
	if err != nil {
		return grn.GRN{}, errorx.Wrap(err, "instance: owner", errorx.KindInvalidArgument)
	}
	g := grn.New(segment, InstanceType, identifier)
	if err := g.Validate(); err != nil {
		return grn.GRN{}, errorx.Wrap(err, "instance: identifier", errorx.KindInvalidArgument)
	}
	return g, nil
}
