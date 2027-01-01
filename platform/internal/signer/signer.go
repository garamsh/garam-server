// Package signer holds the key the platform signs JWTs with, and
// signs and publishes under ADR-0138's token profile: RS256, a
// protected header of `alg`, `kid` and `typ` alone, string `aud` and
// integer dates, and a lifetime of at most 300 seconds. A delegated
// token, which names its actor, is the one exception: ADR-0209's, and
// a bot's token of ADR-0362, which names its owner, its bot and the
// key it is bound to. Loading the key, signing and producing the JWKS
// are separate calls, so a caller takes what it needs.
package signer

import (
	"crypto"
	"crypto/hkdf"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/garamsh/garam-server/platform/internal/keyfile"
	"github.com/garamsh/garam/lib/errorx"
)

// MaxLifetime is the longest a token may live (ADR-0138 item 2).
const MaxLifetime = 300 * time.Second

// MaxDelegatedLifetime is the longest a delegated token may live
// (ADR-0209).
const MaxDelegatedLifetime = time.Hour

// Modulus sizes ADR-0138 item 3 allows a key.
const (
	minModulusBits = 2048
	maxModulusBits = 4096
)

// Key is an RSA signing key with the identifier its tokens name it by.
type Key struct {
	private *rsa.PrivateKey
	kid     string
}

// Claims are the claims a token carries. Issuer, Subject, Audience,
// IssuedAt and Lifetime are required.
type Claims struct {
	Issuer   string
	Subject  string
	Audience string
	IssuedAt time.Time
	// Lifetime is how long the token lives from IssuedAt: at least a
	// second and at most MaxLifetime.
	Lifetime time.Duration
	// JTI names this token, and SessionID the session or token row it
	// was exchanged from (ADR-0141 item 5). Each is carried only where
	// set, so a token that names no session carries neither.
	JTI       string
	SessionID string
	// Org is the `org` claim, the organization the subject acts in,
	// carried only where set: a person belongs to no one organization,
	// so a token of theirs names none (ADR-0334).
	Org string
	// Actor is the act.sub claim of a delegated token (RFC 8693 §4.1),
	// which [Key.SignDelegated] requires and [Key.Sign] refuses.
	Actor string
	// AuthTime and Nonce are an ID token's `auth_time` and `nonce`
	// (OpenID Connect Core §2), carried only where set (garam ADR 0340).
	AuthTime time.Time
	Nonce    string
	// ClientID and Scope are a delegation's `client_id` and `scope`
	// (ADR-0362 decision 2), read and never written by [Key.Sign].
	ClientID string
	Scope    string
	// Errand and Run are the errand a delegation is for and the number
	// of its run (ADR-0395 decision 12), read and never written by
	// [Key.Sign].
	Errand string
	Run    int
	// BotRun is the run of an organization's bot a delegation is for
	// (ADR-0475 decision 3), read and never written by [Key.Sign].
	BotRun string
}

// payload is the token's JSON body. aud is a string, never an array.
type payload struct {
	Issuer   string `json:"iss"`
	Subject  string `json:"sub"`
	Audience string `json:"aud"`
	IssuedAt int64  `json:"iat"`
	Expires  int64  `json:"exp"`
	JTI      string `json:"jti,omitempty"`
	// SessionID is the `sid` claim.
	SessionID string `json:"sid,omitempty"`
	Org       string `json:"org,omitempty"`
	Act       *actor `json:"act,omitempty"`
	AuthTime  int64  `json:"auth_time,omitempty"`
	Nonce     string `json:"nonce,omitempty"`
	// ClientID and Scope are read of a delegation and never written by
	// [Key.Sign].
	ClientID string `json:"client_id,omitempty"`
	Scope    string `json:"scope,omitempty"`
	Errand   string `json:"errand,omitempty"`
	Run      int    `json:"run,omitempty"`
	BotRun   string `json:"bot_run,omitempty"`
	// Cnf is read and never written: [Key.Sign] binds no key, and a
	// delegation is signed from delegationPayload.
	Cnf *confirmation `json:"cnf,omitempty"`
}

// actor is the `act` claim (RFC 8693 §4.1).
type actor struct {
	Subject string `json:"sub"`
}

// Derive answers a 32-byte secret for purpose, the same in every process
// that holds this key and telling nothing of it.
func (k *Key) Derive(purpose string) ([]byte, error) {
	secret, err := hkdf.Key(sha256.New, x509.MarshalPKCS1PrivateKey(k.private), nil, purpose, 32)
	if err != nil {
		return nil, errorx.Wrap(err, "signer: derive", errorx.KindInternal)
	}
	return secret, nil
}

// LoadKey reads the PEM key file at path, which only its owner may
// reach (ADR-0015), and parses it as ParseKey does.
func LoadKey(path string) (*Key, error) {
	raw, err := keyfile.Read(path)
	if err != nil {
		return nil, err
	}
	return ParseKey(raw)
}

