package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/authn"
	authnpg "github.com/garamsh/garam-server/platform/internal/authn/postgres"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam-server/platform/internal/user"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/skilltext"
)

const (
	publicName    = "Refunds xq-name"
	publicSummary = "How money is asked back xq-summary."
	publicBody    = "Ask before money is paid back xq-body.\n\n## Steps\n\n1. Ask.\n2. Pay.\n"
)

// publicList is a coworkHTTP whose list of public skills holds refunds,
// read at a clock the test moves.
type publicList struct {
	*coworkHTTP
	catalog *skill.Catalog
	items   []skill.PublicSkill
	at      time.Time
}

func publicEntry(id, body string) skill.PublicSkill {
	return skill.PublicSkill{
		ID: id, Version: 1,
		Name:    skill.Words{Ko: "환불 " + id, En: publicName},
		Summary: skill.Words{Ko: "환불을 묻습니다.", En: publicSummary},
		Body:    body, SHA256: skilltext.Sum(body),
		Source: skill.PublicSource{
			Author: "Author", Repository: "https://example.test/skills", Path: "skills/" + id,
			Commit: strings.Repeat("a", 40),
		},
		License: skill.License{SPDX: "MIT", Text: "Permission is granted.\n"},
	}
}

// publicSkills is a list of public skills that holds items.
func publicSkills(t *testing.T, items ...skill.PublicSkill) *skill.Catalog {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"format": 1, "items": items})
	}))
	t.Cleanup(server.Close)
	catalog := skill.NewCatalog(server.URL, time.Now)
	require.NoError(t, catalog.Read(context.Background()))
	return catalog
}

func newPublicList(t *testing.T) *publicList {
	t.Helper()
	h := &publicList{coworkHTTP: newCoworkHTTP(t), at: time.Now()}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"format": 1, "items": h.items})
	}))
	t.Cleanup(server.Close)
	h.catalog = skill.NewCatalog(server.URL, func() time.Time { return h.at })
	h.api.WithPublicSkills(h.catalog)
	h.list(publicEntry("refunds", publicBody))
	return h
}

// list is the list as it is read from now on.
func (h *publicList) list(items ...skill.PublicSkill) {
	h.t.Helper()
	h.items = items
	require.NoError(h.t, h.catalog.Read(context.Background()))
}

// signIn makes a person of name, a member of acme as role where one is
// given.
func (h *publicList) signIn(name string, role org.Role) {
	h.t.Helper()
	ctx := context.Background()
	p := connect(h.t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil)
	who := grn.New(grn.RootOwner, user.ServiceType, name)
	require.NoError(h.t, userpg.New(p).Create(ctx, user.New(who, name)))
	if role != "" {
		require.NoError(h.t, h.orgs.AddMember(ctx, org.NewMembership(h.acme, who, role)))
	}
	token, err := authn.NewToken()
	require.NoError(h.t, err)
	require.NoError(h.t, authnpg.NewSessionStore(p).Create(ctx, token, authn.NewSession(who, time.Hour)))
	h.tokens[name] = token
}

// asked is what adds the listed entry id.
func (h *publicList) asked(id string) map[string]any {
	for _, p := range h.items {
		if p.ID == id {
			return map[string]any{"skill": id, "version": p.Version, "sha256": p.SHA256, "language": "en", "target": skillsAll}
		}
	}
	return map[string]any{"skill": id, "version": 1, "sha256": skilltext.Sum(""), "language": "en", "target": skillsAll}
}

func (h *publicList) add(who string, body map[string]any) (int, map[string]any) {
	h.t.Helper()
	status, _, out := h.do(who, http.MethodPost, "/v1/orgs/acme/skills/public", body)
	return status, out
}

// added adds the listed entry id as ada and answers the skill's ID.
func (h *publicList) added(id string) string {
	h.t.Helper()
	status, out := h.add("ada", h.asked(id))
	require.Equal(h.t, http.StatusCreated, status, out)
	return out["id"].(string)
}

