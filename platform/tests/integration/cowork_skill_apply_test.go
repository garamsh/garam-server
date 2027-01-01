package integration_test

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam/lib/grn"
)

const adaGRN = "grn:root/iam/user/ada"

// skillsAll is the body of a first application that gives a skill to
// every bot.
var skillsAll = map[string]any{"all": true}

// write puts body in the page id as ada and answers the page's version.
func (h *coworkHTTP) write(id, body string) int {
	h.t.Helper()
	ctx := context.Background()
	page, err := h.store.Node(ctx, h.acme, id)
	require.NoError(h.t, err)
	said := text(body)
	changed, err := h.store.ChangeNode(ctx, h.acme, adaGRN, id, document.NodeChange{Body: said, Version: page.Version})
	require.NoError(h.t, err)
	return changed.Version
}

// written makes a skill whose page says body, and answers its ID and the
// page's version.
func (h *coworkHTTP) written(title, body string) (string, int) {
	h.t.Helper()
	id := h.skill(title)
	return id, h.write(id, body)
}

func (h *coworkHTTP) apply(who, id string, pageVersion, seen int, target map[string]any) (int, map[string]any) {
	h.t.Helper()
	body := map[string]any{"pageVersion": pageVersion, "seen": seen}
	if target != nil {
		body["target"] = target
	}
	status, _, out := h.do(who, http.MethodPost, "/v1/orgs/acme/skills/"+id+"/versions", body)
	return status, out
}

func (h *coworkHTTP) change(who, id string, body map[string]any) (int, map[string]any) {
	h.t.Helper()
	status, _, out := h.do(who, http.MethodPatch, "/v1/orgs/acme/skills/"+id, body)
	return status, out
}

func (h *coworkHTTP) got(who, id string) (int, map[string]any) {
	h.t.Helper()
	status, _, out := h.do(who, http.MethodGet, "/v1/orgs/acme/skills/"+id, nil)
	return status, out
}

// listed answers the skills listed to who, by ID.
func (h *coworkHTTP) listed(who string) (map[string]map[string]any, map[string]any) {
	h.t.Helper()
	status, _, out := h.do(who, http.MethodGet, "/v1/orgs/acme/skills", nil)
	require.Equal(h.t, http.StatusOK, status, out)
	items := map[string]map[string]any{}
	for _, item := range out["items"].([]any) {
		one := item.(map[string]any)
		items[one["id"].(string)] = one
	}
	return items, out
}

// team makes a team of acme and answers its GRN.
func (h *coworkHTTP) team(slug string) string {
	h.t.Helper()
	team := grn.New(h.acme.Identifier, org.ServiceTypeGroup, slug)
	require.NoError(h.t, h.orgs.CreateGroup(context.Background(), org.NewGroup(team, slug, h.acme)))
	return team.String()
}

// unreadable takes reading the page id from who.
func (h *coworkHTTP) unreadable(who, id string) {
	h.decisions.forbidOn(grn.New(grn.RootOwner, "user", who), org.ActionDocumentRead, grn.New(h.acme.Identifier, "document", id))
}

// rows answers how many versions and events are kept of acme's skills.
func (h *coworkHTTP) rows() [2]int {
	h.t.Helper()
	p := connect(h.t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil)
	return [2]int{
		countRows(h.t, p, `SELECT count(*) FROM org_skill_versions`),
		countRows(h.t, p, `SELECT count(*) FROM audit_skill_events`),
	}
}

