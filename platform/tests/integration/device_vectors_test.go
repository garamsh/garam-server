package integration_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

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
	service := device.NewService(store, time.Now)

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
					err = service.BeginList(ctx, owner, entry, nil, "")
				} else {
					err = appendAsBefore(t, service, store, owner, c.ID, c.Entries[:i+1])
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

func TestDeviceVectors_TheRelayTakesTheEnvelopesTheSpecTakes(t *testing.T) {
	var file struct {
		Account string          `json:"account"`
		Entries []remote.Signed `json:"entries"`
		Leaving remote.Signed   `json:"leaving"`
		Cases   []struct {
			Name     string          `json:"name"`
			Now      int64           `json:"now"`
			Envelope remote.Envelope `json:"envelope"`
			Refused  string          `json:"refused"`
		} `json:"cases"`
	}
	vectors(t, "envelopes.json", &file)
	p, store, owner := vectorOwner(t, file.Account)
	var at int64
	service := device.NewService(store, func() time.Time { return time.UnixMilli(at) })
	ctx := t.Context()
	list, err := remote.ReadList(file.Account, file.Entries, nil)
	require.NoError(t, err)
	require.NoError(t, service.BeginList(ctx, owner, file.Entries[0], nil, ""))
	for i := 2; i <= len(file.Entries); i++ {
		require.NoError(t, appendAsBefore(t, service, store, owner, list.ID(), file.Entries[:i]))
	}
	_, _, left, err := service.Leave(ctx, file.Leaving)
	require.NoError(t, err)
	require.True(t, left)

	// The reasons a relay refuses for. The others need the recipient's
	// keys or what it took before.
	relays := []string{"", "size", "form", "version", "sender", "signature", "ciphertext", "class", "clock", "ended"}
	run := 0
	for _, c := range file.Cases {
		// Where two things are wrong, which one is told is a device's to
		// say. A voided browser is one host's matter, and a number that
		// ended is the recipient's.
		if !slices.Contains(relays, c.Refused) || strings.HasPrefix(c.Name, "two faults") ||
			c.Name == "from a browser this host voided" || c.Name == "a kept number that has ended" {
			continue
		}
		run++
		t.Run(c.Name, func(t *testing.T) {
			execSQL(t, p, `DELETE FROM remote_envelopes`)
			at = c.Now
			// The session that sends is that of the device the head names,
			// where the head can be read.
			var head remote.Head
			_ = json.Unmarshal(c.Envelope.Head, &head)
			err := service.Send(t.Context(), owner, "", head.From, c.Envelope, false)
			kept := countRows(t, p, `SELECT count(*) FROM remote_envelopes`)
			switch c.Refused {
			case "":
				require.NoError(t, err)
				assert.Equal(t, 1, kept)
				return
			case "sender":
				assert.ErrorIs(t, err, device.ErrUnknownDevice)
			default:
				refusedAs(t, c.Refused, err)
			}
			assert.Zero(t, kept)
		})
	}
	assert.Greater(t, run, 30, "the cases a relay has a say in")
}
