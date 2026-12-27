package cli

import (
	"log/slog"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam/lib/errorx"
)

// identityIssuer reads GARAM_IDENTITY_ISSUER and the signing key and
// builds garam's OIDC issuer (ADR-0141). It returns nil, and the
// operations that serve the issuer register nothing, when either is
// unset: the issuer is off with no key, and the key is the one the
// policy delivery signs with, so a deployment that sets it for that
// alone has no issuer. An issuer set with no key is logged rather than
// refused for the same reason, since the key's absence is the setting
// that says off.
//
// The policy service trusts one issuer, so a deployment that names both
// this identity and GARAM_POLICY_TOKEN_ISSUER names the same one
// (ADR-0129 item 3): the two set and different is refused here, before
// the key is read.
func identityIssuer(sessions identity.Sessions, logger *slog.Logger, extra ...identity.Option) (*identity.Issuer, error) {
	raw, keyFile := envOr(envIdentityIssuer, ""), envOr(envPolicySigningKeyFile, "")
	if raw == "" {
		return nil, nil
	}
	if feed := envOr(envPolicyTokenIssuer, ""); feed != "" && feed != raw {
		return nil, errorx.New(errorx.KindInvalidArgument,
			string(envIdentityIssuer)+" and "+string(envPolicyTokenIssuer)+" are both set and differ: the policy service trusts one issuer")
	}
	if keyFile == "" {
		logger.Warn(string(envIdentityIssuer) + " is set and " + string(envPolicySigningKeyFile) +
			" is not, so the issuer is off")
		return nil, nil
	}
	issuer, err := identity.ParseIssuer(raw)
	if err != nil {
		return nil, errorx.Wrap(err, string(envIdentityIssuer))
	}
	// The identity of the machine listener's tokens is another name,
	// and a token of one must never verify as the other (ADR-0141
	// item 7).
	if issuer == envOr(envMachineIssuer, "") {
		return nil, errorx.New(errorx.KindInvalidArgument,
			string(envIdentityIssuer)+" is not "+string(envMachineIssuer))
	}
	key, err := signer.LoadKey(keyFile)
	if err != nil {
		return nil, errorx.Wrap(err, string(envPolicySigningKeyFile))
	}
	second, err := identitySecondKey()
	if err != nil {
		return nil, err
	}
	return identity.NewIssuer(issuer, key, sessions, nil, append(second, extra...)...)
}

// ownHosts are the hosts a Listed organization's bots reach beside its
// botHosts (ADR-0431 decision 4): those garam's own issuers name and
// those of the servers its apps run on (GARAM_APP_DEPLOYMENTS). Both
// serve processes read the same values, so what one refuses the other
// leaves out.
func ownHosts() ([]string, error) {
	var hosts []string
	for _, name := range []envName{envIdentityIssuer, envMachineIssuer} {
		if u, err := url.Parse(envOr(name, "")); err == nil && u.Hostname() != "" {
			hosts = append(hosts, u.Hostname())
		}
	}
	deployments, err := app.ParseDeployments([]byte(envOr(envAppDeployments, "")))
	if err != nil {
		return nil, errorx.Wrap(err, string(envAppDeployments))
	}
	return append(hosts, deployments.Hosts()...), nil
}

// identityClients reads GARAM_IDENTITY_CLIENTS, the public clients the
// issuer serves the authorization code flow to (garam ADR 0340), and
// answers the option that registers them over the stores given. Unset
// registers none, and the authorization endpoint then refuses every
// request as an unknown client.
func identityClients(codes authn.AuthorizationCodeStore, refresher identity.Refresher,
	users identity.Users) ([]identity.Option, error) {
	clients, err := registeredClients()
	if err != nil || clients == nil {
		return nil, err
	}
	return []identity.Option{identity.WithClients(clients, codes, refresher, users)}, nil
}

// registeredClients reads GARAM_IDENTITY_CLIENTS; unset answers none.
func registeredClients() ([]identity.Client, error) {
	raw := envOr(envIdentityClients, "")
	if raw == "" {
		return nil, nil
	}
	clients, err := identity.ParseClients([]byte(raw))
	if err != nil {
		return nil, errorx.Wrap(err, string(envIdentityClients))
	}
	return clients, nil
}

