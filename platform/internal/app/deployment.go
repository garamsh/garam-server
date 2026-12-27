package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/url"
	"slices"
	"strings"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ErrDeploymentNotFound answers an audience that names no deployment
// registered in the organization.
var ErrDeploymentNotFound = errorx.New(errorx.KindNotFound,
	"app: the audience names no deployment registered in the organization")

// Deployment is where an installed app runs: the URL of its server,
// the audience its server accepts tokens for and what a bot may do
// there. [ParseDeployments] is what makes one.
type Deployment struct {
	app      string
	server   string
	audience string
	level    int
	scope    []string
}

// The levels a deployment handles a bot's token at (ADR-0374 decision
// 6): one that reads neither `act` nor `cnf`, one that reads `act`, and
// one that also checks the key `cnf` binds the token to and asks the
// policy service with the actor. A deployment that says none is
// [LevelUnaware].
const (
	LevelUnaware = 0
	LevelActor   = 1
	LevelBound   = 2
)

// App is the slug of the app deployed.
func (d Deployment) App() string { return d.app }

// Server is the https URL of the deployment's server.
func (d Deployment) Server() string { return d.server }

// Audience is the aud a token for the deployment carries.
func (d Deployment) Audience() string { return d.audience }

// Level is how the deployment handles a bot's token, one of
// [LevelUnaware], [LevelActor] and [LevelBound].
func (d Deployment) Level() int { return d.level }

// Scope are the app's actions a cluster's bot may hold a token for at
// the deployment (ADR-0431 decision 5). None offers no service.
func (d Deployment) Scope() []string { return slices.Clone(d.scope) }

// botUnaskable is every catalogue action no bot's token carries,
// named one by one (ADR-0407). A token's scope is what may be asked and
// a service may decide a bot's call as its owner's, so an action listed
// here stays the owner's own.
var botUnaskable = []string{"codehub:repo.secrets"}

// BotMayAsk reports whether a bot's token may carry action in its
// scope. It says nothing of whether the catalogue holds action.
func BotMayAsk(action string) bool {
	return !slices.Contains(botUnaskable, action)
}

// maxScope is the most actions a deployment's scope holds, as interface
// 1 bounds a service's.
const maxScope = 32

// Deployments are the platform's deployments of its apps, at most one
// each, no two of one audience. They are the deployment's configuration
// and an organization holds those of the apps it has installed
// (ADR-0207). The zero value holds none.
type Deployments struct {
	byAudience map[string]Deployment
}

// ParseDeployments reads a JSON object from an app's slug to its
// "server" and "audience", its "level" where it has one (0 to 2, none
// is 0) and its "scope" where a bot may name it as a service: 1 to 32
// of the app's actions, each once, none a bot may not ask and only at
// [LevelBound]: a cluster's bot is its organization's, which no lower
// level is signed a token for. Empty input holds none. reserved
// names the audiences garam's own tokens are accepted for, which no
// deployment may take: a token signed for one would be accepted there.
func ParseDeployments(raw []byte, reserved ...string) (Deployments, error) {
	invalid := func(why string) (Deployments, error) {
		return Deployments{}, errorx.New(errorx.KindInvalidArgument, "app deployments: "+why)
	}
	if len(raw) == 0 {
		return Deployments{}, nil
	}
	var named map[string]struct {
		Server   string    `json:"server"`
		Audience string    `json:"audience"`
		Level    int       `json:"level"`
		Scope    *[]string `json:"scope"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&named); err != nil {
		return invalid("not a JSON object from an app's slug to its server and audience: " + err.Error())
	}
	if _, err := dec.Token(); err != io.EOF {
		return invalid("text after the object")
	}
	parsed := make(map[string]Deployment, len(named))
	for slug, d := range named {
		if _, err := AppGRN(grn.RootOwner, slug); err != nil {
			return invalid("not an app's slug: " + slug)
		}
		u, err := url.Parse(d.Server)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
			u.RawQuery != "" || u.Fragment != "" {
			return invalid(slug + ": server is an https URL with a host and no user, query or fragment")
		}
		if d.Level < LevelUnaware || d.Level > LevelBound {
			return invalid(slug + ": level is 0, 1 or 2")
		}
		if d.Audience == "" || slices.Contains(reserved, d.Audience) {
			return invalid(slug + ": audience is empty or one garam's own tokens are accepted for")
		}
		if other, taken := parsed[d.Audience]; taken {
			return invalid("one audience names two deployments: " + other.app + " and " + slug)
		}
		var scope []string
		if d.Scope != nil {
			scope = *d.Scope
			if !isScopeOf(slug, scope) {
				return invalid(slug + ": scope is 1 to 32 of the app's actions, each once")
			}
			if i := slices.IndexFunc(scope, func(name string) bool { return !BotMayAsk(name) }); i >= 0 {
				return invalid(slug + ": scope holds " + scope[i] + ", which no bot's token carries")
			}
			if d.Level < LevelBound {
				return invalid(slug + ": a scope takes level 2: a cluster's bot is its organization's, " +
					"and no lower level is signed a token for an organization")
			}
		}
		parsed[d.Audience] = Deployment{app: slug, server: d.Server, audience: d.Audience, level: d.Level,
			scope: scope}
	}
	return Deployments{byAudience: parsed}, nil
}

// isScopeOf reports whether scope is 1 to maxScope distinct actions
// the catalogue holds under the app slug.
func isScopeOf(slug string, scope []string) bool {
	known := map[string]bool{}
	for _, action := range grn.Actions() {
		known[action.Name] = strings.HasPrefix(action.Name, slug+":")
	}
	for _, name := range scope {
		if !known[name] {
			return false
		}
		known[name] = false
	}
	return len(scope) > 0 && len(scope) <= maxScope
}

// LiveInstallations answers whether an installation stands.
type LiveInstallations interface {
	// IsInstallationLive reports whether there is an installation under
	// g that is not revoked.
	IsInstallationLive(ctx context.Context, g grn.GRN) (bool, error)
}

// Hosts are the hosts of the deployments' servers, in order.
func (d Deployments) Hosts() []string {
	var hosts []string
	for _, deployment := range d.byAudience {
		// ParseDeployments admitted the server as a URL with a host.
		if u, err := url.Parse(deployment.server); err == nil {
			hosts = append(hosts, u.Hostname())
		}
	}
	slices.Sort(hosts)
	return slices.Compact(hosts)
}

// Offered answers the deployment of the app slug where it gives a bot a
// scope and orgGRN holds a live installation of the app, and
// ErrDeploymentNotFound otherwise.
func (d Deployments) Offered(ctx context.Context, installations LiveInstallations,
	orgGRN grn.GRN, slug string) (Deployment, error) {
	for audience, deployment := range d.byAudience {
		if deployment.app == slug && len(deployment.scope) > 0 {
			return d.Registered(ctx, installations, orgGRN, audience)
		}
	}
	return Deployment{}, ErrDeploymentNotFound
}

// Registered answers the deployment of audience where orgGRN holds a
// live installation of its app, and ErrDeploymentNotFound otherwise.
func (d Deployments) Registered(ctx context.Context, installations LiveInstallations,
	orgGRN grn.GRN, audience string) (Deployment, error) {
	found, ok := d.byAudience[audience]
	if !ok {
		return Deployment{}, ErrDeploymentNotFound
	}
	g, err := InstallationGRN(orgGRN, found.app)
	if err != nil {
		return Deployment{}, err
	}
	live, err := installations.IsInstallationLive(ctx, g)
	if err != nil {
		return Deployment{}, err
	}
	if !live {
		return Deployment{}, ErrDeploymentNotFound
	}
	return found, nil
}
