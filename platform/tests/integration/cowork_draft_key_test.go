package integration_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const (
	draftKeyPath = "/v1/orgs/acme/cowork/draft-key"
	// draftKeysMigration is the one that adds the table of the keys.
	draftKeysMigration = 241
)

// suitePool is another pool on the database the test already filled:
// pool empties it.
func suitePool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	return connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil)
}

func personGRN(name string) grn.GRN { return grn.New(grn.RootOwner, "user", name) }

// TestCoworkDraftKey_IsAnsweredToAMembersOwnBrowserAlone holds ADR-0440
// decision 7: the key is the asking member's own, and no other session,
// person or credential is answered it.
func TestCoworkDraftKey_IsAnsweredToAMembersOwnBrowserAlone(t *testing.T) {
	h := newCoworkHTTP(t)
	h.api.WithDraftKeys(h.store)
	ctx := context.Background()
	p := suitePool(t)
	ask := func(who string) (int, http.Header, []byte) {
		t.Helper()
		status, header, out := h.do(who, http.MethodPost, draftKeyPath, nil)
		key, _ := out["key"].(string)
		raw, err := base64.StdEncoding.DecodeString(key)
		require.NoError(t, err)
		return status, header, raw
	}

	status, header, ada := ask("ada")
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, "no-store", header.Get("Cache-Control"))
	assert.Len(t, ada, 32)
	_, _, again := ask("ada")
	assert.Equal(t, ada, again, "the same ever after")
	status, _, bob := ask("bob")
	require.Equal(t, http.StatusOK, status)
	assert.NotEqual(t, ada, bob, "each person has their own")

	var sealed []byte
	require.NoError(t, p.QueryRow(ctx, `SELECT draft_key FROM cowork_draft_keys WHERE user_grn = $1`, personGRN("ada").String()).Scan(&sealed))
	assert.False(t, bytes.Contains(sealed, ada), "the row holds it sealed")

	status, header, _ = ask("eve")
	assert.Equal(t, http.StatusForbidden, status, "a member of another organization")
	assert.Equal(t, "no-store", header.Get("Cache-Control"), "nor is a refusal kept")
	status, header, _ = ask("nobody")
	assert.Equal(t, http.StatusUnauthorized, status, "no session")
	assert.Equal(t, "no-store", header.Get("Cache-Control"))

	// The same person, over a session that is no browser's.
	token, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, authnpg.NewSessionStore(p).Create(ctx, token, authn.NewSession(personGRN("ada"), time.Hour)))
	execSQL(t, p, `UPDATE sessions SET kind = 'cli' WHERE token_hash = $1`, authn.HashToken(token))
	h.tokens["ada on a command line"] = token
	status, _, _ = ask("ada on a command line")
	assert.Equal(t, http.StatusForbidden, status)

	h.decisions.forbid(personGRN("bob"), org.ActionDocumentRead)
	status, _, _ = ask("bob")
	assert.Equal(t, http.StatusForbidden, status, "a member who may not read pages")

	require.NoError(t, h.orgs.RemoveMember(ctx, h.acme, personGRN("bob"), org.RoleOwner))
	status, _, _ = ask("bob")
	assert.Equal(t, http.StatusForbidden, status, "a removed member")
}

// TestCoworkDraftKey_GoesWithWhatItIsOf removes each thing a key hangs
// from and counts the keys left.
func TestCoworkDraftKey_GoesWithWhatItIsOf(t *testing.T) {
	ctx := context.Background()
	for name, remove := range map[string]func(*coworkHTTP) error{
		"the membership": func(h *coworkHTTP) error {
			return h.orgs.RemoveMember(ctx, h.acme, personGRN("bob"), org.RoleOwner)
		},
		"the account":      func(h *coworkHTTP) error { return userpg.New(suitePool(t)).Delete(ctx, personGRN("bob")) },
		"the organization": func(h *coworkHTTP) error { return deleteOrg(ctx, h.orgs, h.acme) },
	} {
		t.Run(name, func(t *testing.T) {
			h := newCoworkHTTP(t)
			_, err := h.store.DraftKey(ctx, h.acme, personGRN("bob"))
			require.NoError(t, err)
			held := func() int {
				return countRows(t, suitePool(t), `SELECT count(*) FROM cowork_draft_keys WHERE user_grn = $1`, personGRN("bob").String())
			}
			require.Equal(t, 1, held())
			require.NoError(t, remove(h))
			assert.Zero(t, held())
		})
	}
}

