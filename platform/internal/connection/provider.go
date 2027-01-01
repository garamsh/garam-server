package connection

import (
	"bytes"
	"encoding/json"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/garamsh/garam-server/platform/internal/keyfile"
	"github.com/garamsh/garam/lib/errorx"
)

// providerIDPattern is a provider's id as a connection names it.
var providerIDPattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,62}[a-z0-9])?$`)

// Header is how a gateway sends a connection's access token: the
// header's name and the scheme before the token, empty for none.
type Header struct {
	Name   string `json:"name"`
	Scheme string `json:"scheme"`
}

// Provider is an app the deployment lets an organization connect by
// OAuth. Its client is the deployment's, or none where Registration
// names an RFC 7591 endpoint a client is registered at per connection.
type Provider struct {
	ID            string
	DisplayName   string
	Authorization string
	Token         string
	Revocation    string
	Registration  string
	ClientID      string
	ClientSecret  string
	Scopes        []string
	// Hosts are where a gateway sends the token; empty where MCP is set.
	Hosts  []string
	Header Header
	// MCP is the service's MCP server where garam calls it itself, and
	// then its token is handed to no gateway (ADR-0477 decision 1).
	MCP *MCPServer
	// Issuer is what an answer's `iss` is compared with.
	Issuer string
	// AccountField names, dot by dot, the member of the token endpoint's
	// answer that says which account was connected; empty where the
	// service names none.
	AccountField string
	// SameServiceAs are the other entries of the same service.
	SameServiceAs []string
	// PersonOnly is a service the deployment takes for work a person
	// asked for alone (ADR-0483).
	PersonOnly bool
	// EveryScope is a service that is asked for every permission it has,
	// whatever a bot goes on to use.
	EveryScope bool
}

// MCPServer is a service's MCP server, and the resource its token is
// for where the service asks for one (RFC 8707).
type MCPServer struct {
	URL      string `json:"url"`
	Resource string `json:"resource,omitempty"`
}

// providerConfig is a provider as the providers file writes it. The
// client secret is read from a file of its own, readable by its owner
// alone, so the providers file holds no secret.
type providerConfig struct {
	ID                    string     `json:"id"`
	DisplayName           string     `json:"displayName"`
	AuthorizationEndpoint string     `json:"authorizationEndpoint"`
	TokenEndpoint         string     `json:"tokenEndpoint"`
	RevocationEndpoint    string     `json:"revocationEndpoint,omitempty"`
	RegistrationEndpoint  string     `json:"registrationEndpoint,omitempty"`
	ClientID              string     `json:"clientId,omitempty"`
	ClientSecretFile      string     `json:"clientSecretFile,omitempty"`
	Scopes                []string   `json:"scopes,omitempty"`
	Hosts                 []string   `json:"hosts,omitempty"`
	MCPServer             *MCPServer `json:"mcpServer,omitempty"`
	Header                *Header    `json:"header,omitempty"`
	Issuer                string     `json:"issuer,omitempty"`
	AccountField          string     `json:"accountField,omitempty"`
	SameServiceAs         []string   `json:"sameServiceAs,omitempty"`
	PersonOnly            bool       `json:"personOnly,omitempty"`
	EveryScope            bool       `json:"everyScope,omitempty"`
}

// Providers is what the providers file names: where a provider sends
// the browser back, and the providers, by id.
type Providers struct {
	RedirectURL string
	List        []Provider
}

// LoadProviders reads the providers file at path, JSON of the form
// {"redirectUrl": "...", "providers": [providerConfig, ...]}. Every
// endpoint is https; a provider has a client id or a registration
// endpoint, and either an MCP server with an issuer or at least one
// host, never both; a personOnly one has an MCP server; entries of one
// service name each other; the header
// defaults to `Authorization: Bearer`.
func LoadProviders(path string) (Providers, error) {
	refuse := func(what string) error {
		return errorx.New(errorx.KindInvalidArgument, "the connection providers file: "+what)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return Providers{}, errorx.Wrap(err, "read the connection providers file", errorx.KindInvalidArgument)
	}
	var file struct {
		RedirectURL string           `json:"redirectUrl"`
		Providers   []providerConfig `json:"providers"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return Providers{}, errorx.Wrap(err, "read the connection providers file", errorx.KindInvalidArgument)
	}
	if !isHTTPS(file.RedirectURL) {
		return Providers{}, refuse("redirectUrl is an absolute https URL")
	}
	out := Providers{RedirectURL: file.RedirectURL}
	seen := map[string]bool{}
	for _, c := range file.Providers {
		if !providerIDPattern.MatchString(c.ID) || seen[c.ID] {
			return Providers{}, refuse("each provider has an id of its own, 1 to 64 lower-case letters, digits and hyphens")
		}
		seen[c.ID] = true
		p := Provider{ID: c.ID, DisplayName: c.DisplayName, Authorization: c.AuthorizationEndpoint,
			Token: c.TokenEndpoint, Revocation: c.RevocationEndpoint, Registration: c.RegistrationEndpoint,
			ClientID: c.ClientID, Scopes: c.Scopes, Hosts: c.Hosts, Header: Header{Name: "Authorization", Scheme: "Bearer"},
			MCP: c.MCPServer, Issuer: c.Issuer, AccountField: c.AccountField, SameServiceAs: c.SameServiceAs,
			PersonOnly: c.PersonOnly, EveryScope: c.EveryScope}
		if p.DisplayName == "" {
			p.DisplayName = p.ID
		}
		if c.Header != nil {
			p.Header = *c.Header
		}
		if !isHTTPS(p.Authorization) || !isHTTPS(p.Token) ||
			(p.Revocation != "" && !isHTTPS(p.Revocation)) || (p.Registration != "" && !isHTTPS(p.Registration)) {
			return Providers{}, refuse("the provider " + c.ID + " names an endpoint that is not an absolute https URL")
		}
		if p.ClientID == "" && p.Registration == "" {
			return Providers{}, refuse("the provider " + c.ID + " names neither a clientId nor a registrationEndpoint")
		}
		if (len(p.Hosts) == 0) == (p.MCP == nil) {
			return Providers{}, refuse("the provider " + c.ID + " names either hosts its token is sent to or an mcpServer")
		}
		// A gateway holds the token of a service garam does not call,
		// and garam sees no run of what it sends.
		if p.PersonOnly && p.MCP == nil {
			return Providers{}, refuse("the provider " + c.ID + " is personOnly, so it names an mcpServer")
		}
		if p.Header.Name == "" {
			return Providers{}, refuse("the provider " + c.ID + " names a header with no name")
		}
		if p.MCP != nil && (!isHTTPS(p.MCP.URL) || (p.MCP.Resource != "" && !isResource(p.MCP.Resource)) || p.Issuer == "") {
			return Providers{}, refuse("the provider " + c.ID + " has an mcpServer, so its url is an absolute https URL, " +
				"its resource an absolute URI with no fragment, and it names its issuer")
		}
		if c.ClientSecretFile != "" {
			secret, err := keyfile.Read(c.ClientSecretFile)
			if err != nil {
				return Providers{}, errorx.Wrap(err, "the provider "+c.ID+"'s client secret file", errorx.KindInvalidArgument)
			}
			p.ClientSecret = strings.TrimSpace(string(secret))
		}
		out.List = append(out.List, p)
	}
	if !namedBothWays(out.List) {
		return Providers{}, refuse("each sameServiceAs names another provider that names it back")
	}
	if !personOnlyBothWays(out.List) {
		return Providers{}, refuse("a personOnly provider's sameServiceAs names personOnly providers alone")
	}
	return out, nil
}

// namedBothWays reports whether every sameServiceAs names another
// provider of list that names it back.
func namedBothWays(list []Provider) bool {
	byID := map[string]Provider{}
	for _, p := range list {
		byID[p.ID] = p
	}
	for _, p := range list {
		for _, id := range p.SameServiceAs {
			if id == p.ID || !slices.Contains(byID[id].SameServiceAs, p.ID) {
				return false
			}
		}
	}
	return true
}

// personOnlyBothWays reports whether every provider that shares its
// service with a personOnly one is personOnly too, so that no other way
// to the service serves work no person asked for.
func personOnlyBothWays(list []Provider) bool {
	byID := map[string]Provider{}
	for _, p := range list {
		byID[p.ID] = p
	}
	for _, p := range list {
		for _, id := range p.SameServiceAs {
			if p.PersonOnly && !byID[id].PersonOnly {
				return false
			}
		}
	}
	return true
}

// isResource reports whether s can name a resource (RFC 8707 §2).
func isResource(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.IsAbs() && u.Fragment == ""
}

// isHTTPS reports whether s is an absolute https URL with a host.
func isHTTPS(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != ""
}