// maxChatSessionTTL is the sessions' lifetime at and above which no
// chat client is served: the key a browser holds for chat is taken
// back with its session, and ADR 0460 has that happen inside 30 days.
const maxChatSessionTTL = 30 * 24 * time.Hour

// checkChatSessionTTL refuses a chat client registered beside a
// session lifetime of maxChatSessionTTL or more (ADR 0460).
func checkChatSessionTTL(ttl time.Duration) error {
	clients, err := registeredClients()
	if err != nil {
		return err
	}
	for _, c := range clients {
		if c.Kind == identity.ClientChat && ttl >= maxChatSessionTTL {
			return errorx.New(errorx.KindInvalidArgument, string(envSessionTTL)+
				" is 30 days or more, which no chat client of "+string(envIdentityClients)+" is served with")
		}
	}
	return nil
}

// chatSignOutPath is the sign-out of the chat's origin.
const chatSignOutPath = "/auth/sign-out"

// chatSignOutAddress is chatSignOutPath at the origin of the registered
// chat client; empty where none is. A session does not say which client
// opened it, nor on which of its origins, so more than one chat client
// is refused, and one with more than one origin.
func chatSignOutAddress() (string, error) {
	clients, err := registeredClients()
	if err != nil {
		return "", err
	}
	address := ""
	for _, c := range clients {
		if c.Kind != identity.ClientChat {
			continue
		}
		if address != "" {
			return "", errorx.New(errorx.KindInvalidArgument,
				string(envIdentityClients)+" registers more than one chat client")
		}
		origin := ""
		for _, uri := range c.RedirectURIs {
			one, err := originOf(uri)
			if err != nil {
				return "", err
			}
			if origin != "" && one != origin {
				return "", errorx.New(errorx.KindInvalidArgument, string(envIdentityClients)+
					" registers a chat client with redirect URIs of more than one origin")
			}
			origin = one
		}
		address = origin + chatSignOutPath
	}
	return address, nil
}

// consoleClientID is the id the console is registered under, as the
// chart and the local stack write it.
const consoleClientID = "console"

// consoleOrigin is the origin of the registered console, as a browser
// writes it in Origin; empty where no console is registered.
func consoleOrigin() (string, error) {
	clients, err := registeredClients()
	if err != nil {
		return "", err
	}
	for _, c := range clients {
		if c.ID != consoleClientID || len(c.RedirectURIs) == 0 {
			continue
		}
		return originOf(c.RedirectURIs[0])
	}
	return "", nil
}

// nativeClientIDs is the ids of the registered native clients: the
// names a session of the CLI's device grant never carries as its own
// (ADR-0370).
func nativeClientIDs() ([]string, error) {
	clients, err := registeredClients()
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, c := range clients {
		if c.Kind == identity.ClientNative {
			ids = append(ids, c.ID)
		}
	}
	return ids, nil
}

// identitySecondKey reads the key the issuer publishes beside its
// signing key while that key is replaced (ADR-0334):
// GARAM_IDENTITY_SECOND_KEY_FILE names it, and
// GARAM_IDENTITY_SECOND_KEY_UNTIL, an RFC 3339 time, is when it leaves
// the key set and its tokens are refused. The file alone is the key
// that signs next, published with no end; the time with no file is
// refused, since it would end nothing. Neither set is no second key.
func identitySecondKey() ([]identity.Option, error) {
	file, rawUntil := envOr(envIdentitySecondKeyFile, ""), envOr(envIdentitySecondKeyUntil, "")
	if file == "" {
		if rawUntil != "" {
			return nil, errorx.New(errorx.KindInvalidArgument,
				string(envIdentitySecondKeyUntil)+" is set and "+string(envIdentitySecondKeyFile)+" is not")
		}
		return nil, nil
	}
	var until time.Time
	if rawUntil != "" {
		parsed, err := time.Parse(time.RFC3339, rawUntil)
		if err != nil {
			return nil, errorx.Wrap(err, string(envIdentitySecondKeyUntil)+": an RFC 3339 time", errorx.KindInvalidArgument)
		}
		until = parsed
	}
	key, err := signer.LoadKey(file)
	if err != nil {
		return nil, errorx.Wrap(err, string(envIdentitySecondKeyFile))
	}
	return []identity.Option{identity.WithSecondKey(key, until)}, nil
}