func (h *publicList) current(who, id, query string) (int, map[string]any) {
	h.t.Helper()
	status, _, out := h.do(who, http.MethodGet, "/v1/orgs/acme/skills/"+id+"/current"+query, nil)
	return status, out
}

func TestPublicSkills_AnySignedInPersonReadsTheList(t *testing.T) {
	h := newPublicList(t)
	h.signIn("gil", "")

	status, _, out := h.do("gil", http.MethodGet, "/v1/public-skills", nil)

	require.Equal(t, http.StatusOK, status, out)
	require.Len(t, out["items"], 1)
	item := out["items"].([]any)[0].(map[string]any)
	assert.Equal(t, "refunds", item["id"])
	assert.Equal(t, publicBody, item["body"])
}

func TestPublicSkills_AddingAsksWhatMakingAndApplyingAsk(t *testing.T) {
	h := newPublicList(t)
	h.signIn("admin", org.RoleAdmin)
	h.signIn("mem", org.RoleMember)
	h.signIn("gil", "")

	for _, who := range []string{"mem", "gil", "eve"} {
		status, out := h.add(who, h.asked("refunds"))
		assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, status, "%s: %v", who, out)
	}
	assert.Equal(t, [2]int{}, h.rows())
	// Each action alone taken away refuses the owner.
	ada := grn.New(grn.RootOwner, user.ServiceType, "ada")
	for _, action := range []string{org.ActionDocumentWrite, org.ActionBotConfigure, org.ActionDocumentRead} {
		h.decisions.forbid(ada, action)
		status, out := h.add("ada", h.asked("refunds"))
		assert.Equal(t, http.StatusForbidden, status, "%s: %v", action, out)
		clear(h.decisions.forbidden)
	}
	assert.Equal(t, [2]int{}, h.rows())

	status, out := h.add("admin", h.asked("refunds"))
	assert.Equal(t, http.StatusCreated, status, out)
}

func TestPublicSkills_WhatIsAppliedIsTheListsText(t *testing.T) {
	h := newPublicList(t)

	status, out := h.add("ada", h.asked("refunds"))

	require.Equal(t, http.StatusCreated, status, out)
	assert.Equal(t, true, out["on"])
	assert.Equal(t, publicName, out["name"])
	id := out["id"].(string)
	source := map[string]any{
		"skill": "refunds", "version": float64(1), "sha256": skilltext.Sum(publicBody),
		"author": "Author", "repository": "https://example.test/skills", "commit": strings.Repeat("a", 40),
		"license": "MIT", "licenseText": "Permission is granted.\n",
	}
	status, _, version := h.do("ada", http.MethodGet, "/v1/orgs/acme/skills/"+id+"/versions/1", nil)
	require.Equal(t, http.StatusOK, status, version)
	assert.Equal(t, publicBody, version["body"])
	assert.Equal(t, publicSummary, version["summary"])
	assert.Equal(t, source, version["source"])

	// The page holds the same text: nothing reads as changed.
	_, one := h.got("ada", id)
	assert.NotEqual(t, true, one["changed"], one)

	listed, _ := h.listed("ada")
	without := listed[id]["source"].(map[string]any)
	assert.Equal(t, "refunds", without["skill"])
	assert.NotContains(t, without, "licenseText")

	p := connect(t, os.Getenv("GARAM_TEST_DATABASE_URL"), nil)
	for _, words := range []string{"xq-name", "xq-summary", "xq-body"} {
		assert.Empty(t, found(t, p, words), words)
	}
}

func TestPublicSkills_TheKoreanNameIsTaken(t *testing.T) {
	h := newPublicList(t)
	body := h.asked("refunds")
	body["language"] = "ko"

	status, out := h.add("ada", body)

	require.Equal(t, http.StatusCreated, status, out)
	assert.Equal(t, "환불 refunds", out["name"])
}