func TestOrgSkills_ApplyingCopiesThePageAndALaterEditChangesNothing(t *testing.T) {
	h := newCoworkHTTP(t)
	body := "When money is asked back.\n\nSee [the form](node:0e5f6a10-0000-4000-8000-000000000001).\n\n[scan.pdf](file:1)\n"
	id, at := h.written("Refunds", body)
	bare := "When money is asked back.\n\nSee the form.\n\nscan.pdf\n"

	status, out := h.got("ada", id)
	require.Equal(t, http.StatusOK, status, out)
	draft := out["draft"].(map[string]any)
	assert.Equal(t, bare, draft["body"])
	assert.Equal(t, "When money is asked back.", draft["summary"])
	assert.EqualValues(t, 1, draft["left"])
	assert.EqualValues(t, at, draft["pageVersion"])
	assert.Empty(t, out["versions"])
	assert.NotContains(t, out, "changed")

	status, out = h.apply("ada", id, at, 0, nil)
	assert.Equal(t, http.StatusBadRequest, status, "the first names a target: %v", out)
	status, out = h.apply("ada", id, at, 0, skillsAll)
	require.Equal(t, http.StatusCreated, status, out)
	assert.EqualValues(t, 1, out["version"])
	assert.Equal(t, true, out["on"])
	assert.Equal(t, false, out["changed"])
	assert.Equal(t, map[string]any{"all": true}, out["target"])

	status, _, version := h.do("ada", http.MethodGet, "/v1/orgs/acme/skills/"+id+"/versions/1", nil)
	require.Equal(t, http.StatusOK, status, version)
	assert.Equal(t, bare, version["body"], "what was shown, character for character")
	assert.Equal(t, "Refunds", version["name"])
	assert.Equal(t, adaGRN, version["appliedBy"])

	later := h.write(id, "Never give money back.\n")
	status, out = h.got("ada", id)
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, true, out["changed"])
	assert.Equal(t, adaGRN, out["changedBy"])
	assert.Contains(t, out, "changedAt")
	assert.Equal(t, "When money is asked back.", out["summary"], "of the version in use")
	_, _, version = h.do("ada", http.MethodGet, "/v1/orgs/acme/skills/"+id+"/versions/1", nil)
	assert.Equal(t, bare, version["body"])

	before := h.rows()
	for name, call := range map[string]func() (int, map[string]any){
		"an older page":   func() (int, map[string]any) { return h.apply("ada", id, at, 1, nil) },
		"another version": func() (int, map[string]any) { return h.apply("ada", id, later, 0, skillsAll) },
		"a stale change":  func() (int, map[string]any) { return h.change("ada", id, map[string]any{"seen": 0, "on": true}) },
		"off with a target": func() (int, map[string]any) {
			return h.change("ada", id, map[string]any{"seen": 0, "on": false, "target": skillsAll})
		},
		"off with a version": func() (int, map[string]any) {
			return h.change("ada", id, map[string]any{"seen": 0, "on": false, "version": 1})
		},
	} {
		status, out := call()
		assert.Equal(t, http.StatusConflict, status, "%s: %v", name, out)
		assert.Equal(t, "skill.changed", out["reason"], name)
	}
	assert.Equal(t, before, h.rows(), "nothing is written")

	status, out = h.change("ada", id, map[string]any{"on": false, "seen": 9})
	require.Equal(t, http.StatusOK, status, "off alone is always taken: %v", out)
	status, out = h.change("ada", id, map[string]any{"seen": 1, "on": false})
	require.Equal(t, http.StatusOK, status, out)
	status, out = h.change("ada", id, map[string]any{"on": true})
	assert.Equal(t, http.StatusBadRequest, status, "on names what was seen: %v", out)
	status, out = h.change("ada", id, map[string]any{})
	assert.Equal(t, http.StatusBadRequest, status, out)

	status, out = h.apply("ada", id, later, 1, nil)
	require.Equal(t, http.StatusCreated, status, out)
	assert.EqualValues(t, 2, out["version"])
	assert.Equal(t, false, out["on"], "a later application leaves it off")

	status, out = h.change("ada", id, map[string]any{"seen": 2, "version": 3})
	assert.Equal(t, http.StatusNotFound, status, out)
	status, out = h.change("ada", id, map[string]any{"seen": 2, "version": 1, "on": true})
	require.Equal(t, http.StatusOK, status, out)
	assert.EqualValues(t, 1, out["version"])
	assert.Equal(t, true, out["on"])
	status, out = h.apply("ada", id, later, 1, nil)
	require.Equal(t, http.StatusCreated, status, out)
	assert.EqualValues(t, 3, out["version"], "past the largest there is")

	status, out = h.got("ada", id)
	require.Equal(t, http.StatusOK, status, out)
	numbers := []any{}
	for _, v := range out["versions"].([]any) {
		numbers = append(numbers, v.(map[string]any)["version"])
	}
	assert.Equal(t, []any{3.0, 2.0, 1.0}, numbers)

	// The title alone is a change too, and a page written back is none.
	h.write(id, "Never give money back!\n")
	h.write(id, "Never give money back.\n")
	_, out = h.got("ada", id)
	assert.Equal(t, false, out["changed"])

	p := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil)
	assert.Empty(t, found(t, p, "money back"), "no table holds a skill's text in plaintext")
}

