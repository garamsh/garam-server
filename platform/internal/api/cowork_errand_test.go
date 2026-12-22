package api_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

func (s *botCowork) AssignErrand(_ context.Context, of grn.GRN, owner, page string, d document.ErrandDraft) error {
	s.errands[page] = &document.Errand{
		ID: d.ID, Org: of, Page: page, Owner: owner, Bot: d.Bot, BotName: "Scout", State: cowork.ErrandWaiting, Since: s.at,
	}
	return nil
}

func (s *botCowork) ReleaseErrand(_ context.Context, _ grn.GRN, _, page string) error {
	delete(s.errands, page)
	return nil
}

func (s *botCowork) Errand(_ context.Context, owner, id string) (document.Errand, error) {
	for _, e := range s.errands {
		if e.ID == id && e.Owner == owner {
			return *e, nil
		}
	}
	return document.Errand{}, document.ErrUnknownErrand
}

func (s *botCowork) RestartErrand(_ context.Context, _ string, e document.Errand, run int) error {
	if held := s.errands[e.Page]; held.State == cowork.ErrandStopped && held.Runs == run {
		held.State = cowork.ErrandWaiting
	}
	return nil
}

// TestCoworkErrand_IsAskedOfThePersonAndSaysAStatusOnlyToWhoSeesOne
// holds ADR-0395 decisions 9 and 11 at the routes.
func TestCoworkErrand_IsAskedOfThePersonAndSaysAStatusOnlyToWhoSeesOne(t *testing.T) {
	f, store, _, bot := newBotCoworkFixture(t)
	member, reader := userGRNOf("member-sub"), userGRNOf("reader-sub")
	made := f.task(t, "POST", "/cowork/tasks", `{"title":"Ship","assignee":"`+member.String()+`"}`, f.member, http.StatusCreated)
	path := "/cowork/tasks/" + made.Page + "/errand"
	id := uuid.NewString()
	body := `{"id":"` + id + `","bot":"grn:garam/iam/bot/scout","over":"` + made.Last.Id + `"}`

	f.allowed[permission{member, org.ActionDocumentErrand}] = false
	refused(t, f.do(t, "PUT", f.path(path), body, f.member), http.StatusForbidden, "cowork.errand_forbidden")
	refused(t, f.bearerDo(t, "PUT", f.path(path), body, bot), http.StatusForbidden, "cowork.task_party")
	assert.Empty(t, store.errands)

	f.allowed[permission{member, org.ActionDocumentErrand}] = true
	f.allowed[permission{member, org.ActionDocumentWrite}] = false
	assert.Equal(t, http.StatusForbidden, f.do(t, "PUT", f.path(path), body, f.member).Code, "who may only read the page")
	assert.Empty(t, store.errands)
	f.allowed[permission{member, org.ActionDocumentWrite}] = true
	f.allowed[permission{member, org.ActionPresenceRead}] = false
	given := f.task(t, "PUT", path, body, f.member, http.StatusOK)
	require.NotNil(t, given.Errand)
	assert.Nil(t, given.MayErrand, "nothing offers an errand before a bot can do one")
	assert.Equal(t, apigen.CoworkErrandGiven, given.Errand.State)
	assert.Equal(t, "Scout", given.Errand.Bot.Name)
	assert.True(t, given.Errand.Bot.Bot)
	require.NotNil(t, given.Errand.Since)
	require.NotNil(t, given.Errand.Run)

	f.allowed[permission{reader, org.ActionPresenceRead}] = true
	theirs := f.task(t, "GET", "/cowork/pages/"+made.Page+"/task", "", f.reader, http.StatusOK)
	assert.Equal(t, apigen.CoworkErrandWaiting, theirs.Errand.State)
	assert.Nil(t, theirs.Errand.Since)
	assert.Nil(t, theirs.Errand.Run)

	store.errands[made.Page].State = cowork.ErrandStopped
	restart := func(who *http.Cookie) int {
		return f.do(t, "POST", "/me/errands/"+id+"/restart", `{"run":0}`, who).Code
	}
	assert.Equal(t, http.StatusNotFound, restart(f.reader), "another person's errand is none")
	f.allowed[permission{member, org.ActionDocumentErrand}] = false
	assert.Equal(t, http.StatusForbidden, restart(f.member))
	assert.Equal(t, cowork.ErrandStopped, store.errands[made.Page].State)
	f.allowed[permission{member, org.ActionDocumentErrand}] = true
	f.allowed[permission{member, org.ActionDocumentWrite}] = false
	assert.Equal(t, http.StatusForbidden, restart(f.member), "who may write the page no more")
	assert.Equal(t, cowork.ErrandStopped, store.errands[made.Page].State)
	f.allowed[permission{member, org.ActionDocumentWrite}] = true
	require.Equal(t, http.StatusOK, restart(f.member))
	assert.Equal(t, cowork.ErrandWaiting, store.errands[made.Page].State)

	assert.Equal(t, http.StatusNoContent, f.do(t, "DELETE", f.path(path), "", f.member).Code)
	assert.Empty(t, store.errands)
}

func TestErrand_AWaitEndsByTheClock(t *testing.T) {
	since := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	e := document.Errand{State: cowork.ErrandWaiting, Since: since}
	end := since.Add(document.MaxErrandWait)
	assert.Equal(t, e, e.At(end.Add(-time.Second)))
	assert.Equal(t, document.Errand{State: cowork.ErrandStopped, Since: end}, e.At(end))
	e.State = cowork.ErrandAsking
	assert.Equal(t, e, e.At(end), "a question waits for as long as it takes")
}
