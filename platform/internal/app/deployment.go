package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/url"
	"slices"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ErrDeploymentNotFound answers an audience that names no deployment
// registered in the organization.
var ErrDeploymentNotFound = errorx.New(errorx.KindNotFound,
	"app: the audience names no deployment registered in the organization")

// Deployment is where an installed app runs: the URL of its server and
// the audience its server accepts tokens for. [ParseDeployments] is
// what makes one.
type Deployment struct {
	app      string
	server   string
	audience string
	level    int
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

// Deployments are the platform's deployments of its apps, at most one
// each, no two of one audience. They are the deployment's configuration
// and an organization holds those of the apps it has installed
// (ADR-0207). The zero value holds none.
type Deployments struct {
	byAudience map[string]Deployment
}

// ParseDeployments reads a JSON object from an app's slug to its
// "server" and "audience", and its "level" where it has one (0 to 2,
// none is 0). Empty input holds none. reserved names the
// audiences garam's own tokens are accepted for, which no deployment
// may take: a token signed for one would be accepted there.
func ParseDeployments(raw []byte, reserved ...string) (Deployments, error) {
	invalid := func(why string) (Deployments, error) {
		return Deployments{}, errorx.New(errorx.KindInvalidArgument, "app deployments: "+why)
	}
	if len(raw) == 0 {
		return Deployments{}, nil
	}
	var named map[string]struct {
		Server   string `json:"server"`
		Audience string `json:"audience"`
		Level    int    `json:"level"`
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
		parsed[d.Audience] = Deployment{app: slug, server: d.Server, audience: d.Audience, level: d.Level}
	}
	return Deployments{byAudience: parsed}, nil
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