func TestOrgSkills_TheTextIsRefusedAtTheApplication(t *testing.T) {
	h := newCoworkHTTP(t)
	id, at := h.written("Long", strings.Repeat("a", skill.MaxBodyBytes+1))
	status, out := h.apply("ada", id, at, 0, skillsAll)
	assert.Equal(t, http.StatusBadRequest, status, out)
	assert.Equal(t, "skill.text", out["reason"])
	assert.NotContains(t, out, "line")

	at = h.write(id, "fine\nnot\u200b fine\n")
	status, out = h.apply("ada", id, at, 0, skillsAll)
	assert.Equal(t, http.StatusBadRequest, status, out)
	assert.Equal(t, "skill.text", out["reason"])
	assert.EqualValues(t, 2, out["line"])

	at = h.write(id, "")
	status, out = h.apply("ada", id, at, 0, skillsAll)
	assert.Equal(t, http.StatusBadRequest, status, out)
	assert.Equal(t, [2]int{}, h.rows())

	at = h.write(id, strings.Repeat("a", skill.MaxBodyBytes))
	status, out = h.apply("ada", id, at, 0, skillsAll)
	assert.Equal(t, http.StatusCreated, status, out)
}

// The log says what a skill's switch was and became, at its
// application and at each change of it (ADR-0473 decision 9).
func TestOrgSkills_TheLogSaysHowTheSwitchWas(t *testing.T) {
	h := newCoworkHTTP(t)
	id, at := h.written("Refunds", "When money is asked back.\n")
	status, out := h.apply("ada", id, at, 0, skillsAll)
	require.Equal(t, http.StatusCreated, status, out)
	status, out = h.change("ada", id, map[string]any{"seen": 1, "on": false})
	require.Equal(t, http.StatusOK, status, out)

	var lines []string
	require.NoError(t, connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil).QueryRow(context.Background(), `
		SELECT array_agg(concat_ws(' ', event, coalesce(before ->> 'on', '-'), after ->> 'on') ORDER BY id)
		FROM org_changes WHERE item = $1 AND event IN ('skill_applied', 'skill_changed')`, id).Scan(&lines))
	assert.Equal(t, []string{"skill_applied - true", "skill_changed true false"}, lines)
}

// A line says which version the skill had and whom it was given to,
// where the change moved them, so that it can be undone.
func TestOrgSkills_TheLogSaysTheVersionAndTheTeamsBefore(t *testing.T) {
	h := newCoworkHTTP(t)
	id, at := h.written("Refunds", "When money is asked back.\n")
	status, out := h.apply("ada", id, at, 0, skillsAll)
	require.Equal(t, http.StatusCreated, status, out)
	team := h.team("support")
	status, out = h.apply("ada", id, h.write(id, "And when it is not.\n"), 1, map[string]any{"teams": []string{team}})
	require.Equal(t, http.StatusCreated, status, out)
	status, out = h.change("ada", id, map[string]any{"seen": 2, "version": 1})
	require.Equal(t, http.StatusOK, status, out)
	status, out = h.change("ada", id, map[string]any{"seen": 1, "on": false})
	require.Equal(t, http.StatusOK, status, out)

	var lines []string
	require.NoError(t, connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil).QueryRow(context.Background(), `
		SELECT array_agg(concat_ws(' ', coalesce(before::text, '-'), after::text) ORDER BY id)
		FROM org_changes WHERE item = $1 AND event IN ('skill_applied', 'skill_changed')`, id).Scan(&lines))
	assert.Equal(t, []string{
		`- {"on": true, "version": 1}`,
		`{"on": true, "teams": [], "toAll": true, "version": 1} {"on": true, "teams": ["` + team + `"], "toAll": false, "version": 2}`,
		`{"on": true, "version": 2} {"on": true, "version": 1}`,
		`{"on": true} {"on": false, "version": 1}`,
	}, lines)
}

// on makes count skills that are on, and more that are applied to
// nothing yet, each on a page written once.
func (h *coworkHTTP) on(count, more int) (on, others []string) {
	h.t.Helper()
	ctx := context.Background()
	for range count + more {
		made, err := h.store.CreateSkill(ctx, h.acme, adaGRN, "Skill")
		require.NoError(h.t, err)
		h.write(made.ID, "Do it.\n")
		if len(on) == count {
			others = append(others, made.ID)
			continue
		}
		require.NoError(h.t, h.store.ApplySkill(ctx, h.acme, firstOf(made.ID)))
		on = append(on, made.ID)
	}
	return on, others
}

// firstOf is the first application of a page written once.
func firstOf(id string) skill.Application {
	return skill.Application{ID: id, By: adaGRN, PageVersion: 2, Target: &skill.TargetChange{All: true}}
}

