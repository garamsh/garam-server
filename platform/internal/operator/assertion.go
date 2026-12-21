package operator

import (
	"bytes"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-jose/go-jose/v4"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The `typ` values of an assertion's protected header. An operator's
// is TypeJWT alone. An installation's may also be TypeClientAuth,
// the type RFC 10070 §4 gives a client authentication assertion.
const (
	TypeJWT        = "JWT"
	TypeClientAuth = "client-authentication+jwt"
)

// AssertionContractVersion is the contract the private_key_jwt
// exchange serves under (ADR-0102), stamped on its answer.
const AssertionContractVersion = "machine-token.v2"

// The fixed parameter values of the client credentials request
// (ADR-0102, RFC 7523).
const (
	GrantTypeClientCredentials = "client_credentials"
	ClientAssertionTypeJWT     = "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"
)

// The time bounds an assertion is held to (ADR-0102): its lifetime,
// exp less iat, and the skew allowed against the database's clock.
const (
	MaxAssertionLifetime = 60 * time.Second
	AssertionClockSkew   = 30 * time.Second
)

// The bounds on an assertion's jti (ADR-0102): at least 128 bits in
// base64url, at most 128 characters.
const (
	minJTILength = 22
	maxJTILength = 128
)

// The bounds on the exchanges one process answers (ADR-0102), per
// ExchangeWindow, each over at most TrackedClients keys at once:
//
//   - ExchangesPerSource per client address, counted before anything
//     is read, so a flood from one address is refused without holding
//     back any other address;
//   - ExchangesPerClient per operator, counted once the assertion
//     verified, so only the holder spends it and a stranger knowing
//     the GRN cannot lock the operator out.
//
// An operator exchanges about once in forty minutes, so ten covers its
// retries with backoff, and sixty per address covers many operators
// behind one egress. They are per replica: N replicas answer N times
// as many.
const (
	ExchangesPerSource = 60
	ExchangesPerClient = 10
	ExchangeWindow     = time.Minute
	TrackedClients     = 10000
)

// The bounds on the keys one process issues (ADR-0102): per operator
// and in all, per KeyIssuanceWindow. Generating a 3072-bit RSA key is
// the costliest thing a member can ask of the browser-facing listener.
const (
	KeyIssuancesPerOperator = 3
	KeyIssuancesPerProcess  = 30
	KeyIssuanceWindow       = time.Minute
)

// MaxAssertionLength bounds the compact JWT read before anything is
// parsed. An RS256 assertion over a 4096-bit key with the claims this
// profile reads is well under it.
const MaxAssertionLength = 8 << 10

// ErrClientInvalid refuses an assertion that authenticates no operator:
// malformed, unsigned by a live key of the named registration, naming
// another identity or audience, outside its time bounds, or a replay
// (ADR-0102). They are one refusal, so the answer reveals nothing about
// which registrations or keys exist.
var ErrClientInvalid = errorx.New(errorx.KindUnauthenticated, "client authentication failed")

// ErrAssertionProfileUnavailable refuses the exchange where no token
// endpoint URL is configured: no assertion can name an audience garam
// would accept (ADR-0102).
var ErrAssertionProfileUnavailable = errorx.New(errorx.KindUnavailable,
	"the private_key_jwt profile is not configured: GARAM_MACHINE_TOKEN_URL is unset")

// ReasonKeyIssuanceUnconfigured is the reason a key issuance refusal
// carries where no token endpoint URL is configured (api/openapi.yaml
// `Error.reason`).
const ReasonKeyIssuanceUnconfigured = "key_issuance_unconfigured"

// ErrKeyIssuanceUnconfigured refuses issuing a key where no token
// endpoint URL is configured. It is a standing state of the deployment
// rather than a fault, so it is a failed precondition, and its reason
// tells it apart from the route's other 409s.
var ErrKeyIssuanceUnconfigured = errorx.NewWithReason(
	errorx.KindFailedPrecondition,
	errorx.Reason{Code: ReasonKeyIssuanceUnconfigured},
	"no operator key is issued: GARAM_MACHINE_TOKEN_URL is unset")

// ParseTokenEndpoint reads the configured token endpoint URL: empty,
// which serves no assertion exchange, or an absolute https URL with a
// host and no user information, query or fragment (ADR-0102). It
// answers raw unchanged, because an assertion's aud is compared with
// it byte for byte.
func ParseTokenEndpoint(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errorx.Wrap(err, "token endpoint", errorx.KindInvalidArgument)
	}
	if u.Scheme != "https" || u.Host == "" || u.User != nil || u.Opaque != "" ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") {
		return "", errorx.New(errorx.KindInvalidArgument,
			"token endpoint: an absolute https URL with no user information, query or fragment")
	}
	return raw, nil
}