func TestPublicSkills_WhatTheCallerWasNotShownIsNotAdded(t *testing.T) {
	h := newPublicList(t)
	refused := func(change func(map[string]any), status int, reason string) {
		t.Helper()
		body := h.asked("refunds")
		change(body)
		got, out := h.add("ada", body)
		assert.Equal(t, status, got, out)
		if reason != "" {
			assert.Equal(t, reason, out["reason"], out)
		}
	}

	refused(func(b map[string]any) { b["version"] = 2 }, http.StatusConflict, "skill.changed")
	refused(func(b map[string]any) { b["sha256"] = skilltext.Sum("other") }, http.StatusConflict, "skill.changed")
	refused(func(b map[string]any) { b["skill"] = "exchanges" }, http.StatusNotFound, "")
	refused(func(b map[string]any) { b["language"] = "fr" }, http.StatusBadRequest, "")
	refused(func(b map[string]any) { delete(b, "target") }, http.StatusBadRequest, "")
	h.at = h.at.Add(25 * time.Hour)
	refused(func(map[string]any) {}, http.StatusServiceUnavailable, "")

	assert.Equal(t, [2]int{}, h.rows())
}

func TestPublicSkills_OneIsAddedOnce(t *testing.T) {
	ctx := context.Background()
	h := newPublicList(t)
	// The organization's first write makes its own pages, which orders
	// those at once: made here, so that the additions are not ordered by
	// it.
	h.skill("Own")
	add := func() error {
		_, err := h.store.AddPublicSkill(ctx, h.acme, skill.Addition{
			By: adaGRN, Name: "Refunds", Summary: "s", Body: publicBody,
			Source: skill.Source{Skill: "refunds", Version: 1, SHA256: skilltext.Sum(publicBody)},
			Target: skill.TargetChange{All: true},
		})
		return err
	}

	errs := atOnce(add, add, add, add)

	assert.Equal(t, 1, succeeded(errs))
	for _, err := range errs {
		if err != nil {
			assert.ErrorIs(t, err, skill.ErrExists)
		}
	}
	listed, _ := h.listed("ada")
	assert.Len(t, listed, 2, "a refused addition leaves no page")
	status, out := h.add("ada", h.asked("refunds"))
	assert.Equal(t, http.StatusConflict, status, out)
	assert.Equal(t, "skill.exists", out["reason"])
}

func TestPublicSkills_NoneIsAddedPastFifty(t *testing.T) {
	h := newPublicList(t)
	h.on(skill.MaxOn, 0)

	status, out := h.add("ada", h.asked("refunds"))

	assert.Equal(t, http.StatusConflict, status, out)
	assert.Equal(t, "skill.too_many", out["reason"])
	listed, _ := h.listed("ada")
	assert.Len(t, listed, skill.MaxOn, "no page is left of it")
}

func TestPublicSkills_AnEntryTakenOffTheListStaysWhereItWasAdded(t *testing.T) {
	h := newPublicList(t)
	id := h.added("refunds")
	h.list()

	status, out := h.add("ada", h.asked("refunds"))
	assert.Equal(t, http.StatusNotFound, status, out)

	status, out = h.current("ada", id, "")
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, publicBody, out["body"])
}

func TestPublicSkills_AVersionFromTheEditedPageKeepsItsSource(t *testing.T) {
	h := newPublicList(t)
	id := h.added("refunds")
	at := h.write(id, "Ask twice.\n")

	status, out := h.apply("ada", id, at, 1, nil)

	require.Equal(t, http.StatusCreated, status, out)
	status, _, version := h.do("ada", http.MethodGet, "/v1/orgs/acme/skills/"+id+"/versions/2", nil)
	require.Equal(t, http.StatusOK, status, version)
	assert.Equal(t, "Ask twice.\n", version["body"])
	source := version["source"].(map[string]any)
	assert.Equal(t, "refunds", source["skill"])
	assert.Equal(t, skilltext.Sum(publicBody), source["sha256"])

	// A skill a person wrote has none.
	written, page := h.written("Own", "Do it.\n")
	status, out = h.apply("ada", written, page, 0, skillsAll)
	require.Equal(t, http.StatusCreated, status, out)
	assert.NotContains(t, out, "source")
}

