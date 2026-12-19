package bot

import (
	"bytes"
	"context"
	"encoding/json"

	"golang.org/x/mod/semver"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// PluginsRelease is the release of interface 1 whose definitions name a
// Bot's spec.plugins and spec.workspaceRestart (PLUG-1 to PLUG-3). A
// cluster whose definitions are older refuses a Bot naming either as an
// unknown field (SCH-3), so garam names them only for a cluster known to
// carry it (garam-bot ADR 0098).
const PluginsRelease = "0.15.0"

// ReasonPluginsUnsupported is the reason of ErrPluginsUnsupported.
const ReasonPluginsUnsupported = "plugins_unsupported"

// ErrPluginsUnsupported refuses writing a Bot's plugins or a restart of
// its workspaces on a place not known to carry PluginsRelease.
var ErrPluginsUnsupported = errorx.NewWithReason(errorx.KindFailedPrecondition,
	errorx.Reason{Code: ReasonPluginsUnsupported},
	"the bot's cluster is not known to carry interface 1 release "+PluginsRelease+", which workspace plugins need")

// ReleaseSource is where garam read the release of a cluster's
// definitions.
type ReleaseSource int

const (
	// ReleaseUnknown is a cluster whose release garam does not know: its
	// kept report names none (REP-12), and garam's deployment sets none
	// for it.
	ReleaseUnknown ReleaseSource = iota
	// ReleaseReported is the release the cluster's latest kept report
	// names (REP-12).
	ReleaseReported
	// ReleaseDeployment is the default cluster's release as garam's
	// deployment sets it, read only where its report names none.
	ReleaseDeployment
)

// ClusterRelease is the release of interface 1 a place's cluster's
// definitions carry, and where garam read it. Release is empty where
// Source is ReleaseUnknown.
type ClusterRelease struct {
	Release string
	Source  ReleaseSource
}

// DefinitionsReleases reads the release of interface 1 whose definitions
// a place's cluster carries.
type DefinitionsReleases interface {
	DefinitionsRelease(ctx context.Context, place grn.GRN) (ClusterRelease, error)
}

// UnsupportedWhy is why a place is not known to carry PluginsRelease.
type UnsupportedWhy string

const (
	// UnsupportedNoRelease is a cluster that reported no release of
	// interface 1 for its definitions, with none set for it either.
	UnsupportedNoRelease UnsupportedWhy = "no_release"
	// UnsupportedReportedEarlier is a cluster whose latest report names
	// a release before PluginsRelease.
	UnsupportedReportedEarlier UnsupportedWhy = "reported_earlier"
	// UnsupportedDeploymentEarlier is a cluster that reported none and
	// whose release garam's deployment sets before PluginsRelease.
	UnsupportedDeploymentEarlier UnsupportedWhy = "deployment_earlier"
)

// PluginSupport is whether a place takes a Bot's plugins and restart,
// and why not where it does not. Release is the release Why names,
// empty for UnsupportedNoRelease.
type PluginSupport struct {
	Supported bool
	Why       UnsupportedWhy
	Release   string
}

// Reason is Why as the display text an answer carries (garam's
// `pluginsUnsupportedReason` is text), and empty where p is supported.
func (p PluginSupport) Reason() string {
	switch p.Why {
	case UnsupportedNoRelease:
		return "the cluster reported no release of interface 1 for its definitions, " +
			"so garam cannot tell whether they carry " + PluginsRelease
	case UnsupportedReportedEarlier:
		return "the cluster reported its definitions at interface 1 release " +
			p.Release + ", before " + PluginsRelease
	case UnsupportedDeploymentEarlier:
		return "the cluster reported no release of interface 1 for its definitions, " +
			"and garam's deployment sets them at release " + p.Release + ", before " + PluginsRelease
	}
	return ""
}

// ReadPluginSupport answers whether place's cluster is known to carry
// PluginsRelease, saying where it is not whether the cluster reported
// an earlier release or none. releases nil knows none. The version of
// the cluster's connector is no such release, since the definitions
// are installed apart from it (REP-12).
func ReadPluginSupport(ctx context.Context, releases DefinitionsReleases, place grn.GRN) (PluginSupport, error) {
	var known ClusterRelease
	if releases != nil {
		var err error
		if known, err = releases.DefinitionsRelease(ctx, place); err != nil {
			return PluginSupport{}, err
		}
	}
	switch {
	case known.Source == ReleaseUnknown:
		return PluginSupport{Why: UnsupportedNoRelease}, nil
	case CarriesRelease(known.Release, PluginsRelease):
		return PluginSupport{Supported: true}, nil
	case known.Source == ReleaseReported:
		return PluginSupport{Why: UnsupportedReportedEarlier, Release: known.Release}, nil
	default:
		return PluginSupport{Why: UnsupportedDeploymentEarlier, Release: known.Release}, nil
	}
}

// CarriesRelease reports whether release, a semantic version with no
// leading v, is want or later. A release that does not parse carries
// none.
func CarriesRelease(release, want string) bool {
	v := "v" + release
	return semver.IsValid(v) && semver.Compare(v, "v"+want) >= 0
}

// Check answers nil where p is supported, and ErrPluginsUnsupported
// saying why otherwise.
func (p PluginSupport) Check() error {
	if p.Supported {
		return nil
	}
	return errorx.Wrap(ErrPluginsUnsupported, p.Reason())
}

// NamesPluginFields reports whether raw is a Bot naming a plugin in
// spec.plugins, or naming spec.workspaceRestart: the fields of
// PluginsRelease. An empty list of plugins names none.
func NamesPluginFields(raw []byte) bool {
	var parsed struct {
		Kind string                     `json:"kind"`
		Spec map[string]json.RawMessage `json:"spec"`
	}
	if json.Unmarshal(raw, &parsed) != nil || parsed.Kind != BotKind {
		return false
	}
	if _, named := parsed.Spec[workspaceRestartField]; named {
		return true
	}
	var plugins []json.RawMessage
	value := bytes.TrimSpace(parsed.Spec[pluginsField])
	return len(value) > 0 && (json.Unmarshal(value, &plugins) != nil || len(plugins) > 0)
}
