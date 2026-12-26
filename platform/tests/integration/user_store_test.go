package integration_test

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

func TestUserStore_RoundTrip(t *testing.T) {
	ctx := context.Background()
	s := userpg.New(pool(t))

	g := grnOf("user", "ada")
	u := user.New(g, "ada")
	require.NoError(t, s.Create(ctx, u))

	got, err := s.Get(ctx, g)
	require.NoError(t, err)
	assert.Equal(t, g, got.GRN)
	assert.Equal(t, "ada", got.Nickname)

	_, err = s.Get(ctx, grnOf("user", "nobody"))
	assert.True(t, errorx.IsKind(err, errorx.KindNotFound))

	// Many GRNs, one query. GRNs without a user are absent, not an error.
	byGRN, err := s.ListByGRNs(ctx, []grn.GRN{g, grnOf("user", "nobody")})
	require.NoError(t, err)
	require.Len(t, byGRN, 1)
	assert.Equal(t, "ada", byGRN[0].Nickname)

	byGRN, err = s.ListByGRNs(ctx, nil)
	require.NoError(t, err)
	assert.Empty(t, byGRN)

	updated, err := s.Update(ctx, g, user.Patch{
		Nickname: ptr("ada2"),
	})
	require.NoError(t, err)
	assert.Equal(t, "ada2", updated.Nickname)

	require.NoError(t, s.Delete(ctx, g))
	_, err = s.Get(ctx, g)
	assert.True(t, errorx.IsKind(err, errorx.KindNotFound))
	assert.True(t, errorx.IsKind(s.Delete(ctx, g), errorx.KindNotFound))
}

// TestUserStore_SurrendersItsTimestamps holds that the two instants a
// User persists are reachable from the aggregate the store returns
// (ADR-0051). Both columns are written at the insert and read back by
// the same store, so the assertion goes through the aggregate rather
// than through the row: what is under test is whether a caller holding
// the aggregate can reach the value at all.
func TestUserStore_SurrendersItsTimestamps(t *testing.T) {
	ctx := context.Background()
	s := userpg.New(pool(t))

	g := grnOf("user", "ada")
	before := time.Now().UTC()
	require.NoError(t, s.Create(ctx, user.New(g, "ada")))
	after := time.Now().UTC()

	stored, err := s.Get(ctx, g)
	require.NoError(t, err)
	assertInserted(t, stamps{created: stored.CreatedAt, updated: stored.UpdatedAt}, before, after)

	updated, err := s.Update(ctx, g, user.Patch{Nickname: ptr("ada2")})
	require.NoError(t, err)
	assertUpdated(t,
		stamps{created: stored.CreatedAt, updated: stored.UpdatedAt},
		stamps{created: updated.CreatedAt, updated: updated.UpdatedAt})
}

// TestUserStore_PreferencesDefaultAndFollowTheUser holds that a user
// nobody chose for reads every notification as on, that a change is
// kept whole, and that an update leaving preferences out leaves them.
func TestUserStore_PreferencesDefaultAndFollowTheUser(t *testing.T) {
	ctx := context.Background()
	s := userpg.New(pool(t))
	g := grnOf("user", "prefs")
	require.NoError(t, s.Create(ctx, user.New(g, "prefs")))

	got, err := s.Get(ctx, g)
	require.NoError(t, err)
	assert.Equal(t, user.DefaultPreferences(), got.Preferences)

	off := false
	updated, err := s.Update(ctx, g, user.Patch{Preferences: &user.PreferencesPatch{
		Notifications: &user.NotificationsPatch{Chats: &off},
	}})
	require.NoError(t, err)
	chosen := user.DefaultPreferences()
	chosen.Notifications.Chats = false
	assert.Equal(t, chosen, updated.Preferences)

	updated, err = s.Update(ctx, g, user.Patch{Preferences: &user.PreferencesPatch{
		Notifications: &user.NotificationsPatch{Faults: &off},
	}})
	require.NoError(t, err)
	chosen.Notifications.Faults = false
	assert.Equal(t, chosen, updated.Preferences, "a patch naming another field keeps the first")

	on := true
	updated, err = s.Update(ctx, g, user.Patch{Preferences: &user.PreferencesPatch{
		Notifications: &user.NotificationsPatch{Email: &on},
	}})
	require.NoError(t, err)
	chosen.Notifications.Email = true
	assert.Equal(t, chosen, updated.Preferences, "email is kept with the kinds already chosen, and was off before")

	language := "ko"
	updated, err = s.Update(ctx, g, user.Patch{Preferences: &user.PreferencesPatch{Language: &language}})
	require.NoError(t, err)
	chosen.Language = "ko"
	assert.Equal(t, chosen, updated.Preferences, "the language leaves the notifications")

	renamed, err := s.Update(ctx, g, user.Patch{Nickname: ptr("prefs2")})
	require.NoError(t, err)
	assert.Equal(t, chosen, renamed.Preferences, "a rename leaves them")
}