var (
	compactJWT = regexp.MustCompile(`^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$`)
	base64URL  = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	numericInt = regexp.MustCompile(`^[0-9]{1,15}$`)
)

// allowedHeader is every protected header member an assertion may
// carry (ADR-0102). Anything else — jwk, jku, x5u, x5c, crit — refuses,
// so no caller-supplied member chooses verification material.
var allowedHeader = map[string]bool{"alg": true, "kid": true, "typ": true}

// ClientAssertion is a compact JWT read far enough to name the key it
// claims to be signed by, and not yet verified: nothing it says is
// trusted until [ClientAssertion.Verify] answers.
type ClientAssertion struct {
	signed  *jose.JSONWebSignature
	kid     string
	typ     string
	payload []byte
}

// ParseClientAssertion reads compact as an assertion of this profile:
// three base64url segments, a protected header holding alg RS256, a
// kid and typ JWT and nothing else, and a JSON object payload, none of
// whose objects repeats a member. Anything else is ErrClientInvalid.
func ParseClientAssertion(compact string) (*ClientAssertion, error) {
	return parseAssertion(compact, MaxAssertionLength, TypeJWT)
}

// ParseServiceAssertion reads compact as [ParseClientAssertion] does,
// for an installation: its typ is JWT or client-authentication+jwt
// (RFC 10070 §4). Which audience goes with which typ is
// [ClientAssertion.VerifyService]'s to decide.
func ParseServiceAssertion(compact string) (*ClientAssertion, error) {
	return parseAssertion(compact, MaxAssertionLength, TypeJWT, TypeClientAuth)
}

// ParseSignedRequest reads compact as [ParseClientAssertion] does, for
// a signed request whose typ is the one given: a connected cluster's
// key rotation signs two (ADR-0184 decision 6).
func ParseSignedRequest(compact, typ string) (*ClientAssertion, error) {
	return parseAssertion(compact, MaxAssertionLength, typ)
}

// ParseSignedRequestWithin is [ParseSignedRequest] for a request whose
// payload carries more than a key's thumbprint, bounded at maxLength
// bytes rather than [MaxAssertionLength]: a cluster's workload identity
// carries up to eight public keys.
func ParseSignedRequestWithin(compact, typ string, maxLength int) (*ClientAssertion, error) {
	return parseAssertion(compact, maxLength, typ)
}

func parseAssertion(compact string, maxLength int, types ...string) (*ClientAssertion, error) {
	if len(compact) > maxLength || !compactJWT.MatchString(compact) {
		return nil, ErrClientInvalid
	}
	segments := strings.Split(compact, ".")
	header, err := strictSegment(segments[0])
	if err != nil {
		return nil, err
	}
	payload, err := base64.RawURLEncoding.Strict().DecodeString(segments[1])
	if err != nil {
		return nil, ErrClientInvalid
	}
	if _, err := strictObject(payload); err != nil {
		return nil, err
	}
	for name := range header {
		if !allowedHeader[name] {
			return nil, ErrClientInvalid
		}
	}
	typ := stringMember(header, "typ")
	if stringMember(header, "alg") != KeyAlgorithm || !slices.Contains(types, typ) {
		return nil, ErrClientInvalid
	}
	kid := stringMember(header, "kid")
	if kid == "" || !base64URL.MatchString(kid) {
		return nil, ErrClientInvalid
	}
	signed, err := jose.ParseSignedCompact(compact, []jose.SignatureAlgorithm{jose.RS256})
	if err != nil {
		return nil, ErrClientInvalid
	}
	return &ClientAssertion{signed: signed, kid: kid, typ: typ, payload: payload}, nil
}

// KID returns the key the assertion claims to be signed by. It selects
// a key within the client's registration and proves nothing alone.
func (a *ClientAssertion) KID() string { return a.kid }

// VerifiedAssertion is an assertion whose signature and identity held:
// what an exchange admits under its replay and time checks.
type VerifiedAssertion struct {
	// KeyID is the row of the key that verified it.
	KeyID    int64
	Operator grn.GRN
	JTI      string
	// IssuedAt, ExpiresAt and NotBefore are the claims as stated; the
	// time bounds are checked against the database's clock when the
	// exchange is admitted, by [VerifiedAssertion.Timely].
	IssuedAt  time.Time
	ExpiresAt time.Time
	NotBefore *time.Time
}