// ParseKey parses a PEM-encoded PKCS#8 or PKCS#1 RSA private key of
// 2048 to 4096 bits. Its identifier is the key's RFC 7638 thumbprint,
// so the same key names itself the same way in every process.
func ParseKey(pemBytes []byte) (*Key, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errorx.New(errorx.KindInvalidArgument, "signer: key is not PEM")
	}
	var private *rsa.PrivateKey
	switch block.Type {
	case "RSA PRIVATE KEY":
		parsed, err := x509.ParsePKCS1PrivateKey(block.Bytes)
		if err != nil {
			return nil, errorx.Wrap(err, "signer: parse PKCS#1 key", errorx.KindInvalidArgument)
		}
		private = parsed
	case "PRIVATE KEY":
		parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, errorx.Wrap(err, "signer: parse PKCS#8 key", errorx.KindInvalidArgument)
		}
		rsaKey, ok := parsed.(*rsa.PrivateKey)
		if !ok {
			return nil, errorx.New(errorx.KindInvalidArgument, "signer: key is not RSA")
		}
		private = rsaKey
	default:
		return nil, errorx.New(errorx.KindInvalidArgument, "signer: PEM block is not a private key")
	}
	if bits := private.N.BitLen(); bits < minModulusBits || bits > maxModulusBits {
		return nil, errorx.New(errorx.KindInvalidArgument, "signer: modulus is outside 2048 to 4096 bits")
	}
	thumbprint, err := (&jose.JSONWebKey{Key: &private.PublicKey}).Thumbprint(crypto.SHA256)
	if err != nil {
		return nil, errorx.Wrap(err, "signer: key thumbprint", errorx.KindInternal)
	}
	return &Key{private: private, kid: base64.RawURLEncoding.EncodeToString(thumbprint)}, nil
}

// ID is the key's `kid`.
func (k *Key) ID() string { return k.kid }

// JWKS is the JSON Web Key Set holding the key's public half, in the
// shape ADR-0138 item 3 has a verifier read: `kty`, `use`, `alg`,
// `kid`, `n` and `e` and nothing else.
func (k *Key) JWKS() ([]byte, error) { return KeySet(k) }

// KeySet is the JSON Web Key Set holding the public half of each of
// keys, in the order given and in [Key.JWKS]'s shape: the set an
// issuer publishes while one key replaces another (ADR-0334).
func KeySet(keys ...*Key) ([]byte, error) {
	set := jose.JSONWebKeySet{Keys: make([]jose.JSONWebKey, 0, len(keys))}
	for _, k := range keys {
		set.Keys = append(set.Keys, jose.JSONWebKey{
			Key:       &k.private.PublicKey,
			KeyID:     k.kid,
			Algorithm: string(jose.RS256),
			Use:       "sig",
		})
	}
	out, err := json.Marshal(set)
	if err != nil {
		return nil, errorx.Wrap(err, "signer: encode JWKS", errorx.KindInternal)
	}
	return out, nil
}

// Sign returns the compact token for c, refusing claims outside the
// profile.
func (k *Key) Sign(c Claims) (string, error) {
	if c.Actor != "" {
		return "", errorx.New(errorx.KindInvalidArgument, "signer: a token naming an actor is a delegated one")
	}
	if c.Lifetime > MaxLifetime {
		return "", errorx.New(errorx.KindInvalidArgument, "signer: lifetime is over 300 seconds")
	}
	return k.sign(c)
}

// SignDelegated returns the compact token for c, which names the actor
// the subject's authority is exercised by and may live up to
// [MaxDelegatedLifetime] (ADR-0209).
func (k *Key) SignDelegated(c Claims) (string, error) {
	if c.Actor == "" {
		return "", errorx.New(errorx.KindInvalidArgument, "signer: a delegated token names its actor")
	}
	if c.Lifetime > MaxDelegatedLifetime {
		return "", errorx.New(errorx.KindInvalidArgument, "signer: lifetime is over an hour")
	}
	return k.sign(c)
}

// sign signs c under the claims every token carries.
func (k *Key) sign(c Claims) (string, error) {
	if c.Issuer == "" || c.Subject == "" || c.Audience == "" {
		return "", errorx.New(errorx.KindInvalidArgument, "signer: iss, sub and aud are required")
	}
	if c.Lifetime < time.Second {
		return "", errorx.New(errorx.KindInvalidArgument, "signer: lifetime is under a second")
	}
	issued := c.IssuedAt.Unix()
	var act *actor
	if c.Actor != "" {
		act = &actor{Subject: c.Actor}
	}
	var authTime int64
	if !c.AuthTime.IsZero() {
		authTime = c.AuthTime.Unix()
	}
	return k.signPayload(payload{
		Issuer:    c.Issuer,
		Subject:   c.Subject,
		Audience:  c.Audience,
		IssuedAt:  issued,
		Expires:   issued + int64(c.Lifetime/time.Second),
		JTI:       c.JTI,
		SessionID: c.SessionID,
		Org:       c.Org,
		Act:       act,
		AuthTime:  authTime,
		Nonce:     c.Nonce,
	})
}

