// Package botplugin answers the workspace plugins an organization's bot
// can be given and their versions (garam#3002, garam-bot ADR 0098):
// garam's default list under the registry the platform publishes it
// to, the repositories the organization added, and each repository's
// versions read from its registry through a short-lived cache. It also
// resolves a chosen tag to the digest a Bot's declaration pins. Each
// organization's reads go through its own registry client and cache,
// with the credentials it set per registry host (ADR 0335). It pulls
// no layer and verifies no signature: the cluster's executor does both.
package botplugin

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/pluginregistry"
	"oras.land/oras-go/v2/errdef"
)

// MaxReferences bounds the repositories one organization adds.
const MaxReferences = 32

// maxReferenceLength bounds one reference, as the declaration's ref is.
const maxReferenceLength = 512

// ErrNotPlugin answers a reference whose repository holds no built
// plugin, or whose manifest is not one, which the browser surface
// answers 422.
var ErrNotPlugin = errorx.New(errorx.KindInvalidArgument, "the reference is not a built workspace plugin")

// Source says which list names a plugin.
type Source string

// The lists a plugin comes from.
const (
	SourceGaram        Source = "garam"
	SourceOrganization Source = "organization"
)

// Entry is one plugin the bot settings offer.
type Entry struct {
	ID          string
	Repository  string
	Source      Source
	Baked       bool
	Description map[string]string
}

// Store keeps the repositories each organization added.
type Store interface {
	// References answers the organization's repositories, in the order
	// it gave them.
	References(ctx context.Context, org grn.GRN) ([]string, error)
	// PutReferences replaces the organization's repositories.
	PutReferences(ctx context.Context, org grn.GRN, repositories []string) error
}

// Registry reads plugins from their registries; a
// *pluginregistry.Registry is one.
type Registry interface {
	pluginregistry.Source
	Resolve(ctx context.Context, repository, reference string) (pluginregistry.Version, error)
}

// Config tunes a Service.
type Config struct {
	// DefaultPrefix is the registry and path garam's defaults are
	// published under, such as registry.garam.sh/mica/plugins, where
	// every mica release publishes them (mica ADR 0182). Empty lists no
	// default.
	DefaultPrefix string
	// CacheTTL is how long a repository's versions are answered from the
	// cache; zero is pluginregistry.DefaultCacheTTL.
	CacheTTL time.Duration
	// Credentials keeps the organizations' sealed registry credentials;
	// nil reads every registry anonymously and refuses a credential.
	Credentials CredentialStore
	// Sealer seals and opens registry credentials; nil refuses a
	// credential, and a read of a host one is set for.
	Sealer Sealer
	// ReaderIdle is how long an organization's reader may go unused
	// before it is dropped with the listings it holds; zero is
	// DefaultReaderIdle.
	ReaderIdle time.Duration
	// Now reads the clock; nil is time.Now. Tests set it to age readers.
	Now func() time.Time
}

// DefaultReaderIdle is how long an organization's reader may go unused
// before the next new reader drops it.
const DefaultReaderIdle = time.Hour

// Service answers plugin lists and versions, and resolves tags.
type Service struct {
	store       Store
	registries  Registries
	credentials CredentialStore
	sealer      Sealer
	ttl         time.Duration
	prefix      string
	idle        time.Duration
	now         func() time.Time

	mu sync.Mutex
	// readers holds each organization's reader by its GRN, so neither
	// the tokens one organization's credentials earned nor what was read
	// with them answers another's read (ADR 0335). A reader unused for
	// idle is dropped when a new one is made, so the map follows the
	// organizations read lately and not every one ever read.
	readers map[string]*reader
}

