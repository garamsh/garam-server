package integration_test

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/blob/memory"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	orgexportpg "github.com/garamsh/garam-server/platform/internal/orgexport/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// companyInbox is an organization two people run, whose file ada asks
// for, and carl, a member of it.
type companyInbox struct {
	*coworkHTTP
	rows *orgexportpg.Store
}

func newCompanyInbox(t *testing.T) companyInbox {
	t.Helper()
	h := newCoworkHTTP(t)
	h.moveTasks(true)
	_, err := h.db.Exec(context.Background(), `INSERT INTO task_moving (org_grn, moved_at) VALUES ($1, now())`, orgRootGRN("other").String())
	require.NoError(t, err)
	h.member("carl")
	w := companyInbox{coworkHTTP: h, rows: orgexportpg.New(h.db, keySpace(t, h.db).Scoped(seal.Exports))}
	w.role("bob", org.RoleAdmin)
	return w
}

func (w companyInbox) run(statement string, args ...any) {
	w.t.Helper()
	_, err := w.db.Exec(context.Background(), statement, args...)
	require.NoError(w.t, err)
}

func (w companyInbox) role(who string, role org.Role) {
	w.t.Helper()
	w.run(`UPDATE org_members SET role = $3 WHERE org_grn = $1 AND user_grn = $2`, w.acme.String(), w.user(who), string(role))
}

// asks has ada ask for a file, and answers its ID and its link.
func (w companyInbox) asks() (id, link string) {
	w.t.Helper()
	e, err := w.rows.Prepare(context.Background(), w.acme, grn.New(grn.RootOwner, user.ServiceType, "ada"), 0, 1<<40)
	require.NoError(w.t, err)
	return e.ID, "grn:acme/iam/org-export/" + e.ID
}

// readies has the file id made, and answers what it is downloaded from.
func (w companyInbox) readies(id string) orgexport.Service {
	w.t.Helper()
	store := memory.New()
	exportWorld{registrationWorld: registrationWorld{pool: w.db, org: w.acme}, rows: w.rows}.serve(w.t, store, w.orgs)
	require.Eventually(w.t, func() bool {
		var state string
		require.NoError(w.t, w.db.QueryRow(context.Background(), `SELECT state FROM org_exports WHERE id = $1`, id).Scan(&state))
		return state == string(orgexport.Ready)
	}, 30*time.Second, 20*time.Millisecond)
	return orgexport.NewService(w.rows, store, nil, exportRoom, exportPace)
}

// downloads has ada download the file id.
func (w companyInbox) downloads(from orgexport.Service, id string) {
	w.t.Helper()
	pieces, err := from.Download(context.Background(), w.acme, grn.New(grn.RootOwner, user.ServiceType, "ada"), id, alive)
	require.NoError(w.t, err)
	for _, err := range pieces {
		require.NoError(w.t, err)
	}
}

// company is what each row of who's Inbox at path says was done, and
// how many rows it counts as not read.
func (w companyInbox) company(who, path string) (done []string, unread int) {
	w.t.Helper()
	body, rows := w.inbox(who, path)
	done = []string{}
	for _, r := range rows {
		if what, ok := r["of"].(map[string]any)["company"].(string); ok {
			done = append(done, what)
		}
	}
	return done, int(body["unread"].(float64))
}

func TestTaskInboxCompany_WhoRunsTheOrganizationReadsWhatWasDoneWithItsData(t *testing.T) {
	w := newCompanyInbox(t)
	id, link := w.asks()
	from := w.readies(id)
	w.downloads(from, id)

	for _, who := range []string{"ada", "bob"} {
		body, rows := w.inbox(who, myInbox)
		require.Len(t, rows, 2, who)
		for i, what := range []string{"export_downloaded", "export_asked"} {
			row := maps.Clone(rows[i])
			assert.NotEmpty(t, row["at"])
			delete(row, "at")
			assert.NotEmpty(t, row["id"])
			delete(row, "id")
			assert.Equal(t, map[string]any{
				"org": "acme", "orgName": "acme", "kind": "company", "link": link, "title": "acme", "preview": "read",
				"of":   map[string]any{"type": "company", "id": id, "company": what},
				"from": map[string]any{"id": w.user("ada"), "name": "ada", "bot": false, "standing": "in_org"},
				"turn": "none", "reply": "none", "read": false, "done": false, "deleted": false, "edited": false,
			}, row, who)
		}
		assert.EqualValues(t, 2, body["unread"], who)
		assert.EqualValues(t, 0, body["yours"], who)
		done, unread := w.company(who, myInbox+"?link="+url.QueryEscape(link))
		assert.Equal(t, []string{"export_downloaded", "export_asked"}, done, who)
		assert.Equal(t, 2, unread, who)
	}
	for _, who := range []string{"carl", "eve"} {
		for _, path := range []string{myInbox, myInbox + "?link=" + url.QueryEscape(link)} {
			done, unread := w.company(who, path)
			assert.Empty(t, done, who)
			assert.Zero(t, unread, who)
		}
	}
}

