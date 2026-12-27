package integration_test

import (
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/device"
	devicepg "github.com/garamsh/garam-server/platform/internal/device/postgres"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
	remotedevices "github.com/garamsh/garam/specs/remote-devices"
)

// vectors reads one file of the spec's test vectors into v.
func vectors(t *testing.T, name string, v any) {
	t.Helper()
	data, err := remotedevices.Vectors.ReadFile("vectors/" + name)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, v))
}

// vectorOwner is the person the vectors are of, kept as a user.
func vectorOwner(t *testing.T, account string) (*pgxpool.Pool, *devicepg.Store, grn.GRN) {
	t.Helper()
	p := pool(t)
	owner, err := grn.Parse(account)
	require.NoError(t, err)
	require.NoError(t, userpg.New(p).Create(t.Context(), user.New(owner, owner.Identifier)))
	return p, devicepg.New(p), owner
}

// refusedAs checks that err refuses with the reason of the spec, and
// that there is none where reason is empty.
func refusedAs(t *testing.T, reason string, err error) {
	t.Helper()
	if reason == "" {
		assert.NoError(t, err)
		return
	}
	code, _, _ := errorx.CodeOf(err)
	assert.Equal(t, "remote."+reason, code, "%v", err)
}

func TestDeviceVectors_TheRelayTakesTheListsTheSpecTakes(t *testing.T) {
	var file struct {
		Account string `json:"account"`
		Cases   []struct {
			Name    string          `json:"name"`
			Entries []remote.Signed `json:"entries"`
			Refused string          `json:"refused"`
			ID      remote.Hash     `json:"id"`
			Newest  remote.Hash     `json:"newest"`
		} `json:"cases"`
	}
	vectors(t, "list.json", &file)
	require.NotEmpty(t, file.Cases)
	p, store, owner := vectorOwner(t, file.Account)
	service := device.NewService(store)

	for _, c := range file.Cases {
		t.Run(c.Name, func(t *testing.T) {
			ctx := t.Context()
			execSQL(t, p, `DELETE FROM remote_lists`)
			reason := c.Refused
			// A relay tells two lists apart from a late entry no more
			// than by where the entry goes on from.
			if reason == "fork" {
				reason = "previous"
			}
			taken := len(c.Entries)
			if reason != "" {
				taken--
			}
			for i, entry := range c.Entries {
				var err error
				if i == 0 {
					err = service.BeginList(ctx, owner, entry, nil)
				} else {
					err = service.Append(ctx, owner, c.ID, entry)
				}
				if i < taken {
					require.NoError(t, err, "entry %d", i+1)
					continue
				}
				refusedAs(t, reason, err)
			}
			head, err := store.Head(ctx, owner)
			if taken == 0 {
				assert.ErrorIs(t, err, device.ErrNoList)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, device.Head{List: c.ID, Sequence: int64(taken), Last: c.Newest}, head)
		})
	}
}
