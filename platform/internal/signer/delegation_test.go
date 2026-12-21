package signer_test

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/signer"
	"github.com/garamsh/garam/lib/errorx"
)

// keyThumbprint is a SHA-256 thumbprint in base64url, 43 characters.
// badTrailingBits is the same with the unused low bits of its last
// character set, which only a lenient decoder accepts.
const (
	keyThumbprint   = "0ZcOCORZNYy-DWpqq30jZyJGHTN0d2HglBV3uiguA4I"
	badTrailingBits = "0ZcOCORZNYy-DWpqq30jZyJGHTN0d2HglBV3uiguA4J"
)

func delegation() signer.Delegation {
	return signer.Delegation{
		Issuer: "https://garam.test/api", Subject: "grn:root/iam/user/ada", Audience: "codehub",
		IssuedAt: issuedAt, Lifetime: signer.MaxDelegationLifetime, JTI: "jti-1",
		ClientID: "grn:acme/iam/instance/one", Scope: []string{"codehub:repo.read", "codehub:repo.write"},
		Actor: "grn:acme/iam/bot/reg-1", KeyThumbprint: keyThumbprint,
	}
}

// actors nests n actors, the outermost first.
func actors(n int) *signer.Actor {
	var chain *signer.Actor
	for i := n; i > 0; i-- {
		chain = &signer.Actor{Issuer: "https://other.test", Subject: "grn:acme/iam/bot/b" + strings.Repeat("x", i),
			Actor: chain}
	}
	return chain
}

func TestSignDelegation_NamesTheOwnerAsSubTheBotAsActAndTheKeyAsCnf(t *testing.T) {
	key := newKey(t)
	d := delegation()
	d.SessionID, d.Org = "sid-1", "acme"
	token, err := key.SignDelegation(d)
	require.NoError(t, err)

	assert.Equal(t, map[string]any{"alg": "RS256", "kid": key.ID(), "typ": "JWT"},
		members(t, token, 0), "protected header is the profile's")
	assert.Equal(t, map[string]any{
		"iss": "https://garam.test/api", "sub": "grn:root/iam/user/ada", "aud": "codehub",
		"iat": float64(issuedAt.Unix()), "exp": float64(issuedAt.Add(600 * time.Second).Unix()),
		"jti": "jti-1", "client_id": "grn:acme/iam/instance/one", "sid": "sid-1", "org": "acme",
		"scope": "codehub:repo.read codehub:repo.write",
		"act": map[string]any{
			"iss": "https://garam.test/api", "sub": "grn:acme/iam/bot/reg-1", "sub_profile": "ai_agent",
		},
		"cnf": map[string]any{"jkt": keyThumbprint},
	}, members(t, token, 1), "aud is one string and act carries iss, sub and sub_profile")

	read, err := key.VerifyBound(token, issuedAt.Add(time.Second), keyThumbprint)
	require.NoError(t, err, "the key's own verification accepts the signature beside a proof of the key")
	assert.Equal(t, "grn:root/iam/user/ada", read.Subject)
	assert.Equal(t, "grn:acme/iam/bot/reg-1", read.Actor)
}

func TestSignDelegation_CarriesSessionAndOrgOnlyWhereSet(t *testing.T) {
	key := newKey(t)
	token, err := key.SignDelegation(delegation())
	require.NoError(t, err)
	body := members(t, token, 1)
	assert.NotContains(t, body, "sid", "a cluster's token names no session")
	assert.NotContains(t, body, "org", "a bot under the root owner names no organization")
	assert.Contains(t, body, "client_id", "control: the claims every delegation carries are there")
}

