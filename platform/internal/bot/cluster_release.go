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

// ErrClusterUpdateNeeded refuses declaring a Bot on a place that
// reports a release before DeclarationsRelease (ADR-0431 decision 2).
var ErrClusterUpdateNeeded = errorx.NewWithReason(errorx.KindFailedPrecondition,
	errorx.Reason{Code: ReasonClusterUpdateNeeded},
	"the bot's cluster is not known to carry interface 1 release "+DeclarationsRelease+"; update its connector first")

// ErrClusterReleaseUnread refuses the same write on a place whose kept
// report names no release, where an update may be nothing to ask for.
var ErrClusterReleaseUnread = errorx.NewWithReason(errorx.KindFailedPrecondition,
	errorx.Reason{Code: ReasonClusterUpdateNeeded},
	"the definitions release of the bot's cluster could not be read from its connector's report; "+
		"the bot's cluster must report interface 1 release "+DeclarationsRelease+" or later")

// StopRelease is the release of interface 1 that brought the word that
// stops a bot (PAUSE-1). A cluster of an earlier one reads the word as
// nothing, and the bot would run on.
const StopRelease = "0.20.0"

// ErrStopNeedsClusterUpdate and ErrStopReleaseUnread refuse stopping a
// bot as ErrClusterUpdateNeeded and ErrClusterReleaseUnread refuse a
// declaration, and name StopRelease.
var (
	ErrStopNeedsClusterUpdate = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonClusterUpdateNeeded},
		"the bot's cluster is not known to carry interface 1 release "+StopRelease+
			", the first that stops a bot; update its connector first")
	ErrStopReleaseUnread = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonClusterUpdateNeeded},
		"the definitions release of the bot's cluster could not be read from its connector's report; "+
			"a cluster stops a bot from interface 1 release "+StopRelease+" on")
)

// releaseNeed is the release of interface 1 a write needs its place to
// carry, with what refuses a place of an earlier one and one whose
// release is not known.
type releaseNeed struct {
	release         string
	earlier, unread error
}

var (
	declarationsNeed = releaseNeed{DeclarationsRelease, ErrClusterUpdateNeeded, ErrClusterReleaseUnread}
	stopNeed         = releaseNeed{StopRelease, ErrStopNeedsClusterUpdate, ErrStopReleaseUnread}
)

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
	return requireRelease(ctx, releases, place, declarationsNeed)
}

// requireRelease refuses unless place's cluster reported the release
// needs names or later. releases nil knows none.
func requireRelease(ctx context.Context, releases DefinitionsReleases, place grn.GRN, needs releaseNeed) error {
	var known ClusterRelease
	if releases != nil {
		var err error
		if known, err = releases.DefinitionsRelease(ctx, place); err != nil {
			return err
		}
	}
	if known.Source == ReleaseUnknown {
		return needs.unread
	}
	if !CarriesRelease(known.Release, needs.release) {
		return needs.earlier
	}
	return nil
}
