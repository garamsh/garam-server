package app

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ActionDefaultClusterServe names what the operator the deployment
// registers holds on the default instances (ADR-0246 decision 3): to
// list them and to obtain a registration token for one. No organization
// role holds it and the policy schema does not declare it: a declared
// action an Operator may hold is one an organization delegates to its
// own operators, and this one reaches across organizations, which
// tenant isolation forbids a decision to do. garam decides it from the
// deployment's record of that operator, which no route writes.
const ActionDefaultClusterServe = "iam:default-cluster.serve"

// MaxDefaultInstancePage bounds the default instances one list answers.
const MaxDefaultInstancePage = 200

// ErrNotDefaultClusterOperator refuses every caller but the operator
// the deployment registered as the default cluster's, an
// organization's own operator among them.
var ErrNotDefaultClusterOperator = errorx.New(errorx.KindPermissionDenied,
	"app: "+ActionDefaultClusterServe+" is the deployment's operator's alone")

// ErrNotDefaultInstance answers an instance that is not the default
// cluster's, whether it exists or not, so an instance of another app is
// not learnable by asking.
var ErrNotDefaultInstance = errorx.New(errorx.KindNotFound, "app: no such default-cluster instance")

// DefaultClusterStore is what the default cluster's service reads.
type DefaultClusterStore interface {
	// DefaultClusterOperator answers the operator the deployment
	// registered, or ErrNotDefaultClusterOperator where it registered
	// none.
	DefaultClusterOperator(ctx context.Context) (grn.GRN, error)
	// SetDefaultClusterOperator records g as the default cluster's
	// operator, replacing any earlier. An operator that does not exist
	// is errorx.KindNotFound.
	SetDefaultClusterOperator(ctx context.Context, g grn.GRN) error
	// ListDefaultInstances answers up to limit instances of the
	// default cluster whose GRN sorts after cursor, in GRN order; an
	// empty cursor starts at the first.
	ListDefaultInstances(ctx context.Context, cursor string, limit int) ([]*Instance, error)
	// GetInstance answers the instance under g, or ErrInstanceNotFound.
	GetInstance(ctx context.Context, g grn.GRN) (*Instance, error)
	// IsDefaultInstance reports whether g is an instance of the default
	// cluster.
	IsDefaultInstance(ctx context.Context, g grn.GRN) (bool, error)
}

// DefaultCluster lists the default instances and registers one for the
// operator the deployment registered, and for no other caller.
type DefaultCluster struct {
	store       DefaultClusterStore
	credentials CredentialStore
}

// NewDefaultCluster constructs the service over its stores.
func NewDefaultCluster(store DefaultClusterStore, credentials CredentialStore) *DefaultCluster {
	return &DefaultCluster{store: store, credentials: credentials}
}

// authorize is nil only for the operator the deployment registered.
func (d *DefaultCluster) authorize(ctx context.Context, caller grn.GRN) error {
	registered, err := d.store.DefaultClusterOperator(ctx)
	if err != nil {
		return err
	}
	if caller != registered {
		return ErrNotDefaultClusterOperator
	}
	return nil
}

// Instances answers a page of default instances after cursor, and the
// cursor of the next page, empty where this was the last.
func (d *DefaultCluster) Instances(ctx context.Context, caller grn.GRN, cursor string, limit int) ([]*Instance, string, error) {
	if err := d.authorize(ctx, caller); err != nil {
		return nil, "", err
	}
	if limit < 1 || limit > MaxDefaultInstancePage {
		return nil, "", errorx.New(errorx.KindInvalidArgument, "limit is a whole number from 1 to 200")
	}
	rows, err := d.store.ListDefaultInstances(ctx, cursor, limit+1)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		next = rows[limit-1].GRN.String()
	}
	return rows, next, nil
}

// Registration answers a registration token for the default instance
// g, and the instance it is for. The instance is resolved first, so a
// GRN that names no default instance is ErrNotDefaultInstance for every
// caller and a refusal is only ever of a caller who named a default
// instance, the one the audit records it against.
func (d *DefaultCluster) Registration(ctx context.Context, caller, g grn.GRN) (*Instance, string, time.Time, error) {
	is, err := d.store.IsDefaultInstance(ctx, g)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	if !is {
		return nil, "", time.Time{}, ErrNotDefaultInstance
	}
	if err := d.authorize(ctx, caller); err != nil {
		return nil, "", time.Time{}, err
	}
	i, err := d.store.GetInstance(ctx, g)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	token, expiresAt, err := IssueRegistrationToken(ctx, d.credentials, g)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	return i, token, expiresAt, nil
}