func TestSignDelegation_RefusesWhatADelegationMayNotBe(t *testing.T) {
	key := newKey(t)
	_, err := key.SignDelegation(delegation())
	require.NoError(t, err, "control: a whole delegation signs at the longest lifetime")

	tests := map[string]func(*signer.Delegation){
		"lifetime past 600 seconds":  func(d *signer.Delegation) { d.Lifetime = signer.MaxDelegationLifetime + time.Second },
		"lifetime under a second":    func(d *signer.Delegation) { d.Lifetime = 500 * time.Millisecond },
		"no act.sub":                 func(d *signer.Delegation) { d.Actor = "" },
		"no cnf.jkt":                 func(d *signer.Delegation) { d.KeyThumbprint = "" },
		"cnf.jkt not a thumbprint":   func(d *signer.Delegation) { d.KeyThumbprint = keyThumbprint[:42] },
		"cnf.jkt padded":             func(d *signer.Delegation) { d.KeyThumbprint = keyThumbprint + "=" },
		"no scope":                   func(d *signer.Delegation) { d.Scope = nil },
		"an empty scope token":       func(d *signer.Delegation) { d.Scope = []string{"codehub:repo.read", ""} },
		"a scope token with a space": func(d *signer.Delegation) { d.Scope = []string{"codehub:repo.read other"} },
		"no client_id":               func(d *signer.Delegation) { d.ClientID = "" },
		"no jti":                     func(d *signer.Delegation) { d.JTI = "" },
		"no issuer":                  func(d *signer.Delegation) { d.Issuer = "" },
		"no subject":                 func(d *signer.Delegation) { d.Subject = "" },
		"no audience":                func(d *signer.Delegation) { d.Audience = "" },
		"a nested actor with no sub": func(d *signer.Delegation) { d.PriorActor = &signer.Actor{Issuer: "x"} },
		"a nested actor with no iss": func(d *signer.Delegation) { d.PriorActor = &signer.Actor{Subject: "x"} },
		"a deeper actor with no iss": func(d *signer.Delegation) {
			d.PriorActor = actors(2)
			d.PriorActor.Actor.Issuer = ""
		},
		"cnf.jkt with trailing bits set": func(d *signer.Delegation) { d.KeyThumbprint = badTrailingBits },
		"act five deep":                  func(d *signer.Delegation) { d.PriorActor = actors(signer.MaxActorDepth) },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			d := delegation()
			mutate(&d)
			_, err := key.SignDelegation(d)
			require.Error(t, err)
			assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), "%v", err)
		})
	}
}

func TestSignDelegation_CopiesANestedActorUpToFourDeep(t *testing.T) {
	key := newKey(t)
	d := delegation()
	d.PriorActor = actors(signer.MaxActorDepth - 1)
	d.PriorActor.SubjectProfile = "ai_agent"
	token, err := key.SignDelegation(d)
	require.NoError(t, err, "the bot's own act and three nested are four deep")

	act, ok := members(t, token, 1)["act"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, map[string]any{
		"iss": "https://other.test", "sub": "grn:acme/iam/bot/bx", "sub_profile": "ai_agent",
		"act": map[string]any{
			"iss": "https://other.test", "sub": "grn:acme/iam/bot/bxx",
			"act": map[string]any{"iss": "https://other.test", "sub": "grn:acme/iam/bot/bxxx"},
		},
	}, act["act"], "the earlier act is copied as given, nothing added")
	assert.Equal(t, "grn:acme/iam/bot/reg-1", act["sub"], "the outermost act is the bot")

	d.PriorActor = actors(signer.MaxActorDepth)
	_, err = key.SignDelegation(d)
	assert.True(t, errorx.IsKind(err, errorx.KindInvalidArgument), "five deep is refused: %v", err)
}

func TestVerify_RefusesATokenBoundToAKeyAsABearer(t *testing.T) {
	key := newKey(t)
	at := issuedAt.Add(time.Second)
	bearer, err := key.Sign(claims())
	require.NoError(t, err)
	_, err = key.Verify(bearer, at)
	require.NoError(t, err, "control: a bearer token verifies")

	bound, err := key.SignDelegation(delegation())
	require.NoError(t, err)
	_, err = key.Verify(bound, at)
	assert.True(t, errorx.IsKind(err, errorx.KindUnauthenticated), "a bound token is no bearer's: %v", err)
}

