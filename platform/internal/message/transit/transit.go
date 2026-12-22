// Package transit holds the keys garam signs messages with in an
// OpenBao or Vault Transit key, so no private half reaches garam's
// database or memory (ADR-0104). Each garam signing key is one version
// of that key: rotating it makes the next, and signing names the
// version, so a version made by anyone else never signs in its place.
//
// The same connection wraps the Cowork's space keys under a second key,
// which Root holds (ADR-0356 decision 7).
package transit

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/garamsh/garam-server/platform/internal/keyfile"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam/lib/errorx"
)

// DefaultMount is the Transit mount when the deployment names none.
const DefaultMount = "transit"

// callTimeout bounds one call to OpenBao. A signature is made inside
// the claim's transaction, so this is also how long a claim holds its
// row, well inside any lease (ADR-0104).
const callTimeout = 5 * time.Second

// maxAnswer bounds what is read of one answer.
const maxAnswer = 1 << 20

// keyType is the one Transit key type garam signs under: ES256's.
const keyType = "ecdsa-p256"

// Settings is the provider's configuration as the deployment states it.
type Settings struct {
	// Address is OpenBao's https base URL.
	Address string
	// Namespace is the OpenBao namespace the mounts are in, sent with
	// every login, renewal and Transit call. Empty, none is sent, which
	// is the root namespace.
	Namespace string
	// CAFile names the PEM root OpenBao's certificate is verified
	// against; the system roots are not consulted.
	CAFile string
	// TokenFile names the owner-only file holding the token garam
	// presents. It is read on every call, so a renewed token takes
	// effect on the next one. Exactly one of TokenFile and IdentityFile
	// is set.
	TokenFile string
	// IdentityFile names the file holding the workload identity token
	// garam logs in with, to the JWT or Kubernetes auth method at
	// AuthMount under AuthRole. Its group may read it, which is how a
	// kubelet projects one (keyfile.ReadProjected). It is read at each
	// login and the OpenBao token that follows is held in memory,
	// renewed before it lapses and obtained again where renewal is
	// refused.
	IdentityFile string
	// AuthMount is the auth method's mount, DefaultAuthMount when
	// empty. It is set with IdentityFile only.
	AuthMount string
	// AuthRole is the auth role garam logs in as. It is set with
	// IdentityFile only, and there it is required.
	AuthRole string
	// Mount is the Transit mount, DefaultMount when empty.
	Mount string
	// Key is the name of the Transit key: for New, the ecdsa-p256 key
	// messages are signed under, and for NewRoot, the aes256-gcm96 key
	// that wraps the Cowork's space keys.
	Key string
}

// transitKey reaches one Transit key under the token garam holds.
type transitKey struct {
	bao    *openBao
	mount  string
	key    string
	tokens tokenSource
}

// Custodian is a message.Custodian over one Transit key.
type Custodian struct{ *transitKey }

// Compile-time check that Custodian holds message signing keys.
var _ message.Custodian = (*Custodian)(nil)

// New parses settings into a Custodian. It reads the CA file and
// reaches nothing remote, so a start never waits on OpenBao.
func New(s Settings) (*Custodian, error) {
	key, err := newTransitKey(s)
	if err != nil {
		return nil, err
	}
	return &Custodian{transitKey: key}, nil
}

