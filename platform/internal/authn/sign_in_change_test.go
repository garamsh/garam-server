package authn_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
)

// TestCheckReset_KeepsAnOlderUsernamesPassword for seven days after the
// address was added.
func TestCheckReset_KeepsAnOlderUsernamesPassword(t *testing.T) {
	now := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	way := func(kind authn.SignInKind, days int) authn.AccountSignIn {
		return authn.AccountSignIn{Kind: kind, AddedAt: now.AddDate(0, 0, -days)}
	}
	fresh, username := way(authn.SignInEmail, 6), way(authn.SignInUsername, 90)
	for name, tc := range map[string]struct {
		ways []authn.AccountSignIn
		want error
	}{
		"an older username":                     {[]authn.AccountSignIn{username, fresh}, authn.ErrAddressAddedRecently},
		"an older username, on the seventh day": {[]authn.AccountSignIn{username, way(authn.SignInEmail, 7)}, nil},
		"an address alone":                      {[]authn.AccountSignIn{fresh}, nil},
		"an older provider's way":               {[]authn.AccountSignIn{way(authn.SignInGoogle, 90), fresh}, nil},
		"a newer username":                      {[]authn.AccountSignIn{fresh, way(authn.SignInUsername, 1)}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, authn.CheckReset(tc.ways, now), tc.want)
		})
	}
}

// TestCheckRemoval_KeepsAnAccountItsPersons: the last way stays, a way is
// taken off by who came by another, and one that was there first by a way
// added seven days ago or more.
func TestCheckRemoval_KeepsAnAccountItsPersons(t *testing.T) {
	now := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	way := func(kind authn.SignInKind, days int) authn.AccountSignIn {
		return authn.AccountSignIn{Kind: kind, AddedAt: now.AddDate(0, 0, -days)}
	}
	old, week, fresh := way(authn.SignInGoogle, 90), way(authn.SignInApple, 7), way(authn.SignInEmail, 6)
	for name, tc := range map[string]struct {
		ways []authn.AccountSignIn
		by   authn.SignInKind
		off  authn.SignInKind
		want error
	}{
		"another":                       {[]authn.AccountSignIn{old, week}, old.Kind, week.Kind, nil},
		"one that is not there":         {[]authn.AccountSignIn{old, week}, old.Kind, fresh.Kind, authn.ErrSignInNotFound},
		"the last":                      {[]authn.AccountSignIn{old}, old.Kind, old.Kind, authn.ErrLastWay},
		"the last, by one that is gone": {[]authn.AccountSignIn{old}, week.Kind, old.Kind, authn.ErrLastWay},
		"its own":                       {[]authn.AccountSignIn{old, week}, old.Kind, old.Kind, authn.ErrSignInOtherWay},
		"by one that is not known":      {[]authn.AccountSignIn{old, week}, "", old.Kind, authn.ErrSignInOtherWay},
		"by one that is gone":           {[]authn.AccountSignIn{old, week}, fresh.Kind, old.Kind, authn.ErrSignInOtherWay},
		"an older, on the seventh day":  {[]authn.AccountSignIn{old, week}, week.Kind, old.Kind, nil},
		"an older, before it":           {[]authn.AccountSignIn{old, fresh}, fresh.Kind, old.Kind, authn.ErrWayAddedRecently},
		"a newer, by a new one":         {[]authn.AccountSignIn{fresh, way(authn.SignInApple, 1)}, fresh.Kind, authn.SignInApple, nil},
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, authn.CheckRemoval(tc.ways, tc.by, tc.off, now), tc.want)
		})
	}
}
