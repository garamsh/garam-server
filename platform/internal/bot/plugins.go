package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/pluginregistry"
)

// The Bot's spec fields of its workspace plugins (interface 1's PLUG-1
// and PLUG-3, release 0.15.0; garam-bot ADR 0098).
const (
	pluginsField          = "plugins"
	workspaceRestartField = "workspaceRestart"
)

// ErrPluginRegistriesNotConfigured answers a Bot whose plugins name a
// tag where nothing here reads a registry to resolve it.
var ErrPluginRegistriesNotConfigured = errorx.New(errorx.KindUnavailable,
	"plugin registries are not configured")

// ResolvedPlugin is a plugin's tag read from its registry: its reference
// pinned by digest, its Feature's id and the tag.
type ResolvedPlugin struct {
	Ref     string
	Name    string
	Version string
}

// PluginResolver reads the plugin a tag names in a repository, as the
// organization reads its registries, with the credentials it set.
type PluginResolver interface {
	ResolvePlugin(ctx context.Context, org grn.GRN, repository, tag string) (ResolvedPlugin, error)
}

// PluginWrite is one plugin a person chose for a bot: a reference that
// names a tag, or a repository with the tag in Version, or a digest
// already pinned.
type PluginWrite struct {
	Reference string
	Version   string
	Options   map[string]string
	Enabled   bool
}

// Plugin is one plugin a Bot declares, with its state in each workspace
// as the place last reported it.
type Plugin struct {
	Name       string
	Ref        string
	Repository string
	Version    string
	Options    map[string]string
	Enabled    bool
	States     []PluginState
}

// PluginState is one plugin's state in one workspace (PLUG-2), display
// data.
type PluginState struct {
	Attachment string     `json:"attachment"`
	Name       string     `json:"name"`
	Digest     string     `json:"digest,omitempty"`
	State      string     `json:"state"`
	Reason     string     `json:"reason,omitempty"`
	Message    string     `json:"message,omitempty"`
	Since      *time.Time `json:"since,omitempty"`
}

// PluginRestartRequired is the state of a plugin that waits for its
// workspace's restart (PLUG-3).
const PluginRestartRequired = "RestartRequired"

// Plugins is a Bot's plugins and the restart asked for and observed.
type Plugins struct {
	Plugins                  []Plugin
	WorkspaceRestart         *time.Time
	WorkspaceRestartObserved *time.Time
}

// RestartRequired reports whether a plugin waits for a restart and none
// was asked since the latest one every workspace restarted for.
func (p Plugins) RestartRequired() bool {
	if p.WorkspaceRestart != nil && (p.WorkspaceRestartObserved == nil ||
		p.WorkspaceRestart.After(*p.WorkspaceRestartObserved)) {
		return false
	}
	for _, plugin := range p.Plugins {
		for _, s := range plugin.States {
			if s.State == PluginRestartRequired {
				return true
			}
		}
	}
	return false
}

