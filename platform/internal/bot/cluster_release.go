package bot

import (
	"context"
	"encoding/json"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// DeclarationsRelease is the release of interface 1 the Bots garam
// writes are of: it removed the class of a workspace and tightened a
// service, so a cluster of an earlier one refuses them.
const DeclarationsRelease = "0.18.0"

// ReasonClusterUpdateNeeded is the reason of ErrClusterUpdateNeeded.
const ReasonClusterUpdateNeeded = "cluster_update_needed"

// ErrClusterUpdateNeeded refuses declaring a Bot on a place not known
// to carry DeclarationsRelease (ADR-0431 decision 2).
var ErrClusterUpdateNeeded = errorx.NewWithReason(errorx.KindFailedPrecondition,
	errorx.Reason{Code: ReasonClusterUpdateNeeded},
	"the bot's cluster is not known to carry interface 1 release "+DeclarationsRelease+"; update its connector first")

// CheckClusterRelease refuses a Bot, and admits every other kind,
// unless place's cluster reported DeclarationsRelease or later.
// releases nil knows none.
func CheckClusterRelease(ctx context.Context, releases DefinitionsReleases, place grn.GRN, object []byte) error {
	var parsed struct {
		Kind string `json:"kind"`
	}
	// What is not a JSON object is refused as such by the parser.
	if json.Unmarshal(object, &parsed) != nil || parsed.Kind != BotKind {
		return nil
	}
	return requireDeclarationsRelease(ctx, releases, place)
}

// requireDeclarationsRelease refuses unless place's cluster reported
// DeclarationsRelease or later. releases nil knows none.
func requireDeclarationsRelease(ctx context.Context, releases DefinitionsReleases, place grn.GRN) error {
	var known ClusterRelease
	if releases != nil {
		var err error
		if known, err = releases.DefinitionsRelease(ctx, place); err != nil {
			return err
		}
	}
	if known.Source == ReleaseUnknown || !CarriesRelease(known.Release, DeclarationsRelease) {
		return ErrClusterUpdateNeeded
	}
	return nil
}