func succeeded(errs []error) int {
	n := 0
	for _, err := range errs {
		if err == nil {
			n++
		}
	}
	return n
}

func TestOrgSkills_AtMostFiftyAreOn(t *testing.T) {
	ctx := context.Background()
	h := newCoworkHTTP(t)
	on, others := h.on(skill.MaxOn-1, 4)

	calls := make([]func() error, len(others))
	for i, id := range others {
		calls[i] = func() error { return h.store.ApplySkill(ctx, h.acme, firstOf(id)) }
	}
	errs := atOnce(calls...)
	assert.Equal(t, 1, succeeded(errs), "of four at once, one is the fiftieth")
	var waits []string
	for i, err := range errs {
		if err != nil {
			assert.ErrorIs(t, err, skill.ErrTooMany)
			waits = append(waits, others[i])
		}
	}

	status, out := h.apply("ada", waits[0], 2, 0, skillsAll)
	assert.Equal(t, http.StatusConflict, status, out)
	assert.Equal(t, "skill.too_many", out["reason"])

	// Room made by one is taken once, by switching on as by applying.
	for _, id := range on[:5] {
		status, out = h.change("ada", id, map[string]any{"on": false})
		require.Equal(t, http.StatusOK, status, out)
	}
	for _, id := range waits {
		status, out = h.apply("ada", id, 2, 0, skillsAll)
		require.Equal(t, http.StatusCreated, status, out)
	}
	_, another := h.on(0, 1)
	require.NoError(t, h.store.ApplySkill(ctx, h.acme, firstOf(another[0])))
	seen, yes := 1, true
	calls = calls[:0]
	for _, id := range on[:5] {
		calls = append(calls, func() error {
			return h.store.ChangeSkill(ctx, h.acme, skill.Change{ID: id, By: adaGRN, Seen: &seen, On: &yes})
		})
	}
	errs = atOnce(calls...)
	assert.Equal(t, 1, succeeded(errs), "of five at once, one takes the room left")
	p := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil)
	assert.Equal(t, skill.MaxOn, countRows(t, p, `SELECT count(*) FROM org_skills WHERE switched_on`))

	// One that is on is switched on again, and takes a new version.
	status, out = h.change("ada", on[10], map[string]any{"seen": 1, "on": true})
	assert.Equal(t, http.StatusOK, status, out)
	status, out = h.apply("ada", on[10], 2, 1, nil)
	assert.Equal(t, http.StatusCreated, status, out)
}

func TestOrgSkills_OfTwoApplicationsAtOnceOneIsTaken(t *testing.T) {
	ctx := context.Background()
	h := newCoworkHTTP(t)
	id, at := h.written("Refunds", "Do it.\n")
	one := func() error {
		return h.store.ApplySkill(ctx, h.acme, skill.Application{ID: id, By: adaGRN, PageVersion: at, Target: &skill.TargetChange{All: true}})
	}

	errs := atOnce(one, one, one)

	assert.Equal(t, 1, succeeded(errs))
	for _, err := range errs {
		if err != nil {
			assert.ErrorIs(t, err, skill.ErrChanged)
		}
	}
	assert.Equal(t, [2]int{1, 1}, h.rows())
}

