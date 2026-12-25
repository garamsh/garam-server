package app

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/grn"
)

// Store persists the apps garam knows, the installations of them in
// each organization and the instances of each installation.
type Store interface {
	// GetApp answers the app under g, or ErrAppNotFound.
	GetApp(ctx context.Context, g grn.GRN) (*App, error)
	// ListApps returns the apps orgGRN may see, its own and every
	// public one, ordered by GRN.
	ListApps(ctx context.Context, orgGRN grn.GRN) ([]*App, error)
	// CreateApp records the app and answers it as stored, or
	// ErrSlugTaken where any app has held its slug.
	CreateApp(ctx context.Context, a *App) (*App, error)
	// ChangeApp applies change to the app under g while its row is held
	// and stores what it left, or answers ErrAppNotFound. A change that
	// makes a public app private is ErrInstalledElsewhere while another
	// organization holds an installation, unless force is set.
	ChangeApp(ctx context.Context, g grn.GRN, force bool, change func(*App) error) (*App, error)
	// DeleteApp removes the app with its installations, keys and every
	// token of them, or answers ErrAppNotFound.
	DeleteApp(ctx context.Context, g grn.GRN) error
	// ListAppInstallations returns every organization's installation of
	// the app, ordered by GRN.
	ListAppInstallations(ctx context.Context, g grn.GRN) ([]*Installation, error)
	// SetAcceptedActions replaces what the installation's owner
	// accepted, or answers ErrInstallationNotFound.
	SetAcceptedActions(ctx context.Context, installation grn.GRN, actions []string) error
	// AddAppKey gives the app a key, or answers ErrAppKeyHeld,
	// ErrTooManyAppKeys or ErrAppNotFound.
	AddAppKey(ctx context.Context, g grn.GRN, key PublicKey) (AppKey, error)
	// ListAppKeys returns the app's keys, oldest first.
	ListAppKeys(ctx context.Context, g grn.GRN) ([]AppKey, error)
	// DeleteAppKey withdraws the key and deletes every token exchanged
	// under it, or answers ErrAppKeyNotFound.
	DeleteAppKey(ctx context.Context, g grn.GRN, kid string) error

	// CreateInstallation records the installation and answers it as
	// stored, its incarnation drawn. ErrInstallationExists where the
	// organization holds one of the app already.
	CreateInstallation(ctx context.Context, i *Installation) (*Installation, error)
	// GetInstallation answers the installation under g, or
	// ErrInstallationNotFound.
	GetInstallation(ctx context.Context, g grn.GRN) (*Installation, error)
	// ListInstallations returns the organization's installations,
	// ordered by GRN.
	ListInstallations(ctx context.Context, orgGRN grn.GRN) ([]*Installation, error)
	// DeleteInstallation removes the installation with its instances,
	// their keys and their tokens, and answers the instances it removed,
	// or answers ErrInstallationNotFound. Where why is not
	// EndedByItsOrganization, the organization that had installed another
	// one's app reads it in its events.
	DeleteInstallation(ctx context.Context, g grn.GRN, why Ending) ([]grn.GRN, error)

	// CreateInstance records the instance and answers it as stored,
	// where the instance setting of its installation's app admits one
	// more (Instances.Admit), read while the installation's row is
	// held. ErrInstallationNotFound where the installation is gone.
	CreateInstance(ctx context.Context, i *Instance) (*Instance, error)
	// GetInstance answers the instance under g, or ErrInstanceNotFound.
	GetInstance(ctx context.Context, g grn.GRN) (*Instance, error)
	// ListInstances returns the installation's instances, ordered by
	// GRN.
	ListInstances(ctx context.Context, installation grn.GRN) ([]*Instance, error)
	// LastContact answers the time of the instance's latest
	// authenticated request, which CredentialStore.ResolveToken
	// records, nil where it has made none.
	LastContact(ctx context.Context, g grn.GRN) (*time.Time, error)
	// UpdateInstance applies patch to the instance's name, description
	// and kind and answers the instance as stored, or
	// ErrInstanceNotFound. It writes nothing keyed on the GRN.
	UpdateInstance(ctx context.Context, g grn.GRN, patch DetailsPatch) (*Instance, error)
	// DeleteInstance removes the record, or answers
	// ErrInstanceNotFound.
	DeleteInstance(ctx context.Context, g grn.GRN) error
}