func TestTaskInboxCompany_AFailureIsGaramsAndToldToWhoAsked(t *testing.T) {
	w := newCompanyInbox(t)
	w.asks()
	w.run(`UPDATE org_exports SET asked_at = clock_timestamp() - interval '2 hours'`)
	require.NoError(t, w.rows.Lapse(context.Background(), orgexport.Keep, time.Hour))

	_, rows := w.inbox("ada", myInbox)
	require.Len(t, rows, 2)
	assert.Equal(t, "export_failed", rows[0]["of"].(map[string]any)["company"])
	assert.NotContains(t, rows[0], "from")
	done, _ := w.company("bob", myInbox)
	assert.Equal(t, []string{"export_asked"}, done)

	w.role("ada", org.RoleMember)
	done, unread := w.company("ada", myInbox)
	assert.Empty(t, done, "who asked and runs it no more")
	assert.Zero(t, unread)
}

func TestTaskInboxCompany_WhoRunsItNoMoreIsShownAndCountedNone(t *testing.T) {
	membership := `WHERE org_grn = 'grn:root/iam/org/acme' AND user_grn = 'grn:root/iam/user/bob'`
	for name, ends := range map[string]string{
		"made a member": `UPDATE org_members SET role = 'member' ` + membership,
		"suspended":     `UPDATE org_members SET suspended_at = now() ` + membership,
		"left":          `DELETE FROM org_members ` + membership,
	} {
		t.Run(name, func(t *testing.T) {
			w := newCompanyInbox(t)
			_, link := w.asks()
			_, held := w.inbox("bob", myInbox)
			require.Len(t, held, 1)
			w.run(ends)

			for _, path := range []string{myInbox, myInbox + "?link=" + url.QueryEscape(link), myInbox + "?done=true"} {
				done, unread := w.company("bob", path)
				assert.Empty(t, done)
				assert.Zero(t, unread)
			}
			status, body := w.markRows("bob", myInbox, map[string]any{"read": true}, held...)
			require.Equal(t, http.StatusNoContent, status, body)
			assert.Equal(t, 0, countRows(t, w.db, `SELECT count(*) FROM inbox_rows WHERE read_at IS NOT NULL`), "one not shown is not marked")
		})
	}
}

func TestTaskInboxCompany_ARowIsMarkedAsAnyOther(t *testing.T) {
	w := newCompanyInbox(t)
	w.asks()
	_, rows := w.inbox("bob", myInbox)
	require.Len(t, rows, 1)
	mark := func(marks map[string]any) {
		t.Helper()
		status, body := w.markRows("bob", myInbox, marks, rows...)
		require.Equal(t, http.StatusNoContent, status, body)
	}
	listed := func(query string) []string {
		t.Helper()
		done, _ := w.company("bob", myInbox+query)
		return done
	}

	mark(map[string]any{"later": timeIn(48)})
	_, unread := w.company("bob", myInbox)
	assert.Zero(t, unread, "put off")
	mark(map[string]any{"later": ""})
	_, unread = w.company("bob", myInbox)
	assert.Equal(t, 1, unread)
	mark(map[string]any{"read": true})
	_, unread = w.company("bob", myInbox)
	assert.Zero(t, unread)
	assert.Empty(t, listed("?unread=true"))
	assert.Equal(t, []string{"export_asked"}, listed(""))
	mark(map[string]any{"done": true})
	assert.Empty(t, listed(""))
	assert.Equal(t, []string{"export_asked"}, listed("?done=true"))
	_, unread = w.company("ada", myInbox)
	assert.Equal(t, 1, unread, "another's row stays as it was")
}

// Rows of tasks, of events and of a company's data that came at one
// instant and at others are each listed once, however a page is cut.
func TestTaskInboxCompany_PagesHoldEveryLinkOnceAmongTasksAndEvents(t *testing.T) {
	w := newCompanyInbox(t)
	var want []string
	for i := range 3 {
		id, link := w.asks()
		require.NoError(t, w.rows.Cancel(context.Background(), w.acme, id))
		want = append(want, link, "grn:acme/iam/task/"+w.task("ada", "Count", "bob")["id"].(string))
		page := "grn:acme/iam/document/" + uuid.NewString()
		w.run(`INSERT INTO inbox_rows (owner_grn, org_grn, kind, link, of_type, service, event, event_kind, locator)
			VALUES ($1, $2, 'event', $3, 'event', 'cowork', $4, 'shared', '')`, w.user("bob"), w.acme.String(), page, i+1)
		want = append(want, page)
	}
	slices.Sort(want)
	for name, times := range map[string]string{
		"one instant":   `UPDATE inbox_rows SET at = '2026-12-30T00:00:00Z'`,
		"three a group": `UPDATE inbox_rows SET at = '2026-12-30T00:00:00Z'::timestamptz + make_interval(secs => seq % 3)`,
		"in turn":       `UPDATE inbox_rows SET at = '2026-12-30T00:00:00Z'::timestamptz + make_interval(secs => seq)`,
	} {
		w.run(times)
		for _, size := range []string{"1", "2", "4", "20"} {
			var seen []string
			next := ""
			for range len(want) + 1 {
				body, rows := w.inbox("bob", myInbox+"?pageSize="+size+"&pageToken="+url.QueryEscape(next))
				for _, r := range rows {
					seen = append(seen, r["link"].(string))
				}
				var more bool
				if next, more = body["nextPageToken"].(string); !more {
					break
				}
			}
			slices.Sort(seen)
			assert.Equal(t, want, seen, "%s, %s a page", name, size)
		}
	}
}