// ReadPlugins answers the plugins the live Bot declaration id on g
// declares, with the states g's latest report holds of them. reports
// nil, or no report, answers the plugins with no state.
func ReadPlugins(ctx context.Context, declarations DeclarationStore, reports ReportStore, g grn.GRN, id string) (Plugins, error) {
	held, err := declarations.GetDeclaration(ctx, g, id)
	if err != nil {
		return Plugins{}, err
	}
	if held.Object.Kind() != BotKind {
		return Plugins{}, ErrDeclarationNotFound
	}
	var spec struct {
		Spec struct {
			Plugins []struct {
				Name    string            `json:"name"`
				Ref     string            `json:"ref"`
				Version string            `json:"version"`
				Options map[string]string `json:"options"`
				Enabled bool              `json:"enabled"`
			} `json:"plugins"`
			WorkspaceRestart *time.Time `json:"workspaceRestart"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(held.Object.JSON(), &spec); err != nil {
		return Plugins{}, errorx.Wrap(err, "decode a declared Bot's plugins", errorx.KindInternal)
	}
	status, err := reportedPluginStatus(ctx, reports, g, id)
	if err != nil {
		return Plugins{}, err
	}
	out := Plugins{WorkspaceRestart: spec.Spec.WorkspaceRestart, WorkspaceRestartObserved: status.WorkspaceRestartObserved}
	for _, p := range spec.Spec.Plugins {
		plugin := Plugin{Name: p.Name, Ref: p.Ref, Repository: p.Ref, Version: p.Version, Options: p.Options, Enabled: p.Enabled}
		if ref, err := pluginregistry.ParseReference(p.Ref); err == nil {
			plugin.Repository = ref.Repository
		}
		for _, s := range status.Plugins {
			if s.Name == p.Name {
				plugin.States = append(plugin.States, s)
			}
		}
		out.Plugins = append(out.Plugins, plugin)
	}
	return out, nil
}

// reportedBotStatus is what a Bot's reported status says of its plugins.
type reportedBotStatus struct {
	Plugins                  []PluginState `json:"plugins"`
	WorkspaceRestartObserved *time.Time    `json:"workspaceRestartObserved"`
}

// reportedPluginStatus reads the status g's latest report holds of the
// Bot of declaration id. A status that does not decode is display data
// garam cannot show, and reads as none.
func reportedPluginStatus(ctx context.Context, reports ReportStore, g grn.GRN, id string) (reportedBotStatus, error) {
	if reports == nil {
		return reportedBotStatus{}, nil
	}
	kept, err := reports.LatestReport(ctx, g)
	if err != nil {
		return reportedBotStatus{}, err
	}
	if kept.Report == nil {
		return reportedBotStatus{}, nil
	}
	for _, o := range kept.Report.Objects {
		if o.Kind != BotKind || o.Owner != OwnerGaram || o.DeclarationID != id {
			continue
		}
		var status reportedBotStatus
		if json.Unmarshal(o.Status, &status) != nil {
			return reportedBotStatus{}, nil
		}
		return status, nil
	}
	return reportedBotStatus{}, nil
}

// SetPlugins writes plugins as the spec.plugins of the live Bot
// declaration id on g, its next generation, each tag resolved by
// resolver. An empty list leaves the field out, so a cluster whose
// definitions predate it still admits the Bot.
func SetPlugins(ctx context.Context, declarations DeclarationStore, releases DefinitionsReleases, resolver PluginResolver,
	g grn.GRN, id string, plugins []PluginWrite,
) (Declaration, error) {
	held, err := declarations.GetDeclaration(ctx, g, id)
	if err != nil {
		return Declaration{}, err
	}
	if held.Object.Kind() != BotKind {
		return Declaration{}, ErrDeclarationNotFound
	}
	if err := requireRelease(ctx, releases, g, declarationsNeed); err != nil {
		return Declaration{}, err
	}
	entries := make([]any, 0, len(plugins))
	for _, p := range plugins {
		entry := map[string]any{"ref": p.Reference, "enabled": p.Enabled}
		if p.Version != "" {
			entry["version"] = p.Version
		}
		if len(p.Options) > 0 {
			entry["options"] = p.Options
		}
		entries = append(entries, entry)
	}
	var value json.RawMessage
	if len(entries) > 0 {
		if value, err = json.Marshal(entries); err != nil {
			return Declaration{}, errorx.Wrap(err, "encode a Bot's plugins", errorx.KindInternal)
		}
	}
	raw, err := withSpecField(held.Object.JSON(), pluginsField, value)
	if err != nil {
		return Declaration{}, err
	}
	if raw, err = resolvePlugins(ctx, resolver, g, raw); err != nil {
		return Declaration{}, err
	}
	object, err := ParseDeclaredObject(raw)
	if err != nil {
		return Declaration{}, err
	}
	if err := checkClusterAuth(g, object.JSON()); err != nil {
		return Declaration{}, err
	}
	d, _, err := declarations.Declare(ctx, g, id, object)
	return d, err
}

// RestartWorkspaces writes at as the workspace restart of the live Bot
// declaration id on g, its next generation, which has the place restart
// each of the Bot's workspaces once, keeping its disk (PLUG-3).
func RestartWorkspaces(ctx context.Context, declarations DeclarationStore, releases DefinitionsReleases, g grn.GRN,
	id string, at time.Time,
) (Declaration, error) {
	held, err := heldBot(ctx, declarations, g, id)
	if err != nil {
		return Declaration{}, err
	}
	return writeWord(ctx, declarations, releases, declarationsNeed, held, workspaceRestartField, at)
}

// resolvePlugins answers raw with each entry of a Bot's spec.plugins
// pinned (bot ADR 0098 decision 2): an entry whose ref names a tag, or
// a repository with the tag in version, is resolved to
// <repository>@<digest>, keeps the tag as version and is named by its
// Feature's id; an entry already pinned by digest is kept as it is. A
// person's instance carries no plugins (bot ADR 0098: an
// organization's bot alone runs in microVMs).
func resolvePlugins(ctx context.Context, resolver PluginResolver, g grn.GRN, raw []byte) ([]byte, error) {
	var parsed map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&parsed) != nil {
		// The parser says what is wrong with it.
		return raw, nil
	}
	if parsed["kind"] != BotKind {
		return raw, nil
	}
	spec, _ := parsed["spec"].(map[string]any)
	entries, _ := spec[pluginsField].([]any)
	if len(entries) == 0 {
		return raw, nil
	}
	if strings.HasPrefix(g.Organization, personalOwnerPrefix) {
		return nil, errorx.Wrap(ErrDeclaredObjectInvalid, "spec.plugins: a personal bot carries no plugins")
	}
	names := map[string]bool{}
	for i, e := range entries {
		entry, ok := e.(map[string]any)
		if !ok {
			return raw, nil
		}
		at := "spec.plugins[" + strconv.Itoa(i) + "]"
		reference, _ := entry["ref"].(string)
		ref, err := pluginregistry.ParseReference(reference)
		if err != nil {
			return nil, errorx.Wrap(ErrDeclaredObjectInvalid, at+".ref is not an OCI reference")
		}
		if ref.Digest == "" {
			tag := ref.Tag
			if tag == "" {
				tag, _ = entry["version"].(string)
			}
			if tag == "" {
				return nil, errorx.Wrap(ErrDeclaredObjectInvalid, at+" names no tag, in its ref or its version")
			}
			if resolver == nil {
				return nil, ErrPluginRegistriesNotConfigured
			}
			resolved, err := resolver.ResolvePlugin(ctx, grn.Org(g.Organization), ref.Repository, tag)
			if err != nil {
				return nil, errorx.Wrap(err, at)
			}
			entry["ref"], entry["name"], entry["version"] = resolved.Ref, resolved.Name, resolved.Version
		}
		name, _ := entry["name"].(string)
		if names[name] {
			return nil, errorx.Wrap(ErrDeclaredObjectInvalid, at+" names the Feature "+strconv.Quote(name)+" a second time")
		}
		names[name] = true
	}
	out, err := json.Marshal(parsed)
	if err != nil {
		return nil, errorx.Wrap(err, "encode a declared object", errorx.KindInternal)
	}
	return out, nil
}

// personalOwnerPrefix begins the organization segment of a person's own
// resources, which a person's bot runs on its owner's PC (ADR-0323).
// garam's lib/grn no longer names it, and the platform stores none, so
// this is only what refuses or passes over a GRN that still carries it.
const personalOwnerPrefix = "user-"
