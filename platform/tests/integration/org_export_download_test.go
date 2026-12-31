package integration_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	"github.com/garamsh/garam-server/platform/internal/blob"
	"github.com/garamsh/garam-server/platform/internal/blob/memory"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/cli"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	operatorpg "github.com/garamsh/garam-server/platform/internal/operator/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	orgexportpg "github.com/garamsh/garam-server/platform/internal/orgexport/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// joins has a new person in the organization as role.
func (w exportWorld) joins(t *testing.T, name string, role org.Role) grn.GRN {
	t.Helper()
	who := grnOf("user", w.org.Identifier+"-"+name)
	require.NoError(t, w.users.Create(context.Background(), user.New(who, name)))
	require.NoError(t, w.orgs.AddMember(context.Background(), org.NewMembership(w.org, who, role)))
	return who
}

// told is what each person was told of the export id, by their GRN.
func (w exportWorld) told(t *testing.T, id string) map[string][]string {
	t.Helper()
	rows, err := w.pool.Query(context.Background(), `SELECT owner_grn, company FROM inbox_rows
		WHERE org_grn = $1 AND kind = 'company' AND of_type = 'company' AND of_id = $2 AND link = $3 ORDER BY seq`,
		w.org.String(), id, "grn:"+w.org.Identifier+"/iam/org-export/"+id)
	require.NoError(t, err)
	out := map[string][]string{}
	for rows.Next() {
		var who, what string
		require.NoError(t, rows.Scan(&who, &what))
		out[who] = append(out[who], what)
	}
	require.NoError(t, rows.Err())
	return out
}

// threePieces is a Part of more than two pieces' bytes.
var threePieces = partFunc(func(_ context.Context, _ grn.GRN, w orgexport.Writer) error {
	to, err := w.Create("large.bin", true)
	if err != nil {
		return err
	}
	_, err = io.CopyN(to, rand.Reader, 2*blob.UnsizedPieceSize+1000)
	return err
})

// alive is a session that goes on.
func alive(context.Context) error { return nil }

func TestOrgExport_ThreeAreBegunInADay(t *testing.T) {
	ctx := context.Background()
	w := newExportWorld(t, "exportthree")
	other := grnOf("org", "exportthree-other")
	require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(other, "Other")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(other, w.owner, org.RoleOwner)))
	var first orgexport.Export
	for i := range orgexport.MaxBegun {
		e := w.prepare(t)
		if i == 0 {
			first = e
		}
		require.NoError(t, w.rows.Cancel(ctx, w.org, e.ID))
	}
	refusedFor := func() time.Duration {
		t.Helper()
		_, err := w.ask(w.owner)
		var limit *orgexport.LimitError
		require.ErrorAs(t, err, &limit)
		return limit.After
	}
	assert.InDelta(t, 24*time.Hour, refusedFor(), float64(time.Minute))
	_, err := w.rows.Prepare(ctx, other, w.owner, 0, 1<<40)
	require.NoError(t, err, "another organization's are counted apart")

	w.run(t, `UPDATE org_exports SET asked_at = clock_timestamp() - interval '23 hours' WHERE id = $1`, first.ID)
	assert.InDelta(t, time.Hour, refusedFor(), float64(time.Minute))
	w.run(t, `UPDATE org_exports SET asked_at = clock_timestamp() - interval '24 hours 1 second' WHERE id = $1`, first.ID)
	w.prepare(t)
}

