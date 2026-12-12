package registration_test

import (
	"strings"
	"testing"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/platform/internal/registration"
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