// TestCoworkDraftKey_TwoFirstAskingsAreAnsweredOneKey asks at once, of
// a person who has none.
func TestCoworkDraftKey_TwoFirstAskingsAreAnsweredOneKey(t *testing.T) {
	h := newCoworkHTTP(t)
	ctx := context.Background()
	for _, who := range []string{"ada", "bob"} {
		keys := make([][]byte, 8)
		var wg sync.WaitGroup
		for i := range keys {
			wg.Go(func() {
				key, err := h.store.DraftKey(ctx, h.acme, personGRN(who))
				assert.NoError(t, err)
				keys[i] = key
			})
		}
		wg.Wait()
		for _, key := range keys {
			assert.Equal(t, keys[0], key)
		}
	}
}

// TestCoworkDraftKey_StaysUnderItsOwnRowAndKey moves a sealed key to
// another person, and deletes the space key it is under.
func TestCoworkDraftKey_StaysUnderItsOwnRowAndKey(t *testing.T) {
	h := newCoworkHTTP(t)
	ctx := context.Background()
	p := suitePool(t)
	ada, err := h.store.DraftKey(ctx, h.acme, personGRN("ada"))
	require.NoError(t, err)
	_, err = h.store.DraftKey(ctx, h.acme, personGRN("bob"))
	require.NoError(t, err)

	execSQL(t, p, `DELETE FROM cowork_space_keys WHERE owner_grn = $1`, h.acme.String())
	got, err := h.store.DraftKey(ctx, h.acme, personGRN("ada"))
	require.NoError(t, err)
	assert.Equal(t, ada, got, "the version a draft key is under stays")

	// Bob's row takes ada's sealed key and the identifier it was sealed
	// under, so only the person it names differs.
	var id string
	var sealed []byte
	require.NoError(t, p.QueryRow(ctx, `DELETE FROM cowork_draft_keys WHERE user_grn = $1 RETURNING id, draft_key`,
		personGRN("ada").String()).Scan(&id, &sealed))
	execSQL(t, p, `UPDATE cowork_draft_keys SET id = $2, draft_key = $3 WHERE user_grn = $1`, personGRN("bob").String(), id, sealed)
	_, err = h.store.DraftKey(ctx, h.acme, personGRN("bob"))
	assert.True(t, errorx.IsKind(err, errorx.KindDataLoss), "%v", err)
}

// TestCoworkDraftKey_AMemberRemovedAsTheyAskIsRefused asks the store for
// a person whose membership went after the route let them through: before
// the key is made, and between its making and its reading.
func TestCoworkDraftKey_AMemberRemovedAsTheyAskIsRefused(t *testing.T) {
	h := newCoworkHTTP(t)
	ctx := context.Background()
	_, err := h.store.DraftKey(ctx, h.acme, personGRN("eve"))
	assert.ErrorIs(t, err, document.ErrDraftKeyNoMember)

	// A row that is not there when it is read back, as the removal's
	// cascade leaves it.
	p := suitePool(t)
	execSQL(t, p, `CREATE FUNCTION draft_key_gone() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RETURN NULL; END'`)
	t.Cleanup(func() { execSQL(t, p, `DROP FUNCTION draft_key_gone CASCADE`) })
	execSQL(t, p, `CREATE TRIGGER draft_key_gone BEFORE INSERT ON cowork_draft_keys FOR EACH ROW EXECUTE FUNCTION draft_key_gone()`)
	_, err = h.store.DraftKey(ctx, h.acme, personGRN("bob"))
	assert.ErrorIs(t, err, document.ErrDraftKeyNoMember)
}