// NewService returns a Service over store, reading each organization's
// registries through the Registry registries makes for it.
func NewService(store Store, registries Registries, cfg Config) *Service {
	idle := cfg.ReaderIdle
	if idle <= 0 {
		idle = DefaultReaderIdle
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &Service{
		idle:        idle,
		now:         now,
		store:       store,
		registries:  registries,
		credentials: cfg.Credentials,
		sealer:      cfg.Sealer,
		ttl:         cfg.CacheTTL,
		prefix:      strings.TrimRight(strings.TrimSpace(cfg.DefaultPrefix), "/"),
		readers:     map[string]*reader{},
	}
}

// List answers garam's defaults, then the organization's repositories,
// leaving out one of the organization's that a default already names.
func (s *Service) List(ctx context.Context, org grn.GRN) ([]Entry, error) {
	var entries []Entry
	named := map[string]bool{}
	if s.prefix != "" {
		for _, d := range pluginregistry.Defaults() {
			repository := d.Repository(s.prefix)
			named[repository] = true
			entries = append(entries, Entry{ID: d.ID, Repository: repository, Source: SourceGaram,
				Baked: d.Baked, Description: d.Description})
		}
	}
	references, err := s.store.References(ctx, org)
	if err != nil {
		return nil, err
	}
	for _, repository := range references {
		if named[repository] {
			continue
		}
		entries = append(entries, Entry{ID: pluginregistry.FeatureID(repository), Repository: repository,
			Source: SourceOrganization})
	}
	return entries, nil
}

// PutReferences replaces the organization's repositories, each checked
// to be a repository with no tag or digest, and answers them as stored.
// A repository named twice is kept once.
func (s *Service) PutReferences(ctx context.Context, org grn.GRN, repositories []string) ([]string, error) {
	if len(repositories) > MaxReferences {
		return nil, errorx.New(errorx.KindInvalidArgument,
			"an organization adds at most "+strconv.Itoa(MaxReferences)+" plugin repositories")
	}
	kept := make([]string, 0, len(repositories))
	for _, raw := range repositories {
		ref, err := parse(raw)
		if err != nil {
			return nil, err
		}
		if ref.Tag != "" || ref.Digest != "" {
			return nil, errorx.New(errorx.KindInvalidArgument,
				"a plugin repository names no tag or digest: "+strconv.Quote(raw))
		}
		if !slices.Contains(kept, ref.Repository) {
			kept = append(kept, ref.Repository)
		}
	}
	if err := s.store.PutReferences(ctx, org, kept); err != nil {
		return nil, err
	}
	return kept, nil
}

// Versions answers the versions of the repository reference names, any
// tag or digest after it ignored, read as the organization reads it. A
// repository whose tags hold no built plugin is ErrNotPlugin, unless
// the read is the last one kept, stale.
func (s *Service) Versions(ctx context.Context, org grn.GRN, reference string) (string, pluginregistry.Listing, error) {
	ref, err := parse(reference)
	if err != nil {
		return "", pluginregistry.Listing{}, err
	}
	r, err := s.readerFor(ctx, org)
	if err != nil {
		return "", pluginregistry.Listing{}, err
	}
	listing, err := r.cache.Versions(ctx, ref.Repository)
	if err != nil {
		return "", pluginregistry.Listing{}, registryError(err, ref.Repository)
	}
	if len(listing.Versions) == 0 && !listing.Stale {
		return "", pluginregistry.Listing{}, errorx.Wrap(ErrNotPlugin, ref.Repository+" holds no built plugin")
	}
	return ref.Repository, listing, nil
}

// ResolvePlugin implements bot.PluginResolver: it reads the plugin tag
// names in repository as the organization reads it, so a declaration
// pins its digest and names it by its Feature's id.
func (s *Service) ResolvePlugin(ctx context.Context, org grn.GRN, repository, tag string) (bot.ResolvedPlugin, error) {
	r, err := s.readerFor(ctx, org)
	if err != nil {
		return bot.ResolvedPlugin{}, err
	}
	v, err := r.registry.Resolve(ctx, repository, tag)
	if err != nil {
		return bot.ResolvedPlugin{}, registryError(err, repository+":"+tag)
	}
	name := v.Config.Name
	if name == "" {
		name = v.Config.Feature.ID
	}
	if name == "" {
		name = pluginregistry.FeatureID(repository)
	}
	return bot.ResolvedPlugin{Ref: v.Ref(repository), Name: name, Version: tag}, nil
}

// parse reads a reference a person or a list gave.
func parse(raw string) (pluginregistry.Reference, error) {
	if len(raw) == 0 || len(raw) > maxReferenceLength {
		return pluginregistry.Reference{}, errorx.New(errorx.KindInvalidArgument,
			"a plugin reference is 1 to "+strconv.Itoa(maxReferenceLength)+" characters")
	}
	ref, err := pluginregistry.ParseReference(raw)
	if err != nil {
		return pluginregistry.Reference{}, errorx.New(errorx.KindInvalidArgument,
			"not an OCI reference, <registry>/<repository>[:tag]: "+strconv.Quote(raw))
	}
	return ref, nil
}

// registryError says what a read of what names failed on: a reference
// that is not a plugin is the caller's, and anything else the
// registry's, which cannot be reached or answered wrong.
func registryError(err error, what string) error {
	switch {
	case errors.Is(err, pluginregistry.ErrNotPlugin):
		return errorx.Wrap(ErrNotPlugin, what+" is not a built plugin")
	case errors.Is(err, errdef.ErrNotFound):
		return errorx.Wrap(ErrNotPlugin, what+" is not in its registry")
	case errors.Is(err, pluginregistry.ErrInvalidReference):
		return errorx.New(errorx.KindInvalidArgument, "not an OCI reference: "+strconv.Quote(what))
	case errorx.KindOf(err) == errorx.KindCanceled || errors.Is(err, context.Canceled):
		return errorx.Wrap(err, "read "+what, errorx.KindCanceled)
	}
	return errorx.Wrap(err, "read "+what+" from its registry", errorx.KindUnavailable)
}
