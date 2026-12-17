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

// DefinitionsReleases reads the release of interface 1 whose definitions
// a place's cluster carries, known false where garam cannot tell.
type DefinitionsReleases interface {
	DefinitionsRelease(ctx context.Context, place grn.GRN) (release string, known bool, err error)
}

// PluginSupport is whether a place takes a Bot's plugins and restart,
// and why not where it does not, display text.
type PluginSupport struct {
	Supported bool
	Reason    string
}

// ReadPluginSupport answers whether place's cluster is known to carry
// PluginsRelease. releases nil, or a release it cannot tell, is not
// known to: a cluster's report names no release of its definitions
// (garam#3083), and the version of its connector is no such release,
// since the definitions are installed apart from it.
func ReadPluginSupport(ctx context.Context, releases DefinitionsReleases, place grn.GRN) (PluginSupport, error) {
	if releases == nil {
		return PluginSupport{Reason: "garam cannot tell which release of interface 1 the cluster's definitions carry"}, nil
	}
	release, known, err := releases.DefinitionsRelease(ctx, place)
	if err != nil {
		return PluginSupport{}, err
	}
	if !known {
		return PluginSupport{Reason: "garam cannot tell which release of interface 1 the cluster's definitions carry"}, nil
	}
	if !CarriesRelease(release, PluginsRelease) {
		return PluginSupport{Reason: "the cluster's definitions are of interface 1 release " + release +
			", before " + PluginsRelease}, nil
	}
	return PluginSupport{Supported: true}, nil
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
	return errorx.Wrap(ErrPluginsUnsupported, p.Reason)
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