func newTransitKey(s Settings) (*transitKey, error) {
	base, err := url.Parse(s.Address)
	if err != nil || base.Scheme != "https" || base.Host == "" || base.User != nil ||
		base.RawQuery != "" || base.Fragment != "" || base.Opaque != "" {
		return nil, errorx.New(errorx.KindInvalidArgument, "transit: address must be an https URL")
	}
	if s.Namespace != "" && !pathSegments(s.Namespace) {
		return nil, errorx.New(errorx.KindInvalidArgument, "transit: namespace must be a path with no empty, '.' or '..' segment")
	}
	mount := s.Mount
	if mount == "" {
		mount = DefaultMount
	}
	if !pathSegments(mount) {
		return nil, errorx.New(errorx.KindInvalidArgument, "transit: mount must be a path with no empty, '.' or '..' segment")
	}
	if s.Key == "" || strings.Contains(s.Key, "/") || s.Key == "." || s.Key == ".." {
		return nil, errorx.New(errorx.KindInvalidArgument, "transit: key must be one path segment")
	}
	if (s.TokenFile == "") == (s.IdentityFile == "") {
		return nil, errorx.New(errorx.KindInvalidArgument, "transit: exactly one of the token file and the identity file is required")
	}
	if s.TokenFile != "" && (s.AuthMount != "" || s.AuthRole != "") {
		return nil, errorx.New(errorx.KindInvalidArgument, "transit: the auth mount and role belong to the identity file, not the token file")
	}
	authMount := s.AuthMount
	if authMount == "" {
		authMount = DefaultAuthMount
	}
	if s.IdentityFile != "" {
		if !pathSegments(authMount) {
			return nil, errorx.New(errorx.KindInvalidArgument, "transit: auth mount must be a path with no empty, '.' or '..' segment")
		}
		if s.AuthRole == "" {
			return nil, errorx.New(errorx.KindInvalidArgument, "transit: auth role is required with the identity file")
		}
		// The identity is read at each login; reading it here refuses a
		// start where it could never be, and keeps nothing of it.
		if _, err := keyfile.ReadProjected(s.IdentityFile); err != nil {
			return nil, errorx.Wrap(err, "transit: identity file", errorx.KindInvalidArgument)
		}
	}
	root, err := os.ReadFile(s.CAFile)
	if err != nil {
		return nil, errorx.Wrap(err, "transit: CA file", errorx.KindInvalidArgument)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(root) {
		return nil, errorx.New(errorx.KindInvalidArgument, "transit: no certificate in the CA file")
	}
	bao := &openBao{base: base, namespace: s.Namespace, client: &http.Client{
		Timeout:   callTimeout,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}},
		// A redirect would carry the token to wherever it points.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	var tokens tokenSource = fileTokens{path: s.TokenFile}
	if s.IdentityFile != "" {
		tokens = &loginTokens{bao: bao, mount: authMount, role: s.AuthRole, file: s.IdentityFile, now: time.Now}
	}
	return &transitKey{bao: bao, mount: mount, key: s.Key, tokens: tokens}, nil
}

// pathSegments reports whether p is a relative path of ordinary
// segments.
func pathSegments(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

// keyInfo is what Transit answers about a key, rotate's answer
// included.
type keyInfo struct {
	Type          string `json:"type"`
	LatestVersion int    `json:"latest_version"`
	Keys          map[string]struct {
		PublicKey string `json:"public_key"`
	} `json:"keys"`
}

// Create rotates the Transit key and answers the version it made, with
// that version's public half taken from the same answer.
func (c *Custodian) Create(ctx context.Context) (*message.HeldKey, error) {
	var info keyInfo
	if err := c.call(ctx, "rotate", "keys/"+c.key+"/rotate", nil, &info); err != nil {
		return nil, err
	}
	if info.Type != keyType {
		return nil, errorx.New(errorx.KindFailedPrecondition,
			"transit: key "+c.key+" is "+info.Type+", not "+keyType)
	}
	version, ok := info.Keys[strconv.Itoa(info.LatestVersion)]
	if info.LatestVersion < 1 || !ok {
		return nil, errorx.New(errorx.KindInternal, "transit: rotate answered no public key for its latest version")
	}
	public, err := uncompressedPoint(version.PublicKey)
	if err != nil {
		return nil, err
	}
	return &message.HeldKey{
		PublicKey: public,
		Held:      message.TransitVersion{Mount: c.mount, Key: c.key, Version: info.LatestVersion},
	}, nil
}

// uncompressedPoint reads a PEM public key as a P-256 point.
func uncompressedPoint(p string) ([]byte, error) {
	block, _ := pem.Decode([]byte(p))
	if block == nil {
		return nil, errorx.New(errorx.KindInternal, "transit: public key is not PEM")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, errorx.Wrap(err, "transit: public key", errorx.KindInternal)
	}
	public, ok := parsed.(*ecdsa.PublicKey)
	if !ok || public.Curve != elliptic.P256() {
		return nil, errorx.New(errorx.KindInternal, "transit: public key is not P-256")
	}
	point, err := public.Bytes()
	if err != nil {
		return nil, errorx.Wrap(err, "transit: public key", errorx.KindInternal)
	}
	return point, nil
}

// Holds answers whether the version is of this custodian's key. A
// version of another key or mount is held in a custody this process is
// not configured with (ADR-0104).
func (c *Custodian) Holds(h message.Holding) bool {
	v, ok := h.(message.TransitVersion)
	return ok && v.Mount == c.mount && v.Key == c.key
}

// Open answers a signer bound to the key's version. It calls nothing.
func (c *Custodian) Open(_ context.Context, k *message.SigningKey) (message.KeySigner, error) {
	v, ok := k.Held.(message.TransitVersion)
	if !ok || !c.Holds(v) {
		return nil, errorx.New(errorx.KindInternal, "message: open signing key "+string(k.ID)+": not held by this Transit key")
	}
	return &versionSigner{custodian: c, version: v.Version}, nil
}

// versionSigner signs with one version of the Transit key.
type versionSigner struct {
	custodian *Custodian
	version   int
}

// signRequest asks Transit for an ES256 JWS signature over the input.
type signRequest struct {
	Input               string `json:"input"`
	KeyVersion          int    `json:"key_version"`
	HashAlgorithm       string `json:"hash_algorithm"`
	MarshalingAlgorithm string `json:"marshaling_algorithm"`
}

func (s *versionSigner) Sign(ctx context.Context, input []byte) ([]byte, error) {
	var answer struct {
		Signature string `json:"signature"`
	}
	err := s.custodian.call(ctx, "sign", "sign/"+s.custodian.key, signRequest{
		Input:               base64.StdEncoding.EncodeToString(input),
		KeyVersion:          s.version,
		HashAlgorithm:       "sha2-256",
		MarshalingAlgorithm: "jws",
	}, &answer)
	if err != nil {
		return nil, err
	}
	prefix := "vault:v" + strconv.Itoa(s.version) + ":"
	encoded, ok := strings.CutPrefix(answer.Signature, prefix)
	if !ok {
		return nil, errorx.New(errorx.KindInternal, "transit: signature is not of version "+strconv.Itoa(s.version))
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || len(raw) != 64 {
		return nil, errorx.New(errorx.KindInternal, "transit: signature is not ES256's 64 bytes")
	}
	return raw, nil
}

// call sends one request under the mount and decodes the answer's
// data into out. A Transit that cannot be reached, a token not yet
// written, and an answer of 429 or 5xx are unavailable, which a claim
// answers as a server error and a rotation defers; any other refusal
// is garam's misconfiguration. The token travels in its header alone
// and is never part of an error.
func (c *transitKey) call(ctx context.Context, op, path string, body, out any) error {
	token, err := c.tokens.Token(ctx, op)
	if err != nil {
		return err
	}
	var forbidden bool
	err = c.send(ctx, op, path, token, body, out, &forbidden)
	// A 403 to a token that served before is a token revoked since:
	// log in again and send once more.
	if forbidden && c.tokens.Refused(token) {
		if token, err = c.tokens.Token(ctx, op); err != nil {
			return err
		}
		return c.send(ctx, op, path, token, body, out, &forbidden)
	}
	return err
}

// send makes one request under token, and sets forbidden where
// OpenBao answered 403.
func (c *transitKey) send(ctx context.Context, op, path, token string, body, out any, forbidden *bool) error {
	status, raw, err := c.bao.post(ctx, op, c.mount+"/"+path, token, body)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		*forbidden = status == http.StatusForbidden
		return refusal(op, status, raw)
	}
	var answer struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil || len(answer.Data) == 0 {
		return errorx.New(errorx.KindInternal, "transit: "+op+": answer carries no data")
	}
	if err := json.Unmarshal(answer.Data, out); err != nil {
		return errorx.Wrap(err, "transit: "+op+": answer", errorx.KindInternal)
	}
	return nil
}

// openBao is the server every request goes to: Transit's, a login's and
// a renewal's alike.
type openBao struct {
	base      *url.URL
	namespace string
	client    *http.Client
}

// post sends one request and answers its status and body, under token
// where there is one. A server that cannot be reached is unavailable.
func (b *openBao) post(ctx context.Context, op, path, token string, body any) (int, []byte, error) {
	var payload io.Reader = http.NoBody
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return 0, nil, errorx.Wrap(err, "transit: "+op, errorx.KindInternal)
		}
		payload = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.base.JoinPath("v1", path).String(), payload)
	if err != nil {
		return 0, nil, errorx.Wrap(err, "transit: "+op, errorx.KindInternal)
	}
	if token != "" {
		req.Header.Set("X-Vault-Token", token)
	}
	if b.namespace != "" {
		req.Header.Set("X-Vault-Namespace", b.namespace)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.client.Do(req)
	if err != nil {
		return 0, nil, errorx.Wrap(err, "transit: "+op+": unreachable", errorx.KindUnavailable)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return 0, nil, errorx.Wrap(err, "transit: "+op+": answer", errorx.KindUnavailable)
	}
	return resp.StatusCode, raw, nil
}

// refusal names a status Transit answered and the errors it gave. A 400
// to a ciphertext is about that ciphertext: it was changed, or wrapped
// under another key or a version no longer held.
func refusal(op string, status int, raw []byte) error {
	var answer struct {
		Errors []string `json:"errors"`
	}
	msg := "transit: " + op + ": HTTP " + strconv.Itoa(status)
	if json.Unmarshal(raw, &answer) == nil && len(answer.Errors) > 0 {
		msg += ": " + strings.Join(answer.Errors, "; ")
	}
	kind := errorx.KindInternal
	switch {
	case status == http.StatusTooManyRequests || status >= http.StatusInternalServerError:
		kind = errorx.KindUnavailable
	case status == http.StatusBadRequest && (op == opDecrypt || op == opRewrap):
		kind = errorx.KindDataLoss
	}
	return errorx.New(kind, msg)
}
