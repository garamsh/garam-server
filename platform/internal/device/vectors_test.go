package device_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/device"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
	remotedevices "github.com/garamsh/garam/specs/remote-devices"
)

// held is a store with one list, which it gives to the judge of a claim
// or a leaving. It keeps nothing.
type held struct {
	device.Store
	entries []remote.Signed
}

func (h held) ClaimDevice(
	_ context.Context, _ grn.GRN, _ string,
	judge func(entries, leavings []remote.Signed) (remote.Hash, error),
) (remote.Hash, error) {
	return judge(h.entries, nil)
}

func (h held) PutLeaving(
	_ context.Context, _ grn.GRN, _ string, _ remote.Hash, _ bool,
	judge func(entries []remote.Signed) (remote.Signed, error),
) error {
	_, err := judge(h.entries)
	return err
}

// vectors reads one file of the spec's test vectors into v.
func vectors(t *testing.T, name string, v any) {
	t.Helper()
	data, err := remotedevices.Vectors.ReadFile("vectors/" + name)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, v))
}

func TestService_ClaimsAsTheSpecsVectorsSay(t *testing.T) {
	var file struct {
		Account string          `json:"account"`
		Entries []remote.Signed `json:"entries"`
		Cases   []struct {
			Name    string        `json:"name"`
			Claim   remote.Signed `json:"claim"`
			Session string        `json:"session"`
			Refused string        `json:"refused"`
		} `json:"cases"`
	}
	vectors(t, "sessions.json", &file)
	require.NotEmpty(t, file.Cases)
	owner, err := grn.Parse(file.Account)
	require.NoError(t, err)
	service := device.NewService(held{entries: file.Entries}, time.Now)

	for _, c := range file.Cases {
		t.Run(c.Name, func(t *testing.T) {
			// Which session claims which kind is not the vectors' matter.
			by := device.Claimant{Session: c.Session, App: true, Chat: true}
			_, err := service.Claim(t.Context(), owner, by, c.Claim)
			if c.Refused == "" {
				assert.NoError(t, err)
				return
			}
			code, _, _ := errorx.CodeOf(err)
			assert.Equal(t, "remote."+c.Refused, code, "%v", err)
		})
	}
}

func TestService_KeepsTheLeavingsTheSpecsVectorsTake(t *testing.T) {
	var file struct {
		Account string          `json:"account"`
		Entries []remote.Signed `json:"entries"`
		Cases   []struct {
			Name    string        `json:"name"`
			Leaving remote.Signed `json:"leaving"`
			Device  remote.Hash   `json:"device"`
			Refused string        `json:"refused"`
		} `json:"cases"`
	}
	vectors(t, "leaving.json", &file)
	require.NotEmpty(t, file.Cases)
	owner, err := grn.Parse(file.Account)
	require.NoError(t, err)
	service := device.NewService(held{entries: file.Entries}, time.Now)

	for _, c := range file.Cases {
		t.Run(c.Name, func(t *testing.T) {
			err := service.KeepLeaving(t.Context(), owner, "", c.Device, c.Leaving)
			// A relay refuses every leaving with the one reason.
			if c.Refused == "" {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, device.ErrLeaving)
		})
	}
}
