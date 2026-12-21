package signer_test

import (
	"strings"
	"testing"
	"time"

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

	read, err := key.Verify(token, issuedAt.Add(time.Second))
	require.NoError(t, err, "the key's own verification accepts the signature")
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
