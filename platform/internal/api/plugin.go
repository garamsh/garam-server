package api

import (
	"context"
	"net/http"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/botplugin"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// WithPlugins gives the server the service that lists workspace plugins
// and resolves their tags (garam#3002, garam-bot ADR 0098). A server
// without it answers the list and version routes unavailable, and
// refuses a Bot whose plugins name a tag as unavailable.
func (s *Server) WithPlugins(plugins *botplugin.Service) *Server {
	s.plugins = plugins
	return s
}

// WithDefaultClusterDefinitionsRelease gives the server the release of
// interface 1 whose definitions the default cluster carries, which
// garam's deployment knows since garam runs that cluster. A Bot's
// plugins and restart are written only on a place known to carry
// release 0.15.0 (garam-bot ADR 0098). A place's cluster is known by
// the release its latest report names (REP-12); this setting stands in
// only for the default cluster's, and only while its report names
// none, never over a release it reported.
func (s *Server) WithDefaultClusterDefinitionsRelease(release string) *Server {
	s.defaultClusterRelease = release
	return s
}

// clusterReleases reads a place's release from its latest kept report
// (REP-12), and the default cluster's from the deployment where its
// report names none.
type clusterReleases struct {
	records app.Store
	reports bot.ReportStore
	// defaultRelease is the default cluster's release as garam's
	// deployment sets it, empty for none.
	defaultRelease string
}

func (c clusterReleases) DefinitionsRelease(ctx context.Context, place grn.GRN) (bot.ClusterRelease, error) {
	if c.reports != nil {
		kept, err := c.reports.LatestReport(ctx, place)
		if err != nil {
			return bot.ClusterRelease{}, err
		}
		if kept.Report != nil {
			if release, ok := kept.Report.Connector.DefinitionsRelease(); ok {
				return bot.ClusterRelease{Release: release, Source: bot.ReleaseReported}, nil
			}
		}
	}
	if c.defaultRelease == "" {
		return bot.ClusterRelease{}, nil
	}
	i, err := c.records.GetInstance(ctx, place)
	if err != nil {
		return bot.ClusterRelease{}, err
	}
	installation, err := c.records.GetInstallation(ctx, i.Installation)
	if err != nil {
		return bot.ClusterRelease{}, err
	}
	if !installation.IsDefaultCluster() {
		return bot.ClusterRelease{}, nil
	}
	return bot.ClusterRelease{Release: c.defaultRelease, Source: bot.ReleaseDeployment}, nil
}

// pluginSupport answers whether place takes a Bot's plugins and restart.
// The release read decides only which fields of interface 1 garam
// writes on place, as REP-12 allows, and nothing else.
func (s *Server) pluginSupport(ctx context.Context, stores *appStores, place grn.GRN) (bot.PluginSupport, error) {
	return bot.ReadPluginSupport(ctx, clusterReleases{
		records: stores.records, reports: stores.reports, defaultRelease: s.defaultClusterRelease,
	}, place)
}

// pluginResolver is the plugin service as the declaration's resolver,
// nil where none is configured.
func (s *Server) pluginResolver() bot.PluginResolver {
	if s.plugins == nil {
		return nil
	}
	return s.plugins
}

// pluginCall authorizes the caller for action on the organization, once
// plugins are configured.
func (s *Server) pluginCall(r *http.Request, orgSlug apigen.Org, action string) error {
	if s.plugins == nil {
		return errorx.New(errorx.KindUnavailable, "workspace plugins are not configured")
	}
	u, err := s.currentUser(r)
	if err != nil {
		return err
	}
	return s.authorize(r, orgGRN(orgSlug), u, action)
}

// ListPlugins answers garam's default plugins and the organization's.
func (s *Server) ListPlugins(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	if err := s.pluginCall(r, orgSlug, org.ActionOrgRead); err != nil {
		writeError(w, err)
		return
	}
	entries, err := s.plugins.List(r.Context(), orgGRN(orgSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.PluginCatalog{Plugins: make([]apigen.PluginCatalogEntry, 0, len(entries))}
	for _, e := range entries {
		entry := apigen.PluginCatalogEntry{Id: e.ID, Repository: e.Repository,
			Source: apigen.PluginCatalogEntrySource(e.Source), Baked: e.Baked}
		if len(e.Description) > 0 {
			description := e.Description
			entry.Description = &description
		}
		out.Plugins = append(out.Plugins, entry)
	}
	writeJSON(w, http.StatusOK, out)
}

// PutPluginReferences replaces the organization's plugin repositories.
func (s *Server) PutPluginReferences(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	if err := s.pluginCall(r, orgSlug, org.ActionOrgUpdate); err != nil {
		writeError(w, err)
		return
	}
	var body apigen.PluginReferences
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	kept, err := s.plugins.PutReferences(r.Context(), orgGRN(orgSlug), body.Repositories)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.PluginReferences{Repositories: kept})
}

// ListPluginVersions answers one repository's versions, newest first,
// and whether they are the last read kept because the registry could
// not be reached.
func (s *Server) ListPluginVersions(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListPluginVersionsParams) {
	if err := s.pluginCall(r, orgSlug, org.ActionOrgRead); err != nil {
		writeError(w, err)
		return
	}
	repository, listing, err := s.plugins.Versions(r.Context(), orgGRN(orgSlug), params.Reference)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.PluginVersionList{Repository: repository, ReadAt: listing.ReadAt, Stale: listing.Stale,
		Versions: make([]apigen.PluginVersion, 0, len(listing.Versions))}
	for _, v := range listing.Versions {
		version := apigen.PluginVersion{Tag: v.Tag, Digest: v.Digest, Name: v.Config.Name,
			Version: v.Config.Version, Stable: v.Stable(), NeedsRestart: v.Config.Requires.NeedsRestart()}
		if version.Name == "" {
			version.Name = v.Config.Feature.ID
		}
		if len(v.Config.Feature.OptionSchema) > 0 {
			options := make(map[string]any, len(v.Config.Feature.OptionSchema))
			for name, schema := range v.Config.Feature.OptionSchema {
				options[name] = schema
			}
			version.Options = &options
		}
		out.Versions = append(out.Versions, version)
	}
	writeJSON(w, http.StatusOK, out)
}

// ListPluginRegistryCredentials answers the registries the
// organization's plugins are read from and whether it set a credential
// for each; never a credential (ADR 0335).
func (s *Server) ListPluginRegistryCredentials(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	if err := s.pluginCall(r, orgSlug, org.ActionOrgRead); err != nil {
		writeError(w, err)
		return
	}
	hosts, err := s.plugins.RegistryHosts(r.Context(), orgGRN(orgSlug))
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.PluginRegistryCredentialList{Credentials: make([]apigen.PluginRegistryCredential, 0, len(hosts))}
	for _, h := range hosts {
		out.Credentials = append(out.Credentials, apigen.PluginRegistryCredential{Host: h.Host, Set: h.Set})
	}
	writeJSON(w, http.StatusOK, out)
}

// PutPluginRegistryCredential seals and keeps the organization's
// credential for one registry host, and answers the host alone.
func (s *Server) PutPluginRegistryCredential(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, host apigen.RegistryHost) {
	if err := s.pluginCall(r, orgSlug, org.ActionOrgUpdate); err != nil {
		writeError(w, err)
		return
	}
	var body apigen.PluginRegistryCredentialWrite
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	// Both are write-only, so the generated body holds pointers; one
	// left out is the empty string the service refuses.
	var username, password string
	if body.Username != nil {
		username = *body.Username
	}
	if body.Password != nil {
		password = *body.Password
	}
	created, err := s.plugins.PutRegistryCredential(r.Context(), orgGRN(orgSlug), host, username, password)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, apigen.PluginRegistryCredential{Host: host, Set: true})
}

// DeletePluginRegistryCredential removes the organization's credential
// for one registry host.
func (s *Server) DeletePluginRegistryCredential(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, host apigen.RegistryHost) {
	if err := s.pluginCall(r, orgSlug, org.ActionOrgUpdate); err != nil {
		writeError(w, err)
		return
	}
	if err := s.plugins.DeleteRegistryCredential(r.Context(), orgGRN(orgSlug), host); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// botPluginCall reads the instance a bot is placed on, the caller
// authorized to read the organization's bots and, where place is set,
// to place the bot on that instance (iam:bot.place, ADR-0192 decision
// 10), as StartBotWorkspace is authorized.
func (s *Server) botPluginCall(r *http.Request, orgSlug apigen.Org, botID apigen.BotDeclaration, place bool) (grn.GRN, *appStores, error) {
	if s.availability == nil {
		return grn.GRN{}, nil, errorx.New(errorx.KindUnavailable, "bot availability is not configured")
	}
	u, stores, err := s.appCall(r, orgSlug, org.ActionBotRead)
	if err != nil {
		return grn.GRN{}, nil, err
	}
	a, err := s.availability.Read(r.Context(), bot.BotGRN(orgSlug, botID))
	if err != nil {
		return grn.GRN{}, nil, err
	}
	if place {
		if err := s.authorizeOn(r, orgGRN(orgSlug), a.Place, u, org.ActionBotPlace); err != nil {
			return grn.GRN{}, nil, err
		}
	}
	if stores.declarations == nil {
		return grn.GRN{}, nil, errorx.New(errorx.KindUnavailable, "declarations are not configured")
	}
	return a.Place, stores, nil
}

// GetBotPlugins answers a bot's declared plugins and their states.
func (s *Server) GetBotPlugins(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botID apigen.BotDeclaration) {
	place, stores, err := s.botPluginCall(r, orgSlug, botID, false)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeBotPlugins(w, r, stores, place, botID)
}

// PutBotPlugins writes a bot's plugins, each tag resolved to its digest,
// and answers them as declared.
func (s *Server) PutBotPlugins(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botID apigen.BotDeclaration) {
	place, stores, err := s.botPluginCall(r, orgSlug, botID, true)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.BotPluginsWrite
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if len(body.Plugins) > 0 {
		// An empty list names no plugin, so any place takes it.
		support, err := s.pluginSupport(r.Context(), stores, place)
		if err == nil {
			err = support.Check()
		}
		if err != nil {
			writeError(w, err)
			return
		}
	}
	writes := make([]bot.PluginWrite, 0, len(body.Plugins))
	for _, p := range body.Plugins {
		write := bot.PluginWrite{Reference: p.Reference, Enabled: p.Enabled}
		if p.Version != nil {
			write.Version = *p.Version
		}
		if p.Options != nil {
			write.Options = *p.Options
		}
		writes = append(writes, write)
	}
	if _, err := bot.SetPlugins(r.Context(), stores.declarations, s.pluginResolver(), place, botID, writes); err != nil {
		writeError(w, err)
		return
	}
	s.writeBotPlugins(w, r, stores, place, botID)
}

// RestartBotWorkspaces writes an owner's or administrator's word that a
// bot's workspaces restart, as the bot's spec.workspaceRestart (PLUG-3).
func (s *Server) RestartBotWorkspaces(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botID apigen.BotDeclaration) {
	place, stores, err := s.botPluginCall(r, orgSlug, botID, true)
	if err != nil {
		writeError(w, err)
		return
	}
	support, err := s.pluginSupport(r.Context(), stores, place)
	if err == nil {
		err = support.Check()
	}
	if err != nil {
		writeError(w, err)
		return
	}
	if _, err := bot.RestartWorkspaces(r.Context(), stores.declarations, place, botID, time.Now()); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeBotPlugins answers the plugins the bot's declaration on place
// names, with the states place last reported and whether place takes
// them, so a screen turns installing off where it does not.
func (s *Server) writeBotPlugins(w http.ResponseWriter, r *http.Request, stores *appStores, place grn.GRN, botID string) {
	plugins, err := bot.ReadPlugins(r.Context(), stores.declarations, stores.reports, place, botID)
	if err != nil {
		writeError(w, err)
		return
	}
	support, err := s.pluginSupport(r.Context(), stores, place)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, botPluginsToAPI(plugins, support))
}

func botPluginsToAPI(p bot.Plugins, support bot.PluginSupport) apigen.BotPlugins {
	out := apigen.BotPlugins{Plugins: make([]apigen.BotPlugin, 0, len(p.Plugins)),
		WorkspaceRestart: p.WorkspaceRestart, WorkspaceRestartObserved: p.WorkspaceRestartObserved,
		RestartRequired: p.RestartRequired(), PluginsSupported: support.Supported,
		PluginsUnsupportedReason: optional(support.Reason())}
	for _, plugin := range p.Plugins {
		entry := apigen.BotPlugin{Name: plugin.Name, Ref: plugin.Ref, Repository: plugin.Repository,
			Version: plugin.Version, Enabled: plugin.Enabled, States: make([]apigen.BotPluginState, 0, len(plugin.States))}
		if len(plugin.Options) > 0 {
			options := plugin.Options
			entry.Options = &options
		}
		for _, st := range plugin.States {
			entry.States = append(entry.States, apigen.BotPluginState{Attachment: st.Attachment, State: st.State,
				Digest: optional(st.Digest), Reason: optional(st.Reason), Message: optional(st.Message), Since: st.Since})
		}
		out.Plugins = append(out.Plugins, entry)
	}
	return out
}