// Verify checks the signature with key, which the caller selected by
// [ClientAssertion.KID] within client's registration, and the claims
// against client and the token endpoint: iss and sub both client, aud
// one string endpoint accepts ([TokenEndpoint.Accepts]), integer iat
// and exp at most MaxAssertionLifetime apart, an nbf no later than exp,
// and a bounded base64url jti. Anything else is ErrClientInvalid.
func (a *ClientAssertion) Verify(key Key, client grn.GRN, endpoint TokenEndpoint) (VerifiedAssertion, error) {
	return a.verify(key, client, func(aud, typ string) bool {
		return endpoint.Accepts(aud) && typ == TypeJWT
	})
}

// VerifyService verifies as [ClientAssertion.Verify] does for a service
// principal, under either typ: aud the one string that is issuer,
// garam's issuer identifier (GARAM_IDENTITY_ISSUER, RFC 10070 §4), or
// one endpoint accepts. A route that is not the token endpoint passes
// the zero endpoint. An aud naming two, any other audience, and an aud
// that is not one string are refused. An empty issuer names nothing.
func (a *ClientAssertion) VerifyService(key Key, client grn.GRN, issuer string, endpoint TokenEndpoint) (VerifiedAssertion, error) {
	return a.verify(key, client, func(aud, _ string) bool {
		return (issuer != "" && aud == issuer) || endpoint.Accepts(aud)
	})
}

// VerifyRequest verifies a request [ParseSignedRequest] read as
// [ClientAssertion.Verify] verifies an assertion, with aud one of
// auds, and refuses it unless each claim in want is that string. No
// auds accepts nothing.
func (a *ClientAssertion) VerifyRequest(key Key, client grn.GRN, auds []string, want map[string]string) (VerifiedAssertion, error) {
	verified, err := a.verify(key, client, func(got, _ string) bool {
		return got != "" && slices.Contains(auds, got)
	})
	if err != nil {
		return VerifiedAssertion{}, err
	}
	// The payload is the one the signature covered: verify compared it.
	claims, err := strictObject(a.payload)
	if err != nil {
		return VerifiedAssertion{}, err
	}
	for name, value := range want {
		if stringMember(claims, name) != value {
			return VerifiedAssertion{}, ErrClientInvalid
		}
	}
	return verified, nil
}

// Claim answers the payload's member name as it was signed, nil where
// the payload has none. It is read only once [ClientAssertion.VerifyRequest]
// answered nil, since before that nothing vouches for the payload.
func (a *ClientAssertion) Claim(name string) json.RawMessage {
	claims, err := strictObject(a.payload)
	if err != nil {
		return nil
	}
	return claims[name]
}

func (a *ClientAssertion) verify(key Key, client grn.GRN, audience func(aud, typ string) bool) (VerifiedAssertion, error) {
	if key.Operator != client || key.KID != a.kid || key.Algorithm != KeyAlgorithm {
		return VerifiedAssertion{}, ErrClientInvalid
	}
	if !supportedKey(key.Public) {
		return VerifiedAssertion{}, ErrClientInvalid
	}
	payload, err := a.signed.Verify(key.Public)
	if err != nil || !bytes.Equal(payload, a.payload) {
		return VerifiedAssertion{}, ErrClientInvalid
	}
	claims, err := strictObject(payload)
	if err != nil {
		return VerifiedAssertion{}, err
	}
	identity := client.String()
	if stringMember(claims, "iss") != identity || stringMember(claims, "sub") != identity {
		return VerifiedAssertion{}, ErrClientInvalid
	}
	if !audience(stringMember(claims, "aud"), a.typ) {
		return VerifiedAssertion{}, ErrClientInvalid
	}
	iat, okIat := dateMember(claims, "iat")
	exp, okExp := dateMember(claims, "exp")
	if !okIat || !okExp {
		return VerifiedAssertion{}, ErrClientInvalid
	}
	if lifetime := exp.Sub(iat); lifetime <= 0 || lifetime > MaxAssertionLifetime {
		return VerifiedAssertion{}, ErrClientInvalid
	}
	verified := VerifiedAssertion{KeyID: key.ID, Operator: client, IssuedAt: iat, ExpiresAt: exp}
	if _, present := claims["nbf"]; present {
		nbf, ok := dateMember(claims, "nbf")
		if !ok || nbf.After(exp) {
			return VerifiedAssertion{}, ErrClientInvalid
		}
		verified.NotBefore = &nbf
	}
	jti := stringMember(claims, "jti")
	if len(jti) < minJTILength || len(jti) > maxJTILength || !base64URL.MatchString(jti) {
		return VerifiedAssertion{}, ErrClientInvalid
	}
	verified.JTI = jti
	return verified, nil
}