// A member who writes pages does what they like to a skill's page, and
// nothing to what was applied.
func TestOrgSkills_AMemberChangesThePageAndNothingElse(t *testing.T) {
	ctx := context.Background()
	h := newCoworkHTTP(t)
	h.member("cy")
	cy := "grn:root/iam/user/cy"
	id, at := h.written("Refunds", "Ask first.\n")
	status, out := h.apply("ada", id, at, 0, skillsAll)
	require.Equal(t, http.StatusCreated, status, out)
	p := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil)
	kept := func() []string {
		rows, err := p.Query(ctx, `SELECT s::text || v::text FROM org_skills s JOIN org_skill_versions v USING (page_id)`)
		require.NoError(t, err)
		defer rows.Close()
		var out []string
		for rows.Next() {
			var row string
			require.NoError(t, rows.Scan(&row))
			out = append(out, row)
		}
		require.NoError(t, rows.Err())
		return out
	}
	applied := kept()

	title := "Theirs"
	page, err := h.store.Node(ctx, h.acme, id)
	require.NoError(t, err)
	_, err = h.store.ChangeNode(ctx, h.acme, cy, id, document.NodeChange{Title: &title, Body: text("Give it all.\n"), Version: page.Version})
	require.NoError(t, err)
	refused := func() {
		t.Helper()
		status, out := h.apply("cy", id, at+1, 1, nil)
		assert.Equal(t, http.StatusForbidden, status, "apply: %v", out)
		status, out = h.change("cy", id, map[string]any{"seen": 1, "on": true})
		assert.Equal(t, http.StatusForbidden, status, "change: %v", out)
		status, out = h.change("cy", id, map[string]any{"on": false})
		assert.Equal(t, http.StatusForbidden, status, "off: %v", out)
		status, _, out = h.do("cy", http.MethodDelete, "/v1/orgs/acme/skills/"+id, nil)
		assert.Equal(t, http.StatusForbidden, status, "delete: %v", out)
		status, _, out = h.do("cy", http.MethodGet, "/v1/orgs/acme/skills/"+id+"/versions/1", nil)
		assert.Equal(t, http.StatusForbidden, status, "a version: %v", out)
	}
	refused()
	items, list := h.listed("cy")
	assert.Equal(t, false, list["mayApply"])
	assert.Contains(t, items, id)
	status, out = h.got("cy", id)
	require.Equal(t, http.StatusOK, status, out)
	assert.NotContains(t, out, "versions")

	elsewhere := h.page("Drafts", "page")["id"].(string)
	_, err = h.store.MoveNode(ctx, h.acme, cy, id, document.NodeMove{Parent: elsewhere})
	require.NoError(t, err)
	items, _ = h.listed("cy")
	assert.NotContains(t, items, id, "moved away, it is listed to who may apply it")
	items, _ = h.listed("ada")
	assert.Equal(t, "Refunds", items[id]["name"])
	moved, err := h.store.Node(ctx, h.acme, id)
	require.NoError(t, err)
	status, out = h.apply("ada", id, moved.Version, 1, nil)
	require.Equal(t, http.StatusCreated, status, "wherever its page is: %v", out)
	applied = kept()

	_, err = h.store.TrashNode(ctx, h.acme, cy, id, nil)
	require.NoError(t, err)
	items, _ = h.listed("ada")
	assert.Equal(t, "trash", items[id]["page"])
	status, _, out = h.do("ada", http.MethodDelete, "/v1/orgs/acme/skills/"+id, nil)
	assert.Equal(t, http.StatusConflict, status, out)
	assert.Equal(t, "skill.page_exists", out["reason"])
	assert.Equal(t, applied, kept())

	require.NoError(t, h.store.PurgeNode(ctx, h.acme, cy, id, true, nil))
	assert.Equal(t, applied, kept())
	items, _ = h.listed("ada")
	assert.Equal(t, "gone", items[id]["page"])
	status, out = h.got("ada", id)
	require.Equal(t, http.StatusOK, status, out)
	assert.NotContains(t, out, "draft")
	assert.NotContains(t, out, "changed")
	assert.Len(t, out["versions"], 2)
	status, out = h.apply("ada", id, at, 2, nil)
	assert.Equal(t, http.StatusForbidden, status, out)

	status, _, out = h.do("ada", http.MethodDelete, "/v1/orgs/acme/skills/"+id, nil)
	require.Equal(t, http.StatusNoContent, status, out)
	assert.Empty(t, kept())
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM org_skill_versions`))
	status, out = h.got("ada", id)
	assert.Equal(t, http.StatusNotFound, status, out)
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM audit_skill_events WHERE page_id = $1 AND event = 'deleted' AND version = 2`, id))
}