// signPayload signs body's JSON under the profile's protected header.
func (k *Key) signPayload(body any) (string, error) {
	encoded, err := json.Marshal(body)
	if err != nil {
		return "", errorx.Wrap(err, "signer: encode claims", errorx.KindInternal)
	}
	signer, err := jose.NewSigner(
		jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: k.private, KeyID: k.kid}},
		(&jose.SignerOptions{}).WithType("JWT"),
	)
	if err != nil {
		return "", errorx.Wrap(err, "signer: new signer", errorx.KindInternal)
	}
	signed, err := signer.Sign(encoded)
	if err != nil {
		return "", errorx.Wrap(err, "signer: sign", errorx.KindInternal)
	}
	token, err := signed.CompactSerialize()
	if err != nil {
		return "", errorx.Wrap(err, "signer: serialize", errorx.KindInternal)
	}
	return token, nil
}

// Verify returns the claims of a bearer token this key signed,
// refusing one whose signature, algorithm, header or dates do not hold
// at now. A token that has expired, or that was issued after now, is
// refused: it is the caller that decides whether the session behind it
// still lives. A token bound to a key by `cnf` is refused, since it is
// no bearer's (RFC 9449 §7.1); [Key.VerifyBound] reads one.
func (k *Key) Verify(token string, now time.Time) (Claims, error) {
	claims, bound, err := k.verify(token, now)
	if err != nil || bound != "" {
		return Claims{}, errInvalidToken
	}
	return claims, nil
}

// VerifyBound returns the claims of a token this key signed and bound
// to the key whose thumbprint is proofKey, the `jkt` of the DPoP proof
// that came with it, as [Key.Verify] reads a bearer token. A token
// bound to another key, or to none, and an empty proofKey are refused.
func (k *Key) VerifyBound(token string, now time.Time, proofKey string) (Claims, error) {
	claims, bound, err := k.verify(token, now)
	if err != nil || proofKey == "" || bound != proofKey {
		return Claims{}, errInvalidToken
	}
	return claims, nil
}

// errInvalidToken is every way a token fails to verify, so the answer
// says nothing about which it was.
var errInvalidToken = errorx.New(errorx.KindUnauthenticated, "signer: token does not verify")

// verify returns the claims of a token this key signed and the `jkt`
// it is bound to, empty for a bearer token. A bound token is a
// delegation, which lives no longer than [MaxDelegationLifetime].
func (k *Key) verify(token string, now time.Time) (Claims, string, error) {
	parsed, err := jose.ParseSigned(token, []jose.SignatureAlgorithm{jose.RS256})
	if err != nil || len(parsed.Signatures) != 1 {
		return Claims{}, "", errInvalidToken
	}
	header := parsed.Signatures[0].Header
	if header.KeyID != k.kid || header.ExtraHeaders[jose.HeaderType] != "JWT" {
		return Claims{}, "", errInvalidToken
	}
	body, err := parsed.Verify(&k.private.PublicKey)
	if err != nil {
		return Claims{}, "", errInvalidToken
	}
	var p payload
	if err := json.Unmarshal(body, &p); err != nil {
		return Claims{}, "", errInvalidToken
	}
	issued, expires := time.Unix(p.IssuedAt, 0), time.Unix(p.Expires, 0)
	if p.Issuer == "" || p.Subject == "" || p.Audience == "" ||
		!expires.After(issued) || issued.After(now) || !expires.After(now) {
		return Claims{}, "", errInvalidToken
	}
	var bound string
	if p.Cnf != nil {
		if p.Cnf.JKT == "" || expires.Sub(issued) > MaxDelegationLifetime {
			return Claims{}, "", errInvalidToken
		}
		bound = p.Cnf.JKT
	}
	var actedBy string
	if p.Act != nil {
		actedBy = p.Act.Subject
	}
	var authTime time.Time
	if p.AuthTime != 0 {
		authTime = time.Unix(p.AuthTime, 0)
	}
	return Claims{
		Actor:     actedBy,
		Issuer:    p.Issuer,
		Subject:   p.Subject,
		Audience:  p.Audience,
		IssuedAt:  issued,
		Lifetime:  expires.Sub(issued),
		JTI:       p.JTI,
		SessionID: p.SessionID,
		Org:       p.Org,
		AuthTime:  authTime,
		Nonce:     p.Nonce,
		ClientID:  p.ClientID,
		Scope:     p.Scope,
		Errand:    p.Errand,
		Run:       p.Run,
		BotRun:    p.BotRun,
	}, bound, nil
}