func TestOrgExport_TogetherTheyHoldTheDeploymentsRoom(t *testing.T) {
	ctx := context.Background()
	w := newExportWorld(t, "exportroom")
	other := grnOf("org", "exportroom-other")
	require.NoError(t, w.orgs.CreateOrg(ctx, org.NewOrganization(other, "Other")))
	require.NoError(t, w.orgs.AddMember(ctx, org.NewMembership(other, w.owner, org.RoleOwner)))
	large, err := w.rows.Prepare(ctx, w.org, w.owner, 150, 100)
	require.NoError(t, err, "one larger than the room is made while it is the only one")
	_, err = w.rows.Prepare(ctx, other, w.owner, 1, 150)
	require.ErrorIs(t, err, orgexport.ErrBusy)
	require.NoError(t, w.rows.Cancel(ctx, w.org, large.ID))

	store := memory.New()
	w.serve(t, store, w.orgs)
	made := w.becomes(t, w.prepare(t).ID, orgexport.Ready)
	held, err := w.rows.HeldBytes(ctx)
	require.NoError(t, err)
	assert.Equal(t, made.Size, held)
	_, err = w.rows.Prepare(ctx, other, w.owner, 10, made.Size+9)
	require.ErrorIs(t, err, orgexport.ErrBusy, "one that is ready holds its size")
	_, err = w.rows.Prepare(ctx, other, w.owner, 10, made.Size+10)
	require.NoError(t, err)
}

func TestOrgExport_EverybodyWhoRunsTheOrganizationIsTold(t *testing.T) {
	ctx := context.Background()
	w, store := newExportWorld(t, "exporttold"), memory.New()
	admin, suspended := w.joins(t, "admin", org.RoleAdmin), w.joins(t, "suspended", org.RoleOwner)
	w.run(t, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, suspended.String())
	service := orgexport.NewService(w.rows, store, nil, exportRoom, exportPace)
	e := w.prepare(t)
	assert.Equal(t, map[string][]string{w.owner.String(): {"export_asked"}, admin.String(): {"export_asked"}}, w.told(t, e.ID),
		"who did it among them, and no member")
	w.serve(t, store, w.orgs)
	w.becomes(t, e.ID, orgexport.Ready)

	for range 2 {
		_, pieces, err := service.Download(ctx, w.org, w.owner, e.ID, alive)
		require.NoError(t, err)
		for _, err := range pieces {
			require.NoError(t, err)
			assert.Contains(t, w.told(t, e.ID)[admin.String()], "export_downloaded", "they are told before the first byte")
		}
	}
	each := []string{"export_asked", "export_downloaded", "export_downloaded"}
	assert.Equal(t, map[string][]string{w.owner.String(): each, admin.String(): each}, w.told(t, e.ID))
	assert.Equal(t, 2, countRows(t, w.pool, `SELECT count(*) FROM org_changes WHERE operation = 'downloadOrgExport' AND kind = 'organization' AND item = $1`, e.ID))

	_, _, err := service.Download(ctx, w.org, admin, e.ID, alive)
	require.ErrorIs(t, err, orgexport.ErrNotAsker)
	require.NoError(t, w.rows.Delete(ctx, w.org, e.ID))
	_, _, err = service.Download(ctx, w.org, w.owner, e.ID, alive)
	require.ErrorIs(t, err, orgexport.ErrState)
}

func TestOrgExport_AFailureIsToldToWhoAsked(t *testing.T) {
	ctx := context.Background()
	w := newExportWorld(t, "exportfailtold")
	admin := w.joins(t, "admin", org.RoleAdmin)
	want := map[string][]string{w.owner.String(): {"export_asked", "export_failed"}, admin.String(): {"export_asked"}}

	forsaken := w.prepare(t)
	w.run(t, `UPDATE org_exports SET asked_at = clock_timestamp() - interval '2 hours'`)
	require.NoError(t, w.rows.Lapse(ctx, orgexport.Keep, time.Hour))
	assert.Equal(t, want, w.told(t, forsaken.ID))

	stopped := w.prepare(t)
	w.run(t, `UPDATE org_exports SET failures = $2 WHERE id = $1`, stopped.ID, orgexport.MaxFailures)
	_, taken, err := w.rows.Take(ctx, time.Minute)
	require.NoError(t, err)
	require.False(t, taken)
	assert.Equal(t, want, w.told(t, stopped.ID))

	tooLarge := w.prepare(t)
	try, _, err := w.rows.Take(ctx, time.Minute)
	require.NoError(t, err)
	require.NoError(t, w.rows.Abandon(ctx, try))
	assert.Equal(t, want, w.told(t, tooLarge.ID))
}