// TestUserStore_ConcurrentPreferencePatchesAllStand holds that patches
// naming different fields, made at once, do not undo one another.
func TestUserStore_ConcurrentPreferencePatchesAllStand(t *testing.T) {
	ctx := context.Background()
	s := userpg.New(pool(t))
	off := false
	for round := range 20 {
		g := grnOf("user", fmt.Sprintf("race%d", round))
		require.NoError(t, s.Create(ctx, user.New(g, "race")))
		var wg sync.WaitGroup
		for _, n := range []user.NotificationsPatch{{Chats: &off}, {HandOffs: &off}, {Faults: &off}} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := s.Update(ctx, g, user.Patch{Preferences: &user.PreferencesPatch{Notifications: &n}})
				assert.NoError(t, err)
			}()
		}
		wg.Wait()

		got, err := s.Get(ctx, g)
		require.NoError(t, err)
		assert.Equal(t, user.Notifications{}, got.Preferences.Notifications, "round %d", round)
	}
}

// TestUserStore_AMenuPatchReplacesTheListsItNames holds that a patch of
// one organization's list keeps that organization's other lists and
// every other organization's, and that a patch knowing no menu, as a
// released client's, keeps them all (ADR-0429).
func TestUserStore_AMenuPatchReplacesTheListsItNames(t *testing.T) {
	ctx := context.Background()
	s := userpg.New(pool(t))
	g := grnOf("user", "menu")
	require.NoError(t, s.Create(ctx, user.New(g, "menu")))
	list := func(ids ...string) *[]string {
		out := append([]string{}, ids...)
		return &out
	}
	patch := func(p user.PreferencesPatch) user.Preferences {
		u, err := s.Update(ctx, g, user.Patch{Preferences: &p})
		require.NoError(t, err)
		return u.Preferences
	}
	acme, other := "grn:root/iam/organization/acme", "grn:root/iam/organization/other"

	patch(user.PreferencesPatch{Cowork: map[string]user.CoworkMenu{
		acme:  {Order: list("a", "b"), Hidden: list("c")},
		other: {Order: list("z")},
	}})
	got := patch(user.PreferencesPatch{Cowork: map[string]user.CoworkMenu{acme: {Order: list("b"), Favorites: list()}}})
	want := map[string]user.CoworkMenu{
		acme:  {Order: list("b"), Hidden: list("c"), Favorites: &[]string{}},
		other: {Order: list("z")},
	}
	assert.Equal(t, want, got.Cowork)

	language, off := "ko", false
	got = patch(user.PreferencesPatch{Language: &language, Notifications: &user.NotificationsPatch{Chats: &off}})
	assert.Equal(t, want, got.Cowork, "a patch that knows no menu leaves it")
	assert.False(t, got.Notifications.Chats)
}

// A person's menu of an organization goes with their membership, and the
// menus of all their organizations are bounded together.
func TestUserStore_MenusLeaveWithTheMembershipAndAreBounded(t *testing.T) {
	ctx := context.Background()
	w := newRegistrationWorld(t, "menubounds")
	other := grnOf("org", "menubounds-other")
	require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(other, "menubounds-other")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(other, w.owner, org.RoleMember)))
	keep := func(org string, ids []string) error {
		_, err := w.users.Update(ctx, w.owner, user.Patch{Preferences: &user.PreferencesPatch{
			Cowork: map[string]user.CoworkMenu{org: {Order: &ids, Collapsed: &ids, Hidden: &ids}},
		}})
		return err
	}
	menus := func() map[string]user.CoworkMenu {
		u, err := w.users.Get(ctx, w.owner)
		require.NoError(t, err)
		return u.Preferences.Cowork
	}
	require.NoError(t, keep(w.org.String(), []string{"a"}))
	require.NoError(t, keep(other.String(), []string{"b"}))

	require.NoError(t, w.orgs.RemoveMember(ctx, other, w.owner, ""))
	assert.Contains(t, menus(), w.org.String())
	assert.NotContains(t, menus(), other.String())

	// Each patch is within the lists' own bounds; together they are not.
	full := make([]string, user.MenuMaxIDs)
	for i := range full {
		full[i] = strings.Repeat("x", user.MenuMaxIDLength)
	}
	var err error
	written := 0
	for ; written < 4 && err == nil; written++ {
		err = keep("grn:root/iam/organization/big"+strconv.Itoa(written), full)
	}
	require.ErrorIs(t, err, user.ErrMenusTooLarge)
	assert.Equal(t, 3, written, "two fit and the third does not")
	assert.Len(t, menus(), 3, "the refused patch left nothing")
}
