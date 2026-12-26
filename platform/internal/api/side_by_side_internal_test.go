package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/presence"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// meeting holds each read that arrives until as many as it waits for
// are in flight, so reads made one after another never pass it.
type meeting struct {
	mu   sync.Mutex
	left int
	all  chan struct{}
}

func meetingOf(n int) *meeting { return &meeting{left: n, all: make(chan struct{})} }

func (m *meeting) arrive() error {
	m.mu.Lock()
	if m.left--; m.left == 0 {
		close(m.all)
	}
	m.mu.Unlock()
	select {
	case <-m.all:
		return nil
	case <-time.After(2 * time.Second):
		return errors.New("the reads were made one after another")
	}
}

// meetingDecisions allows every question, holding those of the actions
// that meet.
type meetingDecisions struct {
	policydecision.Service
	meets   *meeting
	actions map[string]bool
}

func (d meetingDecisions) Evaluate(_ context.Context, q policydecision.Question) (policydecision.Decision, error) {
	if d.actions[q.Action] {
		if err := d.meets.arrive(); err != nil {
			return policydecision.Decision{}, err
		}
	}
	return policydecision.Decision{Allowed: true}, nil
}

func (d meetingDecisions) Evaluations(_ context.Context, qs []policydecision.Question) ([]policydecision.Decision, error) {
	if len(qs) > 0 && d.actions[qs[0].Action] {
		if err := d.meets.arrive(); err != nil {
			return nil, err
		}
	}
	out := make([]policydecision.Decision, len(qs))
	for i := range out {
		out[i].Allowed = true
	}
	return out, nil
}

type meetingPages struct {
	document.NodeStore
	meets *meeting
}

func (s meetingPages) Named(_ context.Context, q document.TaskQuery) ([]document.NamedTask, error) {
	if q.Done {
		return nil, s.meets.arrive()
	}
	return []document.NamedTask{{Org: q.Org, Page: "page"}}, nil
}

func (s meetingPages) Tasks(context.Context, grn.GRN, string, []string) ([]document.TaskPage, error) {
	return nil, s.meets.arrive()
}

func (s meetingPages) ReadErrandQuestions(context.Context, grn.GRN, []document.TaskPage) error {
	return nil
}

func (s meetingPages) Names(context.Context, []string) (map[string]string, error) {
	return nil, s.meets.arrive()
}

func (s meetingPages) PageTitles(context.Context, grn.GRN, []string) (map[string]string, error) {
	return nil, nil
}

type oneOrg struct{ org.Store }

func (oneOrg) GetOrg(context.Context, grn.GRN) (*org.Organization, error) {
	return &org.Organization{Name: "Acme", Errands: true}, nil
}

var (
	meetingOrg    = grn.New("acme", "org", "acme")
	meetingPerson = &user.User{GRN: grn.New("acme", "user", "reader")}
)

// Internal: that two reads are in flight at once shows nowhere on the
// surface but in how long it takes.
func TestOpenAfter_ReadsTheOpenTasksWhileItCountsTheDone(t *testing.T) {
	meets := meetingOf(2)
	s := &Server{cowork: meetingPages{meets: meets}, decisions: meetingDecisions{}}
	r := httptest.NewRequest(http.MethodGet, "/", nil)

	_, _, err := s.openAfter(r, taskReader{who: meetingPerson, org: meetingOrg}, placeCursor(document.TaskPlace{}), 1)

	require.NoError(t, err)
}

func TestTasksToAPI_AsksWhatRestsOnThePagesAloneAtOnce(t *testing.T) {
	meets := meetingOf(4)
	s := &Server{
		cowork: meetingPages{meets: meets},
		orgs:   oneOrg{},
		decisions: meetingDecisions{meets: meets, actions: map[string]bool{
			org.ActionDocumentWrite: true, org.ActionPresenceRead: true, org.ActionDocumentRead: true,
		}},
	}
	page := document.TaskPage{
		Org:  meetingOrg,
		Node: document.Node{ID: uuid.NewString()},
		Errand: &document.Errand{
			Owner: meetingPerson.GRN.String(), State: cowork.ErrandWaiting,
			Question: &document.ErrandQuestion{Kind: document.ErrandAsksRead, Pages: []document.ErrandPage{{Page: uuid.NewString()}}},
		},
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)

	out, err := s.tasksToAPI(r, meetingPerson, []document.TaskPage{page})

	require.NoError(t, err)
	assert.Len(t, out, 1)
}

func TestPresenceSight_AsksWhoMayBeToldOfAtOnce(t *testing.T) {
	s := &Server{decisions: meetingDecisions{meets: meetingOf(2), actions: map[string]bool{
		org.ActionOrgMemberList: true, org.ActionBotRead: true,
	}}}
	v := s.sightOf(&caller{org: meetingOrg, user: meetingPerson})
	r := httptest.NewRequest(http.MethodGet, "/", nil)

	out, err := v.view(r, []presence.Entry{
		{Who: meetingPerson.GRN.String(), Status: presence.Online},
		{Who: grn.New("acme", "bot", "helper").String(), Status: presence.Online},
	}, false)

	require.NoError(t, err)
	assert.Len(t, out, 2)
}

// Internal: no read of the surface can be made to panic from outside.
func TestSideBySide_AReadThatPanicsFailsItsRequestAlone(t *testing.T) {
	h := RecoverPanics(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, sideBySide(r,
			func(*http.Request) error { panic("a defect") },
			func(*http.Request) error { return nil },
		))
	}))
	w := httptest.NewRecorder()

	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))

	assert.Equal(t, http.StatusInternalServerError, w.Code)
}