func TestVerifyBound_AcceptsOnlyAProofOfTheBoundKey(t *testing.T) {
	key := newKey(t)
	at := issuedAt.Add(time.Second)
	bound, err := key.SignDelegation(delegation())
	require.NoError(t, err)
	read, err := key.VerifyBound(bound, at, keyThumbprint)
	require.NoError(t, err, "control: the bound key's proof verifies")
	assert.Equal(t, "grn:acme/iam/bot/reg-1", read.Actor)

	bearer, err := key.Sign(claims())
	require.NoError(t, err)
	for name, check := range map[string]func() error{
		"no proof":             func() error { _, err := key.VerifyBound(bound, at, ""); return err },
		"a proof of other key": func() error { _, err := key.VerifyBound(bound, at, otherThumbprint); return err },
		"a bearer with a proof": func() error {
			_, err := key.VerifyBound(bearer, at, keyThumbprint)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			assert.True(t, errorx.IsKind(check(), errorx.KindUnauthenticated))
		})
	}
}

// otherThumbprint is a thumbprint of another key.
const otherThumbprint = "NzbLsXh8uDCcd-6MNwXF4W_7noWXFZAfHkxZsRGC9Xs"

// signRaw signs claims as private does under kid in the profile's
// header, bypassing every check the signer makes.
func signRaw(t *testing.T, private *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	body, err := json.Marshal(claims)
	require.NoError(t, err)
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: private, KeyID: kid}},
		(&jose.SignerOptions{}).WithType("JWT"))
	require.NoError(t, err)
	signed, err := signer.Sign(body)
	require.NoError(t, err)
	token, err := signed.CompactSerialize()
	require.NoError(t, err)
	return token
}

func TestVerifyBound_RefusesABoundTokenPast600SecondsOrWithAnEmptyKey(t *testing.T) {
	raw := rsaPEM(t, 2048, true)
	key, err := signer.ParseKey(raw)
	require.NoError(t, err)
	block, _ := pem.Decode(raw)
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	require.NoError(t, err)
	private, ok := parsed.(*rsa.PrivateKey)
	require.True(t, ok)

	claimsFor := func(lifetime time.Duration, jkt string) map[string]any {
		return map[string]any{
			"iss": "https://garam.test/api", "sub": "grn:root/iam/user/ada", "aud": "codehub",
			"iat": issuedAt.Unix(), "exp": issuedAt.Add(lifetime).Unix(),
			"act": map[string]any{"sub": "grn:root/iam/bot/b"}, "cnf": map[string]any{"jkt": jkt},
		}
	}
	at := issuedAt.Add(time.Second)
	_, err = key.VerifyBound(signRaw(t, private, key.ID(), claimsFor(signer.MaxDelegationLifetime, keyThumbprint)),
		at, keyThumbprint)
	require.NoError(t, err, "control: a bound token of 600 seconds verifies")

	_, err = key.VerifyBound(signRaw(t, private, key.ID(),
		claimsFor(signer.MaxDelegationLifetime+time.Second, keyThumbprint)), at, keyThumbprint)
	assert.True(t, errorx.IsKind(err, errorx.KindUnauthenticated), "past 600 seconds: %v", err)

	empty := signRaw(t, private, key.ID(), claimsFor(time.Minute, ""))
	_, err = key.Verify(empty, at)
	assert.True(t, errorx.IsKind(err, errorx.KindUnauthenticated), "an empty cnf.jkt binds no bearer: %v", err)

	for name, proof := range map[string]string{"an empty proof key": "", "a proof key": keyThumbprint} {
		_, err = key.VerifyBound(empty, at, proof)
		assert.True(t, errorx.IsKind(err, errorx.KindUnauthenticated), "an empty cnf.jkt beside %s: %v", name, err)
	}

	noIat := claimsFor(time.Minute, keyThumbprint)
	delete(noIat, "iat")
	_, err = key.VerifyBound(signRaw(t, private, key.ID(), noIat), at, keyThumbprint)
	assert.True(t, errorx.IsKind(err, errorx.KindUnauthenticated), "a bound token without iat: %v", err)
}