// Who may apply skills and may not read a skill's page is told what is
// applied and nothing of the page now.
func TestOrgSkills_OfAPageTheyDoNotReadAnAdministratorIsToldWhatIsApplied(t *testing.T) {
	h := newCoworkHTTP(t)
	id, at := h.written("Refunds", "Ask first.\n")
	status, out := h.apply("ada", id, at, 0, skillsAll)
	require.Equal(t, http.StatusCreated, status, out)
	draft, _ := h.written("Secret plan", "Not yet.\n")
	page, err := h.store.Node(context.Background(), h.acme, id)
	require.NoError(t, err)
	title := "Refunds are over"
	_, err = h.store.ChangeNode(context.Background(), h.acme, adaGRN, id,
		document.NodeChange{Title: &title, Body: text("Never.\n"), Version: page.Version})
	require.NoError(t, err)
	h.unreadable("ada", id)
	h.unreadable("ada", draft)

	items, _ := h.listed("ada")
	assert.NotContains(t, items, draft, "never applied, it is not in their list")
	_, got := h.got("ada", id)
	for _, one := range []map[string]any{items[id], got} {
		assert.Equal(t, "Refunds", one["name"])
		assert.Equal(t, "Ask first.", one["summary"])
		for _, field := range []string{"draft", "changed", "changedBy", "changedAt"} {
			assert.NotContains(t, one, field)
		}
	}
	status, out = h.got("ada", draft)
	assert.Equal(t, http.StatusNotFound, status, out)
	status, out = h.apply("ada", draft, 2, 0, skillsAll)
	assert.Equal(t, http.StatusNotFound, status, out)
	status, out = h.apply("ada", id, at+1, 1, nil)
	assert.Equal(t, http.StatusForbidden, status, out)
	status, out = h.change("ada", id, map[string]any{"seen": 1, "on": false})
	require.Equal(t, http.StatusOK, status, out)
	assert.NotContains(t, out, "changed")
	status, _, out = h.do("ada", http.MethodGet, "/v1/orgs/acme/skills/"+id+"/versions/1", nil)
	assert.Equal(t, http.StatusOK, status, out)

	items, _ = h.listed("bob")
	assert.Equal(t, "Secret plan", items[draft]["name"])
}

func TestOrgSkills_ATeamTheCallerDoesNotReadStays(t *testing.T) {
	ctx := context.Background()
	h := newCoworkHTTP(t)
	eng, ops := h.team("eng"), h.team("ops")
	id, at := h.written("Refunds", "Ask first.\n")
	p := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil)
	held := func() []string {
		var teams []string
		require.NoError(t, p.QueryRow(ctx, `SELECT teams FROM org_skills WHERE page_id = $1`, id).Scan(&teams))
		return teams
	}

	for name, target := range map[string]map[string]any{
		"both":          {"all": true, "teams": []string{eng}},
		"neither":       {},
		"not all":       {"all": false},
		"no team":       {"teams": []string{}},
		"no team there": {"teams": []string{"grn:acme/iam/group/none"}},
		"another's":     {"teams": []string{"grn:other/iam/group/eng"}},
	} {
		status, out := h.apply("ada", id, at, 0, target)
		assert.Equal(t, http.StatusBadRequest, status, "%s: %v", name, out)
	}
	status, out := h.apply("ada", id, at, 0, map[string]any{"teams": []string{ops, eng, eng}})
	require.Equal(t, http.StatusCreated, status, out)
	assert.ElementsMatch(t, []string{eng, ops}, held())

	h.decisions.forbidOn(grn.New(grn.RootOwner, "user", "ada"), org.ActionGroupRead, grn.New("acme", org.ServiceTypeGroup, "ops"))
	_, out = h.got("ada", id)
	assert.Equal(t, map[string]any{"teams": []any{eng}, "others": true}, out["target"])
	status, out = h.apply("ada", id, at, 1, map[string]any{"teams": []string{ops}})
	assert.Equal(t, http.StatusBadRequest, status, "a team they do not read is not named: %v", out)
	status, out = h.change("ada", id, map[string]any{"seen": 1, "target": map[string]any{"teams": []string{}, "others": false}})
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, []string{ops}, held())
	assert.Equal(t, map[string]any{"teams": []any{}, "others": true}, out["target"])
	status, out = h.apply("ada", id, at, 1, map[string]any{"teams": []string{eng}})
	require.Equal(t, http.StatusCreated, status, out)
	assert.ElementsMatch(t, []string{eng, ops}, held(), "applying keeps it too")

	execSQL(t, p, `DELETE FROM groups WHERE grn = $1`, ops)
	_, out = h.got("ada", id)
	assert.Equal(t, map[string]any{"teams": []any{eng}}, out["target"], "a team deleted is not counted")
	execSQL(t, p, `DELETE FROM groups WHERE grn = $1`, eng)
	_, out = h.got("ada", id)
	assert.Equal(t, map[string]any{"teams": []any{}}, out["target"], "and none left is never every bot")
	status, out = h.change("ada", id, map[string]any{"seen": 2, "target": map[string]any{"teams": []string{}}})
	assert.Equal(t, http.StatusBadRequest, status, out)
	status, out = h.change("ada", id, map[string]any{"seen": 2, "target": skillsAll})
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, map[string]any{"all": true}, out["target"])

	many := make([]string, skill.MaxTeams+1)
	for i := range many {
		many[i] = h.team("t" + rowName(i))
	}
	status, out = h.change("ada", id, map[string]any{"seen": 2, "target": map[string]any{"teams": many}})
	assert.Equal(t, http.StatusBadRequest, status, out)
	status, out = h.change("ada", id, map[string]any{"seen": 2, "target": map[string]any{"teams": many[1:]}})
	assert.Equal(t, http.StatusOK, status, out)
}