// The machine listener serves introspection beside its token endpoint,
// at the same origin and prefix.
const (
	machineTokenPath      = "/oauth/token"
	introspectionPathTail = "/oauth/introspect"
	clusterRotationPath   = "/cluster-connection/v1alpha1/clusters/self/keys"
)

// identityServiceKeys answers where each platform app's public keys
// are read from: the URL GARAM_IDENTITY_SERVICE_JWKS_URLS names for its
// slug, and for a slug with none the file
// GARAM_IDENTITY_SERVICE_KEYS_FILE names. It returns nil where both are
// unset, and then no installation can authenticate by an app's key. The
// file is read and parsed at start, which refuses one that does not
// parse, and again on every authentication (ADR-0129 item 2). No URL
// is asked at start, so an app may start after garam.
func identityServiceKeys(logger *slog.Logger) (identity.KeySource, error) {
	var fromFile identity.KeySource
	if file := envOr(envIdentityServiceKeysFile, ""); file != "" {
		raw, err := os.ReadFile(file)
		if err != nil {
			return nil, errorx.Wrap(err, string(envIdentityServiceKeysFile), errorx.KindInvalidArgument)
		}
		if _, err := identity.ParseServiceKeys(raw); err != nil {
			return nil, errorx.Wrap(err, string(envIdentityServiceKeysFile))
		}
		fromFile = identity.KeysFile(file)
	}
	raw := envOr(envIdentityServiceJWKSURLs, "")
	if raw == "" {
		return fromFile, nil
	}
	urls, err := identity.ParseJWKSURLs([]byte(raw))
	if err != nil {
		return nil, errorx.Wrap(err, string(envIdentityServiceJWKSURLs))
	}
	return identity.NewJWKSKeys(identity.JWKSConfig{URLs: urls, Other: fromFile, Logger: logger}), nil
}

// clusterRouteURLs derives the absolute URLs of the cluster-connection
// route at path that a signed request names as aud: the key rotation
// route (ROT-1) and the workload identity route (WID-2). They are the
// one beside the configured token URL, and the one under issuer, which
// a caller that reaches this listener by that name signs (ADR-0214). A
// token URL of another shape serves neither route.
func clusterRouteURLs(tokenURL, issuer, path string) []string {
	origin, ok := strings.CutSuffix(tokenURL, machineTokenPath)
	if !ok {
		return nil
	}
	urls := []string{origin + path}
	if issuer != "" && issuer != origin {
		urls = append(urls, issuer+path)
	}
	return urls
}

// introspectionURL derives the introspection URL from the machine
// token endpoint: one listener serves both, and it is the token URL
// with its /oauth/token replaced by /oauth/introspect. No assertion
// names it now; the call holds the token URL to that shape.
func introspectionURL(tokenURL string) (string, error) {
	origin, ok := strings.CutSuffix(tokenURL, machineTokenPath)
	if !ok {
		return "", errorx.New(errorx.KindInvalidArgument,
			string(envMachineTokenURL)+" ends in "+machineTokenPath+" where "+string(envIdentityServiceKeysFile)+
				" or "+string(envIdentityServiceJWKSURLs)+" is set")
	}
	return origin + introspectionPathTail, nil
}

// originOf is the origin of a client's redirect URI, as a browser writes
// it in Origin.
func originOf(uri string) (string, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return "", errorx.Wrap(err, string(envIdentityClients))
	}
	host := strings.ToLower(u.Host)
	// A browser leaves a scheme's own port out.
	if port := u.Port(); u.Scheme == "https" && port == "443" || u.Scheme == "http" && port == "80" {
		host = strings.TrimSuffix(host, ":"+port)
	}
	return u.Scheme + "://" + host, nil
}
