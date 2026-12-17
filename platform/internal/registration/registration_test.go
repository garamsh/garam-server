package registration_test

import (
	"strings"
	"testing"
	"time"

	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

func TestValidateOffer(t *testing.T) {
	ok := registration.Offer{
		Name: "Reviewer", Soul: "Reads pull requests.",
		RunsOn: registration.RunsOnMemberPC, Isolation: registration.IsolationOnThisPC,
	}
	with := func(change func(*registration.Offer)) registration.Offer {
		o := ok
		change(&o)
		return o
	}
	tests := []struct {
		name  string
		offer registration.Offer
		valid bool
	}{
		{"a bot on a member's PC", ok, true},
		{"a bot on a cluster, isolated", with(func(o *registration.Offer) {
			o.RunsOn, o.Isolation = registration.RunsOnCluster, registration.IsolationIsolated
		}), true},
		{"a blank name", with(func(o *registration.Offer) { o.Name = " " }), false},
		{"a name with a NUL", with(func(o *registration.Offer) { o.Name = "a\x00b" }), false},
		{"a long name", with(func(o *registration.Offer) { o.Name = strings.Repeat("n", registration.MaxName+1) }), false},
		{"no SOUL", with(func(o *registration.Offer) { o.Soul = "" }), false},
		{"a SOUL with a NUL", with(func(o *registration.Offer) { o.Soul = "a\x00" }), false},
		{"the longest SOUL", with(func(o *registration.Offer) { o.Soul = strings.Repeat("s", registration.MaxSoul) }), true},
		{"a SOUL too long", with(func(o *registration.Offer) { o.Soul = strings.Repeat("s", registration.MaxSoul+1) }), false},
		{"an unknown place", with(func(o *registration.Offer) { o.RunsOn = "cloud" }), false},
		{"an unknown isolation", with(func(o *registration.Offer) { o.Isolation = "strong" }), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := registration.ValidateOffer(tc.offer)
			if tc.valid != (err == nil) {
				t.Fatalf("err = %v, want valid=%v", err, tc.valid)
			}
			if err != nil && !errorx.IsKind(err, errorx.KindInvalidArgument) {
				t.Fatalf("kind = %v, want invalid argument", err)
			}
		})
	}
}

func TestValidateBody(t *testing.T) {
	for body, ok := range map[string]bool{"hi": true, "": false, "  \n": false, strings.Repeat("a", registration.MaxBody): true, strings.Repeat("a", registration.MaxBody+1): false} {
		if err := registration.ValidateBody(body); ok != (err == nil) {
			t.Errorf("ValidateBody(len %d) = %v, want ok=%v", len(body), err, ok)
		}
	}
}

func TestNewBotGRNIsABotOfTheOrganization(t *testing.T) {
	g := registration.NewBotGRN(grn.Org("acme"), "reg-1")
	if g.String() != "grn:acme/iam/bot/reg-1" {
		t.Fatalf("grn = %s", g)
	}
	if err := g.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestCredential_CarriesItsPrefixAndGaramKeepsOnlyItsHash(t *testing.T) {
	a, err := registration.NewCredential()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := registration.NewCredential()
	if !strings.HasPrefix(a.Token, registration.CredentialPrefix) || a.Token == b.Token {
		t.Fatalf("token %q is not a fresh prefixed secret", a.Token)
	}
	if a.Hash != registration.HashCredential(a.Token) || len(a.Hash) != 64 || strings.Contains(a.Hash, a.Token) {
		t.Fatalf("hash %q does not stand for the token alone", a.Hash)
	}
}

func TestValidateAccess(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	tests := []struct {
		name   string
		actor  registration.Actor
		target registration.Target
		at     time.Time
		valid  bool
	}{
		{"the owner opened the mailbox", registration.ActorOwner, registration.TargetMailbox, now.Add(-time.Second), true},
		{"a personal bot opened the chat", registration.ActorPersonalBot, registration.TargetChat, now.Add(-time.Hour), true},
		{"a little clock skew", registration.ActorOwner, registration.TargetChat, now.Add(time.Minute), true},
		{"an unknown actor", "stranger", registration.TargetChat, now, false},
		{"an unknown target", registration.ActorOwner, "workspace", now, false},
		{"a time in 1970", registration.ActorOwner, registration.TargetChat, time.Unix(0, 0), false},
		{"a rotation is no entry a bot writes", registration.ActorOwner, registration.TargetCredential, now, false},
		{"no time", registration.ActorOwner, registration.TargetChat, time.Time{}, false},
		{"a time that has not come", registration.ActorOwner, registration.TargetChat, now.Add(time.Hour), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := registration.ValidateAccess(tc.actor, tc.target, tc.at, now)
			if tc.valid != (err == nil) {
				t.Fatalf("err = %v, want valid=%v", err, tc.valid)
			}
			if err != nil && !errorx.IsKind(err, errorx.KindInvalidArgument) {
				t.Fatalf("kind = %v, want invalid argument", err)
			}
		})
	}
}