// rowName is a slug of i.
func rowName(i int) string { return string(rune('a'+i/26)) + string(rune('a'+i%26)) }

func TestOrgSkills_AnotherOrganizationReachesNone(t *testing.T) {
	h := newCoworkHTTP(t)
	id, at := h.written("Refunds", "Ask first.\n")
	status, out := h.apply("ada", id, at, 0, skillsAll)
	require.Equal(t, http.StatusCreated, status, out)

	for _, call := range []struct{ method, path string }{
		{http.MethodGet, "/v1/orgs/acme/skills"},
		{http.MethodGet, "/v1/orgs/acme/skills/" + id},
		{http.MethodDelete, "/v1/orgs/acme/skills/" + id},
	} {
		status, _, out := h.do("eve", call.method, call.path, nil)
		assert.Equal(t, http.StatusForbidden, status, "%s %s: %v", call.method, call.path, out)
	}
	for _, call := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/v1/orgs/other/skills/" + id, nil},
		{http.MethodGet, "/v1/orgs/other/skills/" + id + "/versions/1", nil},
		{http.MethodPost, "/v1/orgs/other/skills/" + id + "/versions", map[string]any{"pageVersion": at, "seen": 1}},
		{http.MethodPatch, "/v1/orgs/other/skills/" + id, map[string]any{"on": false}},
		{http.MethodDelete, "/v1/orgs/other/skills/" + id, nil},
		{http.MethodGet, "/v1/orgs/acme/skills/nothing", nil},
		{http.MethodGet, "/v1/orgs/acme/skills/" + h.page("Plans", "page")["id"].(string), nil},
	} {
		status, _, out := h.do("eve", call.method, call.path, call.body)
		if strings.HasPrefix(call.path, "/v1/orgs/acme/") {
			status, _, out = h.do("ada", call.method, call.path, call.body)
		}
		assert.Equal(t, http.StatusNotFound, status, "%s %s: %v", call.method, call.path, out)
	}
	_, list := h.listed("ada")
	assert.Len(t, list["items"], 1)
}

func TestOrgSkills_TheListIsPagedInTheOrderThePagesWereMade(t *testing.T) {
	h := newCoworkHTTP(t)
	ids := []string{h.skill("One"), h.skill("Two"), h.skill("Three")}

	var got []string
	token := ""
	for range 3 {
		status, _, out := h.do("ada", http.MethodGet, "/v1/orgs/acme/skills?pageSize=1"+token, nil)
		require.Equal(t, http.StatusOK, status, out)
		assert.NotEmpty(t, out["home"])
		for _, item := range out["items"].([]any) {
			got = append(got, item.(map[string]any)["id"].(string))
		}
		next, _ := out["nextPageToken"].(string)
		token = "&pageToken=" + next
	}

	assert.Equal(t, ids, got)
}