func TestCurrentSkill_AMemberWhoReadsThePageReadsIt(t *testing.T) {
	h := newPublicList(t)
	h.signIn("mem", org.RoleMember)
	h.signIn("gil", "")
	id := h.added("refunds")

	status, out := h.current("mem", id, "")
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, map[string]any{
		"version": float64(1), "latest": float64(1), "name": publicName, "summary": publicSummary, "body": publicBody,
	}, out)
	for _, who := range []string{"gil", "eve"} {
		status, out = h.current(who, id, "")
		assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, status, "%s: %v", who, out)
		assert.NotContains(t, out, "body", who)
	}
	h.unreadable("mem", id)
	status, out = h.current("mem", id, "")
	assert.Equal(t, http.StatusNotFound, status, out)
}

func TestCurrentSkill_AnswersTheAcceptedVersionAndNonePastTheOneInUse(t *testing.T) {
	h := newPublicList(t)
	id := h.added("refunds")
	status, out := h.apply("ada", id, h.write(id, "Ask twice.\n"), 1, nil)
	require.Equal(t, http.StatusCreated, status, out)

	status, out = h.current("ada", id, "?accepted=1")
	require.Equal(t, http.StatusOK, status, out)
	assert.Equal(t, publicBody, out["body"])
	assert.Equal(t, float64(2), out["latest"])
	for _, query := range []string{"?accepted=3", "?accepted=9"} {
		status, out = h.current("ada", id, query)
		assert.Equal(t, http.StatusNotFound, status, "%s: %v", query, out)
	}
	status, out = h.current("ada", id, "?accepted=0")
	assert.Equal(t, http.StatusBadRequest, status, out)

	// Version 1 taken up again: whoever accepted 2 is given nothing.
	status, out = h.change("ada", id, map[string]any{"seen": 2, "version": 1})
	require.Equal(t, http.StatusOK, status, out)
	status, out = h.current("ada", id, "?accepted=2")
	assert.Equal(t, http.StatusNotFound, status, out)

	status, out = h.change("ada", id, map[string]any{"on": false})
	require.Equal(t, http.StatusOK, status, out)
	status, out = h.current("ada", id, "")
	assert.Equal(t, http.StatusNotFound, status, out)

	unapplied := h.skill("Draft")
	status, out = h.current("ada", unapplied, "")
	assert.Equal(t, http.StatusNotFound, status, out)
}

// publicSourceMigration is the columns of a version's source.
const publicSourceMigration = 235

// Going down drops where a version came from and keeps the version.
func TestMigrationPublicSkillSource_GoesDownAndUp(t *testing.T) {
	ctx := context.Background()
	databaseURL := isolatedSchema(t, pool(t), "migrate_public_skill_source")
	m, err := migrate.New("file://"+migrationsDir(t), databaseURL)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })
	// Added by this release's schema, then gone back to the one that
	// made the columns.
	require.NoError(t, m.Up())
	p := connect(t, databaseURL, nil)
	acme := orgRootGRN("acme")
	execSQL(t, p, `INSERT INTO orgs (grn, name, created_at, updated_at) VALUES ($1, 'acme', now(), now())`, acme.String())
	store := documentpg.New(p, yjsEngine(t), spaceKeys(t))
	_, err = store.AddPublicSkill(ctx, acme, skill.Addition{
		By: "ada", Name: "Refunds", Summary: "s", Body: publicBody,
		Source: skill.Source{Skill: "refunds", Version: 1, SHA256: skilltext.Sum(publicBody)},
		Target: skill.TargetChange{All: true},
	})
	require.NoError(t, err)

	require.NoError(t, m.Migrate(publicSourceMigration))
	require.NoError(t, m.Steps(-1), "down")
	assert.Equal(t, 1, countRows(t, p, `SELECT count(*) FROM org_skill_versions`))

	require.NoError(t, m.Steps(1), "and up again")
	assert.Zero(t, countRows(t, p, `SELECT count(*) FROM org_skill_versions WHERE source_skill IS NOT NULL`))
}
