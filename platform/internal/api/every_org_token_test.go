package api_test

import (
	"encoding/base64"
	"fmt"
	"hash/fnv"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	api "github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
)

// TestEveryOrgToken_OfAHundredOrganizationsFitsAURL holds the room a
// place takes, with the longest there is: an open task's.
func TestEveryOrgToken_OfAHundredOrganizationsFitsAURL(t *testing.T) {
	at := time.Date(2026, 12, 23, 1, 2, 3, 456789000, time.UTC).Format(time.RFC3339Nano)
	in := map[string]listfilter.Cursor{}
	for i := range 100 {
		in[fmt.Sprintf("grn:root/iam/org/organization-%d", i)] = listfilter.Cursor{Key: "2 " + at, ID: uuid.NewString()}
	}

	token := api.PlacesToken(in)
	assert.Less(t, len("/v1/me/cowork/tasks?pageSize=100&pageToken="+token), 4096)
	for part, c := range in {
		assert.Equal(t, c, api.PlaceIn(t, token, part))
	}
}

// TestEveryOrgToken_WritesBackExactlyWhatItRead holds each form a key
// and an identifier are shortened to, and those it keeps as text.
func TestEveryOrgToken_WritesBackExactlyWhatItRead(t *testing.T) {
	for _, c := range []listfilter.Cursor{
		{Key: "2026-12-23T01:02:03Z", ID: "n3"},
		{Key: "2026-12-23T01:02:03.000000007Z", ID: "n3"},
		{Key: "0001-01-01T00:00:00Z", ID: uuid.NewString()},
		{Key: "41"},
		{Key: "0041", ID: "AA2F6A0C-6B5B-4E0B-9C43-3A8E0B0E9B10"},
		{Key: "0", ID: "grn:acme/iam/group/all"},
		{Key: "300 2026-12-23T01:02:03Z", ID: uuid.NewString()},
	} {
		assert.Equal(t, c, api.PlaceIn(t, api.PlacesToken(map[string]listfilter.Cursor{"of": c}), "of"), c.Key)
	}
}

// sharingParts are two organizations with the same short hash, found
// rather than written down so they stay so.
func sharingParts(t *testing.T) (string, string) {
	t.Helper()
	seen := map[uint32]string{}
	for i := range 1 << 22 {
		part := fmt.Sprintf("grn:root/iam/org/organization-%d", i)
		h := fnv.New32a()
		_, _ = h.Write([]byte(part))
		if other, ok := seen[h.Sum32()]; ok {
			return other, part
		}
		seen[h.Sum32()] = part
	}
	t.Fatal("no two parts share a short hash")
	return "", ""
}

// TestEveryOrgToken_TwoPartsOfOneShortHashKeepTheirPlaces holds that an
// organization whose identifier hashes as another's does not take its
// place.
func TestEveryOrgToken_TwoPartsOfOneShortHashKeepTheirPlaces(t *testing.T) {
	a, b := sharingParts(t)
	in := map[string]listfilter.Cursor{a: {Key: "1"}, b: {Key: "2"}}

	token := api.PlacesToken(in)
	for part, c := range in {
		assert.Equal(t, c, api.PlaceIn(t, token, part, a, b))
	}

	// A place written while a was the only one of its hash is no one's
	// once they meet: both are read from the start.
	before := api.PlacesToken(map[string]listfilter.Cursor{a: {Key: "1"}})
	for part := range in {
		assert.Zero(t, api.PlaceIn(t, before, part, a, b))
	}
}

// TestListMyChats_RefusesATokenItDidNotWrite holds that a token that
// reads as none of its own is the caller's mistake and no
// organization's failure.
func TestListMyChats_RefusesATokenItDidNotWrite(t *testing.T) {
	f := newEveryOrgFixture(t)
	f.decisions.ExpectedCalls = nil
	raw := func(b ...byte) string { return base64.RawURLEncoding.EncodeToString(b) }
	for name, token := range map[string]string{
		"no base64":             "%25%25",
		"a list's of one":       listfilter.Cursor{Key: "1", ID: "x"}.Token(),
		"another version":       raw(2, 0),
		"cut short":             raw(1, 0, 0, 0),
		"a length past its end": raw(1, 0, 0, 0, 0, 1, 0xff, 0xff, 0x03),
		"an unknown key form":   raw(1, 0x3f, 0, 0, 0, 1, 0),
		"no count in its place": api.PlacesToken(map[string]listfilter.Cursor{"of": {Key: "many", ID: "x"}}),
	} {
		t.Run(name, func(t *testing.T) {
			rec := f.do(t, "GET", "/me/chats?pageToken="+token, "", f.member)
			assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		})
	}
	require.Empty(t, f.decisions.Calls, "nothing is read for a token that is refused")
}