// Timely reports whether the assertion's dates hold at now, the
// database's time when the exchange is admitted: iat no later than
// now plus the skew, exp after now less it, and nbf, where given, no
// later than now plus it (ADR-0102).
func (v VerifiedAssertion) Timely(now time.Time) bool {
	if v.IssuedAt.After(now.Add(AssertionClockSkew)) || !v.ExpiresAt.After(now.Add(-AssertionClockSkew)) {
		return false
	}
	return v.NotBefore == nil || !v.NotBefore.After(now.Add(AssertionClockSkew))
}

// ReplayUntil is how long the assertion's jti is kept spent: its exp
// plus the skew, after which no clock garam allows accepts it.
func (v VerifiedAssertion) ReplayUntil() time.Time {
	return v.ExpiresAt.Add(AssertionClockSkew)
}

// supportedKey reports whether public is an RSA key of a size this
// profile verifies with.
func supportedKey(public *rsa.PublicKey) bool {
	if public == nil || public.N == nil {
		return false
	}
	bits := public.N.BitLen()
	return bits >= MinKeyBits && bits <= MaxKeyBits
}

// strictSegment decodes a base64url segment holding a JSON object.
func strictSegment(segment string) (map[string]json.RawMessage, error) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(segment)
	if err != nil {
		return nil, ErrClientInvalid
	}
	return strictObject(raw)
}

// strictObject reads raw as one JSON object of valid UTF-8, refusing
// a repeated member at any depth and anything after the object. The
// standard decoder keeps the last of two members silently, which is
// the confusion a signed document must not admit.
func strictObject(raw []byte) (map[string]json.RawMessage, error) {
	if !utf8.Valid(raw) {
		return nil, ErrClientInvalid
	}
	if err := noRepeatedMembers(raw); err != nil {
		return nil, err
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		return nil, ErrClientInvalid
	}
	return object, nil
}

// noRepeatedMembers walks raw's tokens and refuses an object that
// names one member twice, or a document that is not a single object.
func noRepeatedMembers(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	type frame struct {
		object  bool
		seen    map[string]bool
		wantKey bool
	}
	var stack []*frame
	first := true
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return ErrClientInvalid
		}
		if first {
			if d, ok := tok.(json.Delim); !ok || d != '{' {
				return ErrClientInvalid
			}
		} else if len(stack) == 0 {
			return ErrClientInvalid
		}
		first = false
		var top *frame
		if len(stack) > 0 {
			top = stack[len(stack)-1]
		}
		if top != nil && top.object && top.wantKey {
			if d, ok := tok.(json.Delim); ok && d == '}' {
				stack = stack[:len(stack)-1]
				continue
			}
			name, ok := tok.(string)
			if !ok || top.seen[name] {
				return ErrClientInvalid
			}
			top.seen[name] = true
			top.wantKey = false
			continue
		}
		if top != nil && top.object {
			top.wantKey = true
		}
		switch d, ok := tok.(json.Delim); {
		case ok && d == '{':
			stack = append(stack, &frame{object: true, seen: map[string]bool{}, wantKey: true})
		case ok && d == '[':
			stack = append(stack, &frame{})
		case ok && (d == ']' || d == '}'):
			stack = stack[:len(stack)-1]
		}
	}
	if first || len(stack) != 0 {
		return ErrClientInvalid
	}
	return nil
}

// stringMember answers object[name] where it is a JSON string, and ""
// otherwise.
func stringMember(object map[string]json.RawMessage, name string) string {
	raw, ok := object[name]
	if !ok {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return s
}

// dateMember answers object[name] where it is an integer NumericDate:
// a JSON number of digits alone, with no sign, fraction or exponent.
func dateMember(object map[string]json.RawMessage, name string) (time.Time, bool) {
	raw, ok := object[name]
	if !ok || !numericInt.Match(raw) {
		return time.Time{}, false
	}
	seconds, err := strconv.ParseInt(string(raw), 10, 64)
	if err != nil || seconds <= 0 {
		return time.Time{}, false
	}
	return time.Unix(seconds, 0).UTC(), true
}
