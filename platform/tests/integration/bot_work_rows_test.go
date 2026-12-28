package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	botrecordpg "github.com/garamsh/garam-server/platform/internal/botrecord/postgres"
	"github.com/garamsh/garam-server/platform/internal/botwork"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// workRow is a person with one work name, stored as the release before
// ADR-0472 stored it.
type workRow struct {
	pool    *pgxpool.Pool
	docs    *documentpg.Store
	users   *userpg.Store
	owner   grn.GRN
	bot     string
	session string
	id      string
}

func newWorkRow(t *testing.T) *workRow {
	t.Helper()
	ctx := context.Background()
	p := pool(t)
	w := &workRow{pool: p, docs: documentpg.New(p, yjsEngine(t), spaceKeys(t)), users: userpg.New(p), id: uuid.NewString()}
	w.owner = createPerson(t, w.users, "workrow-"+uuid.NewString()[:8])
	w.bot = declarePersonal(t, botrecordpg.New(p), w.owner, "Reviewer").GRN.String()

	token := uuid.NewString()
	sessions := authnpg.NewSessionStore(p)
	require.NoError(t, sessions.Create(ctx, token, authn.NewSession(w.owner, time.Hour)))
	s, err := sessions.Get(ctx, token)
	require.NoError(t, err)
	w.session = s.ID
	execSQL(t, p, `INSERT INTO bot_work_pcs (session_id, owner_grn, revision, heard_at) VALUES ($1, $2, 1, now())`,
		w.session, w.owner.String())

	require.NoError(t, w.docs.Scoped(seal.WorkNames).WithPages(ctx, "keep a work name",
		func(tx pgx.Tx, keys seal.PageKeys) error {
			page, err := keys.Write(ctx, seal.Owner{GRN: w.owner.String(), Person: true}, w.id)
			if err != nil {
				return err
			}
			sealed, err := page.Seal(w.place(), []byte("Review"))
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO bot_work_names
				(row_id, session_id, entry_id, owner_grn, bot_grn, state, started_at, key_version, name_sealed)
				VALUES ($1, $2, 'one', $3, $4, 'running', now(), $5, $6)`,
				w.id, w.session, w.owner.String(), w.bot, page.Version(), sealed)
			return err
		}))
	return w
}

func (w *workRow) place() seal.Place {
	return seal.Place{Column: botwork.ColumnName, Row: w.owner.String() + " " + w.bot + " " + w.id}
}

func (w *workRow) count(t *testing.T) int {
	t.Helper()
	return countRows(t, w.pool, `SELECT count(*) FROM bot_work_names WHERE row_id = $1`, w.id)
}

// The rows of the release before go with the person, the sign-in and
// the bot they belong to, though nothing else reads them any more.
func TestBotWorkRows_GoWithWhatTheyBelongTo(t *testing.T) {
	ctx := context.Background()
	for name, gone := range map[string]func(*testing.T, *workRow){
		"the person": func(t *testing.T, w *workRow) { require.NoError(t, w.users.Delete(ctx, w.owner)) },
		"the sign-in": func(t *testing.T, w *workRow) {
			require.NoError(t, authnpg.NewSessionStore(w.pool).Revoke(ctx, w.owner, w.session))
		},
		"the bot": func(t *testing.T, w *workRow) {
			execSQL(t, w.pool, `DELETE FROM personal_bots WHERE grn = $1`, w.bot)
		},
		"the bot's owner": func(t *testing.T, w *workRow) {
			other := createPerson(t, w.users, "workother-"+uuid.NewString()[:8])
			execSQL(t, w.pool, `UPDATE personal_bots SET owner_grn = $2 WHERE grn = $1`, w.bot, other.String())
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorkRow(t)
			require.Equal(t, 1, w.count(t))
			gone(t, w)
			assert.Zero(t, w.count(t))
		})
	}
}

// A key is deleted once no row is under it, so the rows left here are
// sealed again with every other.
func TestBotWorkRows_AreSealedAgainAsAKeyChanges(t *testing.T) {
	ctx := context.Background()
	w := newWorkRow(t)
	all, err := w.docs.SpaceKeys(ctx)
	require.NoError(t, err)
	for _, k := range all {
		if k.Owner == w.owner.String() {
			_, err = w.docs.Rotate(ctx, k)
			require.NoError(t, err)
		}
	}
	require.NoError(t, w.docs.Seal(ctx))
	assert.Equal(t, 1, countRows(t, w.pool,
		`SELECT count(*) FROM bot_work_names WHERE row_id = $1 AND key_version = 2`, w.id))
}