// TestOrgExport_ADownloadNobodyCanBeToldOfSendsNothing: neither the line
// nor the rows of the Inbox stay without the other, and no byte is sent.
func TestOrgExport_ADownloadNobodyCanBeToldOfSendsNothing(t *testing.T) {
	ctx := context.Background()
	for name, refuse := range map[string][2]string{
		"the line":  {"org_changes", "operation IS DISTINCT FROM 'downloadOrgExport'"},
		"the Inbox": {"inbox_rows", "company IS DISTINCT FROM 'export_downloaded'"},
	} {
		t.Run(name, func(t *testing.T) {
			w, store := newExportWorld(t, "exportuntold"), memory.New()
			e := w.prepare(t)
			w.serve(t, store, w.orgs)
			w.becomes(t, e.ID, orgexport.Ready)
			w.run(t, `ALTER TABLE `+refuse[0]+` ADD CONSTRAINT refused_by_a_test CHECK (`+refuse[1]+`) NOT VALID`)
			defer w.run(t, `ALTER TABLE `+refuse[0]+` DROP CONSTRAINT refused_by_a_test`)
			_, pieces, err := orgexport.NewService(w.rows, store, nil, exportRoom, exportPace).Download(ctx, w.org, w.owner, e.ID, alive)
			require.NoError(t, err)
			answers := 0
			for piece, err := range pieces {
				answers++
				assert.Empty(t, piece)
				require.Error(t, err)
			}
			assert.Equal(t, 1, answers)
			assert.Equal(t, []string{"export_asked"}, w.told(t, e.ID)[w.owner.String()])
			assert.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM org_changes WHERE operation = 'downloadOrgExport'`))
		})
	}
}

// TestOrgExport_ADownloadIsCutWithinOnePiece ends a download's right
// after its first piece, and sees no second one.
func TestOrgExport_ADownloadIsCutWithinOnePiece(t *testing.T) {
	ctx := context.Background()
	signedOut := errors.New("the session has ended")
	member := `WHERE org_grn = $1 AND user_grn = $2`
	for name, end := range map[string]func(t *testing.T, w exportWorld, id string) error{
		"nothing": func(*testing.T, exportWorld, string) error { return nil },
		"it is deleted": func(t *testing.T, w exportWorld, id string) error {
			require.NoError(t, w.rows.Delete(ctx, w.org, id))
			return nil
		},
		"its reader is taken down": func(t *testing.T, w exportWorld, _ string) error {
			w.run(t, `UPDATE org_members SET role = 'admin' `+member, w.org.String(), w.owner.String())
			return nil
		},
		"its reader is suspended": func(t *testing.T, w exportWorld, _ string) error {
			w.run(t, `UPDATE org_members SET suspended_at = now() `+member, w.org.String(), w.owner.String())
			return nil
		},
		"its reader is suspended and the file is there": func(t *testing.T, w exportWorld, _ string) error {
			w.run(t, `ALTER TABLE org_members DISABLE TRIGGER org_export_owner_left`)
			t.Cleanup(func() { w.run(t, `ALTER TABLE org_members ENABLE TRIGGER org_export_owner_left`) })
			w.run(t, `UPDATE org_members SET suspended_at = now() `+member, w.org.String(), w.owner.String())
			return nil
		},
		"its reader is removed": func(t *testing.T, w exportWorld, _ string) error {
			w.run(t, `DELETE FROM org_members `+member, w.org.String(), w.owner.String())
			return nil
		},
		"its reader signs out": func(*testing.T, exportWorld, string) error { return signedOut },
	} {
		t.Run(name, func(t *testing.T) {
			w, store := newExportWorld(t, "exportcut"), memory.New()
			e := w.prepare(t)
			// The objects of what ends stay in the store: what stops the
			// download is not that they are gone.
			stop := w.serve(t, store, threePieces)
			w.becomes(t, e.ID, orgexport.Ready)
			stop()
			var ended error
			size, pieces, err := orgexport.NewService(w.rows, store, nil, exportRoom, exportPace).Download(ctx, w.org, w.owner, e.ID,
				func(context.Context) error { return ended })
			require.NoError(t, err)
			var got bytes.Buffer
			var cut error
			for piece, err := range pieces {
				if err != nil {
					cut = err
					break
				}
				first := got.Len() == 0
				got.Write(piece)
				if first {
					ended = end(t, w, e.ID)
				}
			}
			if name == "nothing" {
				require.NoError(t, cut)
				assert.EqualValues(t, size, got.Len())
				assert.Equal(t, "PK\x03\x04", got.String()[:4])
				return
			}
			require.Error(t, cut)
			assert.Equal(t, blob.UnsizedPieceSize, got.Len())
			if ended != nil {
				assert.ErrorIs(t, cut, signedOut)
			} else {
				assert.ErrorIs(t, cut, orgexport.ErrEnded)
			}
		})
	}
}

func TestOrgExport_ListsThePagesOfItsRows(t *testing.T) {
	ctx := context.Background()
	w, store := newExportWorld(t, "exportpages"), memory.New()
	var asked []string
	for range orgexport.MaxBegun {
		e := w.prepare(t)
		asked = append([]string{e.ID}, asked...)
		if len(asked) < orgexport.MaxBegun {
			require.NoError(t, w.rows.Cancel(ctx, w.org, e.ID))
		}
	}
	waiting := w.state(t, asked[0])
	assert.Nil(t, waiting.StartedAt, "it waits for its turn")
	on := grn.New(w.org.Identifier, "document", "page")
	w.serve(t, store, partFunc(func(_ context.Context, _ grn.GRN, to orgexport.Writer) error {
		for _, item := range []orgexport.Item{{Kind: "task", ID: "t"}, {Kind: "comment", ID: "b", On: on}, {Kind: "comment", ID: "a", On: on}} {
			to.Pass(item)
		}
		return nil
	}))
	ready := w.becomes(t, asked[0], orgexport.Ready)
	require.NotNil(t, ready.StartedAt)

	var ids []string
	page := listfilter.Page{Size: 2}
	for {
		rows, err := w.rows.List(ctx, w.org, page.Filter())
		require.NoError(t, err)
		rows, next := listfilter.Cut(rows, page, func(e orgexport.Export) listfilter.Cursor { return listfilter.At(e.AskedAt, e.ID) })
		for _, e := range rows {
			ids = append(ids, e.ID)
		}
		if next == nil {
			break
		}
		two := int32(2)
		page, err = listfilter.ParsePage(&two, next, 100)
		require.NoError(t, err)
	}
	assert.Equal(t, asked, ids)

	missing, err := w.rows.Passed(ctx, w.org, ready.ID, listfilter.Filter{Limit: 2})
	require.NoError(t, err)
	assert.Equal(t, []orgexport.Item{{Kind: "comment", ID: "a", On: on}, {Kind: "comment", ID: "b", On: on}}, missing)
	missing, err = w.rows.Passed(ctx, w.org, ready.ID, listfilter.Filter{After: listfilter.Cursor{Key: "comment", ID: "b"}})
	require.NoError(t, err)
	assert.Equal(t, []orgexport.Item{{Kind: "task", ID: "t"}}, missing)
	_, err = w.rows.Get(ctx, grnOf("org", "another"), ready.ID)
	assert.ErrorIs(t, err, orgexport.ErrNotFound)
}

// TestOrgExport_OverItsRoutes has an owner prepare, download, cancel and
// delete over the server's own routes, on a database that refuses a line
// of the log nobody is named for.
func TestOrgExport_OverItsRoutes(t *testing.T) {
	ctx := context.Background()
	w, store := newExportWorld(t, "exportroutes"), memory.New()
	shipped, err := cli.PoolConfig(os.Getenv("GARAM_TEST_DATABASE_URL"))
	require.NoError(t, err)
	strict := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), func(cfg *pgxpool.Config) {
		cfg.PrepareConn = shipped.PrepareConn
		cfg.ConnConfig.RuntimeParams["garam.require_actor"] = "on"
	})
	token, err := authn.NewToken()
	require.NoError(t, err)
	require.NoError(t, authnpg.NewSessionStore(w.pool).Create(ctx, token, authn.NewSession(w.owner, time.Hour)))
	exports := orgexport.NewService(orgexportpg.New(strict, keySpace(t, strict).Scoped(seal.Exports)), store, nil, exportRoom, exportPace)
	srv := api.NewServer(userpg.New(strict), orgpg.New(strict), botpg.NewExecutionStore(strict), operatorpg.New(strict), nil,
		authnpg.NewSessionStore(strict), nil, nil, nil, nil, newCurrentDecisions(strict),
		cli.NewAuthorityService(strict, newCurrentDecisions(strict)),
		api.Config{SessionTTL: time.Hour, TokenURL: "https://machine.garam.test/oauth/token"}).
		WithOrgExports(exports).WithCowork(documentpg.New(strict, yjsEngine(t), spaceKeys(t)))
	server := httptest.NewServer(apigen.HandlerWithOptions(srv, apigen.StdHTTPServerOptions{
		ErrorHandlerFunc: api.BindingError,
		Middlewares:      cli.APIMiddlewares(func(next http.Handler) http.Handler { return next }),
	}))
	t.Cleanup(server.Close)
	do := func(method, path string, status int) []byte {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, server.URL+"/v1/orgs/"+w.org.Identifier+"/exports"+path, nil)
		require.NoError(t, err)
		req.AddCookie(&http.Cookie{Name: "garam_session", Value: token})
		res, err := server.Client().Do(req)
		require.NoError(t, err)
		defer func() { _ = res.Body.Close() }()
		body, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		require.Equal(t, status, res.StatusCode, "%s %s: %s", method, path, body)
		return body
	}
	latest := func() string {
		rows, err := w.rows.List(ctx, w.org, listfilter.Filter{Limit: 1})
		require.NoError(t, err)
		return rows[0].ID
	}

	do("POST", "", http.StatusCreated)
	canceled := latest()
	do("POST", "", http.StatusConflict)
	do("POST", "/"+canceled+"/cancellation", http.StatusNoContent)
	do("POST", "", http.StatusCreated)
	made := latest()
	w.serve(t, store, threePieces)
	size := w.becomes(t, made, orgexport.Ready).Size
	whole := do("GET", "/"+made+"/file", http.StatusOK)
	assert.EqualValues(t, size, len(whole))
	do("DELETE", "/"+made, http.StatusNoContent)
	do("GET", "/"+made+"/file", http.StatusConflict)

	rows, err := w.pool.Query(ctx, `SELECT operation, kind, item, actor_kind, actor_grn, coalesce(before ->> 'state', ''), coalesce(after ->> 'state', ''),
		session_id IS NOT NULL FROM org_changes WHERE org_grn = $1 AND operation LIKE '%OrgExport' ORDER BY id`, w.org.String())
	require.NoError(t, err)
	type line struct{ operation, item, before, after string }
	var lines []line
	for rows.Next() {
		var l line
		var kind, actorKind, actor string
		var session bool
		require.NoError(t, rows.Scan(&l.operation, &kind, &l.item, &actorKind, &actor, &l.before, &l.after, &session))
		assert.Equal(t, []string{"organization", "person", w.owner.String()}, []string{kind, actorKind, actor})
		assert.True(t, session, "a line says by which sign-in")
		lines = append(lines, l)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []line{
		{"prepareOrgExport", canceled, "", "preparing"},
		{"cancelOrgExport", canceled, "preparing", "canceled"},
		{"prepareOrgExport", made, "", "preparing"},
		{"downloadOrgExport", made, "", ""},
		{"deleteOrgExport", made, "ready", "deleted"},
	}, lines)
}