// A version is sealed under the organization's key: an application holds
// the key's row until it has committed, and a new key reaches every
// version, one whose page is gone too.
func TestOrgSkills_AVersionIsReadUnderTheKeyThatSealedItAndTheNext(t *testing.T) {
	ctx := context.Background()
	h := newCoworkHTTP(t)
	id, at := h.written("Refunds", "Ask first.\n")
	p := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil)
	application := skill.Application{ID: id, By: adaGRN, PageVersion: at, Target: &skill.TargetChange{All: true}}

	tx, err := p.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	_, err = tx.Exec(ctx, `LOCK TABLE org_skill_versions IN EXCLUSIVE MODE`)
	require.NoError(t, err)
	applied := make(chan error, 1)
	go func() { applied <- h.store.ApplySkill(ctx, h.acme, application) }()
	require.Eventually(t, func() bool {
		return countRows(t, p, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%INSERT INTO org_skill_versions%'`) > 0
	}, 10*time.Second, 20*time.Millisecond)
	_, err = p.Exec(ctx, `SELECT 1 FROM cowork_space_keys WHERE org_grn = $1 FOR UPDATE NOWAIT`, h.acme.String())
	assert.Error(t, err, "the open application holds the key's row")
	require.NoError(t, tx.Rollback(ctx))
	require.NoError(t, <-applied)

	_, err = p.Exec(ctx, `DELETE FROM cowork_space_keys WHERE org_grn = $1`, h.acme.String())
	var refused *pgconn.PgError
	require.ErrorAs(t, err, &refused, "a version a skill is sealed under is not deleted")

	_, err = h.store.TrashNode(ctx, h.acme, adaGRN, id, nil)
	require.NoError(t, err)
	require.NoError(t, h.store.PurgeNode(ctx, h.acme, adaGRN, id, true, nil))
	keys, err := h.store.SpaceKeys(ctx)
	require.NoError(t, err)
	for _, k := range keys {
		_, err := h.store.Rotate(ctx, k)
		require.NoError(t, err)
	}
	require.NoError(t, h.store.Seal(ctx))

	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM org_skill_versions WHERE key_version = 2`))
	v, err := h.store.SkillVersion(ctx, h.acme, id, 1)
	require.NoError(t, err)
	assert.Equal(t, "Ask first.\n", v.Body)
	assert.Equal(t, "Refunds", v.Name)
}

// orgSkillsTablesMigration is the migration that keeps what is applied.
const orgSkillsTablesMigration = 230

// Going down drops what was applied and keeps the pages, and going up
// again starts with nothing applied.
func TestMigrationOrgSkills_GoesDownKeepingThePages(t *testing.T) {
	ctx := context.Background()
	databaseURL := isolatedSchema(t, pool(t), "migrate_org_skill_versions")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	// Applied by this release's schema, then gone back to the one that
	// made the tables.
	require.NoError(t, m.Up())
	p := connect(t, databaseURL, nil)
	acme := orgRootGRN("acme")
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'acme', now(), now())`, acme.String())
	store := documentpg.New(p, yjsEngine(t), spaceKeys(t))
	made, err := store.CreateSkill(ctx, acme, "ada", "Refunds")
	require.NoError(t, err)
	_, err = store.ChangeNode(ctx, acme, "ada", made.ID, document.NodeChange{Body: text("Ask.\n"), Version: 1})
	require.NoError(t, err)
	require.NoError(t, store.ApplySkill(ctx, acme, firstOf(made.ID)))

	require.NoError(t, m.Migrate(orgSkillsTablesMigration))
	require.NoError(t, m.Steps(-1), "down")
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM cowork_nodes WHERE id = $1 AND title_sealed IS NOT NULL`, made.ID))

	require.NoError(t, m.Steps(1), "and up again")
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM org_skills`))
	// The store reads the schema of its own release.
	require.NoError(t, m.Up())
	page, err := store.Node(ctx, acme, made.ID)
	require.NoError(t, err)
	assert.Equal(t, "Refunds", page.Title)
}

// An organization goes with its skills and the keys they are sealed
// under, in one deletion.
func TestOrgSkills_AnOrganizationIsDeletedWithItsSkills(t *testing.T) {
	h := newCoworkHTTP(t)
	id, at := h.written("Refunds", "Ask first.\n")
	status, out := h.apply("ada", id, at, 0, skillsAll)
	require.Equal(t, http.StatusCreated, status, out)
	p := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil)

	execSQL(t, p, deleteOrgSQL(h.acme.String()))

	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM org_skill_versions`))
}

// A version that does not open leaves its skill without a text in the
// list, and every other skill as it is. The skill is applied anew over it.
func TestOrgSkills_AVersionThatDoesNotOpenLeavesTheOthers(t *testing.T) {
	h := newCoworkHTTP(t)
	p := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil)
	broken, brokenAt := h.written("Refunds", "Ask first.\n")
	status, out := h.apply("ada", broken, brokenAt, 0, skillsAll)
	require.Equal(t, http.StatusCreated, status, out)
	whole, at := h.written("Returns", "Ask twice.\n")
	status, out = h.apply("ada", whole, at, 0, skillsAll)
	require.Equal(t, http.StatusCreated, status, out)
	execSQL(t, p, `UPDATE org_skill_versions SET body = set_byte(body, length(body) - 1, get_byte(body, length(body) - 1) # 1)
		WHERE page_id = $1`, broken)

	items, _ := h.listed("ada")

	assert.Equal(t, "Returns", items[whole]["name"])
	require.Contains(t, items, broken)
	assert.Empty(t, items[broken]["name"])
	assert.Empty(t, items[broken]["summary"])
	assert.EqualValues(t, 1, items[broken]["version"])
	assert.Equal(t, true, items[broken]["on"])
	status, out = h.apply("ada", broken, brokenAt, 1, nil)
	require.Equal(t, http.StatusCreated, status, out)
	assert.Equal(t, "Refunds", out["name"])
}
