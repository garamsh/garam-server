package connection

import (
	"bytes"
	"encoding/json"
	"net/url"
	"os"
	"regexp"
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
	Hosts         []string
	Header        Header
}

// providerConfig is a provider as the providers file writes it. The
// client secret is read from a file of its own, readable by its owner
// alone, so the providers file holds no secret.
type providerConfig struct {
	ID                    string   `json:"id"`
	DisplayName           string   `json:"displayName"`
	AuthorizationEndpoint string   `json:"authorizationEndpoint"`
	TokenEndpoint         string   `json:"tokenEndpoint"`
	RevocationEndpoint    string   `json:"revocationEndpoint,omitempty"`
	RegistrationEndpoint  string   `json:"registrationEndpoint,omitempty"`
	ClientID              string   `json:"clientId,omitempty"`
	ClientSecretFile      string   `json:"clientSecretFile,omitempty"`
	Scopes                []string `json:"scopes,omitempty"`
	Hosts                 []string `json:"hosts"`
	Header                *Header  `json:"header,omitempty"`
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
// endpoint, and at least one host; the header defaults to
// `Authorization: Bearer`.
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
			ClientID: c.ClientID, Scopes: c.Scopes, Hosts: c.Hosts, Header: Header{Name: "Authorization", Scheme: "Bearer"}}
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
		if len(p.Hosts) == 0 || p.Header.Name == "" {
			return Providers{}, refuse("the provider " + c.ID + " names no host its token is sent to, or a header with no name")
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
	return out, nil
}

// isHTTPS reports whether s is an absolute https URL with a host.
func isHTTPS(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != ""
}
