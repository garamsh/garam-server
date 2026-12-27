package api_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/grn"
)

// memoryWorks is the works of one person's conversation with one bot.
type memoryWorks struct {
	person, bot string

	mu      sync.Mutex
	works   []chat.ViewedWork
	steps   map[string][]chat.Step
	stamps  map[string]string
	stopped []string
}

func (m *memoryWorks) Works(_ context.Context, _, person grn.GRN, bot string, _ listfilter.Page) ([]chat.ViewedWork, *string, error) {
	if person.String() != m.person || bot != m.bot {
		return nil, nil, chat.ErrNoChat
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.works), nil, nil
}

func (m *memoryWorks) CurrentWorks(_ context.Context, _, person grn.GRN, bots []string) (map[string][]chat.ViewedWork, error) {
	if person.String() != m.person || !slices.Contains(bots, m.bot) {
		return nil, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return map[string][]chat.ViewedWork{m.bot: slices.Clone(m.works)}, nil
}

func (m *memoryWorks) WorkOf(_ context.Context, _, person grn.GRN, message string, only map[string]bool) (chat.ViewedWork, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, v := range m.works {
		if v.Message != message || person.String() != m.person {
			continue
		}
		for _, s := range m.steps[message] {
			if only == nil || only[s.ID] {
				v.Work.Steps = append(v.Work.Steps, s)
			}
		}
		return v, nil
	}
	return chat.ViewedWork{}, chat.ErrNoTurn
}

func (m *memoryWorks) StepStamps(_ context.Context, _, _ grn.GRN, message string) ([]chat.StepStamp, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []chat.StepStamp
	for _, s := range m.steps[message] {
		out = append(out, chat.StepStamp{ID: s.ID, Stamp: m.stamps[s.ID]})
	}
	return out, nil
}

func (m *memoryWorks) Watch(context.Context, grn.GRN, grn.GRN, string) error { return nil }

func (m *memoryWorks) Stop(ctx context.Context, o, person grn.GRN, message string) error {
	if _, err := m.WorkOf(ctx, o, person, message, map[string]bool{}); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopped = append(m.stopped, message)
	return nil
}

func (m *memoryWorks) write(change func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	change()
}

const worked = "7b0c5a8e-0d0a-4f57-9a52-2f9d3c1f1a11"

type worksFixture struct {
	*chatFixture
	works *memoryWorks
	bot   string
	// lost is the action the member no longer holds.
	lost atomic.Value
}

// lose takes action from the member.
func (f *worksFixture) lose(action string) {
	f.lost.Store(action)
}

// newWorksFixture is a member who has a chat with a bot that works on
// one of their messages, read every few milliseconds.
func newWorksFixture(t *testing.T) *worksFixture {
	t.Helper()
	c := newChatFixture(t)
	f := &worksFixture{chatFixture: c, bot: "grn:" + c.slug + "/iam/bot/ops"}
	f.works = &memoryWorks{
		person: userGRNOf("member-sub").String(), bot: f.bot,
		works: []chat.ViewedWork{{
			Message: worked, Bot: f.bot, State: chat.WorkRunning, Stamp: "1",
			Work: chat.Work{Name: "tidy", StartedAt: time.Now(), StepCount: 1},
		}},
		steps:  map[string][]chat.Step{worked: {{ID: "s1", State: chat.StepRunning, StartedAt: time.Now()}}},
		stamps: map[string]string{"s1": "1"},
	}
	// What the member may do is granted here, where a test takes it away
	// while a stream is open.
	member := userGRNOf("member-sub")
	held := map[string]bool{org.ActionChatRead: true, org.ActionChatPost: true, org.ActionBotChat: true}
	for action := range held {
		delete(c.allowed, permission{member, action})
	}
	c.grants = func(q policydecision.Question) bool {
		return q.Subject == member && held[string(q.Action)] && f.lost.Load() != string(q.Action)
	}
	c.server.WithChatWorks(f.works, 5*time.Millisecond, time.Hour, 20*time.Millisecond)
	f.say(t, f.member, f.bot, "tidy up")
	return f
}

func (f *worksFixture) read(t *testing.T, who *http.Cookie, path string) int {
	t.Helper()
	return f.do(t, "GET", f.path(path), "", who).Code
}

// stream opens the conversation's stream as the member, and answers its
// status and a reader of the next event.
func (f *worksFixture) stream(t *testing.T, server *httptest.Server, who *http.Cookie) (*http.Response, *bufio.Scanner) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, "GET",
		server.URL+versioned(f.path("/chat/work-stream?with="+f.bot)), nil)
	require.NoError(t, err)
	req.AddCookie(who)
	res, err := server.Client().Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = res.Body.Close() })
	lines := bufio.NewScanner(res.Body)
	lines.Buffer(nil, 1<<20)
	return res, lines
}

func nextEvent(t *testing.T, lines *bufio.Scanner, event string, into any) {
	t.Helper()
	for lines.Scan() {
		if lines.Text() != "event: "+event {
			continue
		}
		require.True(t, lines.Scan())
		require.NoError(t, json.Unmarshal([]byte(strings.TrimPrefix(lines.Text(), "data: ")), into))
		return
	}
	require.FailNow(t, "the stream ended before "+event, "%v", lines.Err())
}

func TestChatWorks_AnotherMembersIsAnsweredAsNone(t *testing.T) {
	f := newWorksFixture(t)
	work := "/chat/works/" + worked
	none := "/chat/works/00000000-0000-0000-0000-000000000000"

	require.Equal(t, http.StatusOK, f.read(t, f.member, work))
	require.Equal(t, http.StatusOK, f.read(t, f.member, "/chat/works?with="+f.bot))
	for name, who := range map[string]*http.Cookie{"an administrator": f.admin, "a member": f.reader} {
		theirs := f.do(t, "GET", f.path(work), "", who)
		absent := f.do(t, "GET", f.path(none), "", who)
		assert.Equal(t, http.StatusNotFound, theirs.Code, name)
		assert.Equal(t, absent.Body.String(), theirs.Body.String(), name)
		assert.Equal(t, http.StatusNotFound, f.read(t, who, "/chat/works?with="+f.bot), name)
		assert.Equal(t, http.StatusNotFound, f.do(t, "POST", f.path(work+"/stop"), "", who).Code, name)
		server := httptest.NewServer(f.handler)
		res, _ := f.stream(t, server, who)
		assert.Equal(t, http.StatusNotFound, res.StatusCode, name)
		server.Close()
	}
	assert.Empty(t, f.works.stopped)
}

// Who may no longer chat with the bot reads no step, and still sees the
// work and stops it.
func TestChatWorks_WithoutTheRightToChat(t *testing.T) {
	f := newWorksFixture(t)
	work := "/chat/works/" + worked
	detail := decodeBody[apigen.ChatWorkDetail](t, f.do(t, "GET", f.path(work), "", f.member))
	require.Len(t, detail.Steps, 1)
	assert.Equal(t, "tidy", *detail.Work.Name)

	f.lose(org.ActionBotChat)

	require.Equal(t, http.StatusForbidden, f.read(t, f.member, work))
	assert.Equal(t, http.StatusForbidden, f.read(t, f.member, "/chat/work-stream?with="+f.bot))
	assert.Equal(t, http.StatusOK, f.read(t, f.member, "/chat/works?with="+f.bot))
	assert.Equal(t, http.StatusNoContent, f.do(t, "POST", f.path(work+"/stop"), "", f.member).Code)
	assert.Equal(t, []string{worked}, f.works.stopped)

	f.lose(org.ActionChatRead)
	assert.Equal(t, http.StatusForbidden, f.read(t, f.member, "/chat/works?with="+f.bot))
	assert.Equal(t, http.StatusForbidden, f.do(t, "POST", f.path(work+"/stop"), "", f.member).Code)
}

func TestChatWorks_AListOfConversationsSaysWhatEachBotDoes(t *testing.T) {
	f := newWorksFixture(t)

	listed := f.list(t, f.member)

	var told []apigen.ChatWork
	for _, conversation := range listed.Conversations {
		if conversation.Works != nil {
			assert.Equal(t, f.bot, conversation.With)
			told = append(told, *conversation.Works...)
		}
	}
	require.Len(t, told, 1)
	assert.Equal(t, worked, told[0].Message)
	assert.Nil(t, told[0].StepCount, "a list counts no step")
}

func TestChatWorkStream_SendsWhatChanges(t *testing.T) {
	f := newWorksFixture(t)
	server := httptest.NewServer(f.handler)
	t.Cleanup(server.Close)
	res, lines := f.stream(t, server, f.member)
	require.Equal(t, http.StatusOK, res.StatusCode)

	var snapshot apigen.ChatWorkSnapshot
	nextEvent(t, lines, "works", &snapshot)
	require.Len(t, snapshot.Works, 1)
	require.Len(t, snapshot.Works[0].Steps, 1)

	f.works.write(func() {
		f.works.steps[worked] = append(f.works.steps[worked], chat.Step{ID: "s2", State: chat.StepRunning, StartedAt: time.Now()})
		f.works.stamps["s2"] = "1"
		f.works.works[0].Stamp = "2"
	})
	var change apigen.ChatWorkDetail
	nextEvent(t, lines, "change", &change)
	require.Len(t, change.Steps, 1)
	assert.Equal(t, "s2", change.Steps[0].Id)
	assert.Nil(t, change.Removed)

	f.works.write(func() { f.works.steps[worked] = f.works.steps[worked][1:] })
	change = apigen.ChatWorkDetail{}
	nextEvent(t, lines, "change", &change)
	assert.Empty(t, change.Steps)
	require.NotNil(t, change.Removed)
	assert.Equal(t, []string{"s1"}, *change.Removed)

	f.works.write(func() {
		f.works.works[0].State, f.works.works[0].Stamp = chat.WorkDone, "3"
	})
	change = apigen.ChatWorkDetail{}
	nextEvent(t, lines, "change", &change)
	require.Len(t, change.Steps, 1, "an ended work is sent whole")
	assert.Equal(t, apigen.ChatWorkState("done"), change.Work.State)

	f.works.write(func() { f.works.works[0].Work.Name, f.works.works[0].Stamp = "tidied", "4" })
	change = apigen.ChatWorkDetail{}
	nextEvent(t, lines, "change", &change)
	assert.Empty(t, change.Steps, "and whole once")
}

// A conversation that held no work when the stream opened is sent a
// work that ran between two readings with its steps.
func TestChatWorkStream_SendsAWorkThatEndedBetweenReadingsWhole(t *testing.T) {
	f := newWorksFixture(t)
	ran := f.works.works[0]
	f.works.works = nil
	server := httptest.NewServer(f.handler)
	t.Cleanup(server.Close)
	res, lines := f.stream(t, server, f.member)
	require.Equal(t, http.StatusOK, res.StatusCode)
	var snapshot apigen.ChatWorkSnapshot
	nextEvent(t, lines, "works", &snapshot)
	require.Empty(t, snapshot.Works)

	f.works.write(func() {
		ran.State = chat.WorkDone
		f.works.works = []chat.ViewedWork{ran}
	})

	var change apigen.ChatWorkDetail
	nextEvent(t, lines, "change", &change)
	assert.Len(t, change.Steps, 1)
}

// The snapshot holds no step of a stopped work, so what changes it next
// carries every one.
func TestChatWorkStream_AStoppedWorkIsSentWholeAfterItsSnapshot(t *testing.T) {
	f := newWorksFixture(t)
	f.works.works[0].State = chat.WorkStopped
	f.works.steps[worked] = append(f.works.steps[worked], chat.Step{ID: "s2", State: chat.StepRunning, StartedAt: time.Now()})
	f.works.stamps["s2"] = "1"
	server := httptest.NewServer(f.handler)
	t.Cleanup(server.Close)
	res, lines := f.stream(t, server, f.member)
	require.Equal(t, http.StatusOK, res.StatusCode)
	var snapshot apigen.ChatWorkSnapshot
	nextEvent(t, lines, "works", &snapshot)
	require.Len(t, snapshot.Works, 1)
	require.Empty(t, snapshot.Works[0].Steps)

	f.works.write(func() { f.works.stamps["s2"] = "2" })

	var change apigen.ChatWorkDetail
	nextEvent(t, lines, "change", &change)
	assert.Len(t, change.Steps, 2)
}

// A key that cannot be had changes no stamp when it comes back, so what
// was sent without its words is tried again until they open.
func TestChatWorkStream_SendsAStepsWordsOnceTheyOpen(t *testing.T) {
	f := newWorksFixture(t)
	f.works.steps[worked][0].Unopened = true
	server := httptest.NewServer(f.handler)
	t.Cleanup(server.Close)
	res, lines := f.stream(t, server, f.member)
	require.Equal(t, http.StatusOK, res.StatusCode)
	var snapshot apigen.ChatWorkSnapshot
	nextEvent(t, lines, "works", &snapshot)
	require.Len(t, snapshot.Works, 1)

	// Another step's change is the control: the one that still does not
	// open is not sent with it.
	f.works.write(func() {
		f.works.steps[worked] = append(f.works.steps[worked], chat.Step{ID: "s2", State: chat.StepRunning, StartedAt: time.Now()})
		f.works.stamps["s2"] = "1"
	})
	var change apigen.ChatWorkDetail
	nextEvent(t, lines, "change", &change)
	require.Len(t, change.Steps, 1)
	assert.Equal(t, "s2", change.Steps[0].Id)

	f.works.write(func() {
		title := "list the files"
		f.works.steps[worked][0].Unopened = false
		f.works.steps[worked][0].Words.Title = title
	})
	change = apigen.ChatWorkDetail{}
	nextEvent(t, lines, "change", &change)
	require.Len(t, change.Steps, 1)
	assert.Equal(t, "s1", change.Steps[0].Id)
	require.NotNil(t, change.Steps[0].Title)
	assert.Equal(t, "list the files", *change.Steps[0].Title)
}

// An output cut at its very beginning says where.
func TestChatWorks_ACutAtTheBeginningSaysWhere(t *testing.T) {
	f := newWorksFixture(t)
	output := "end"
	f.works.steps[worked][0].Output = &output
	f.works.steps[worked][0].Cut = &chat.OutputCut{At: 0, Bytes: 10}

	detail := decodeBody[apigen.ChatWorkDetail](t, f.do(t, "GET", f.path("/chat/works/"+worked), "", f.member))

	require.Len(t, detail.Steps, 1)
	require.NotNil(t, detail.Steps[0].OutputCut)
	require.NotNil(t, detail.Steps[0].OutputCut.At)
	assert.Zero(t, *detail.Steps[0].OutputCut.At)
}

func TestChatWorkStream_EndsWhereItsCallerMayNoLongerRead(t *testing.T) {
	for name, lose := range map[string]func(*testing.T, *worksFixture){
		"the right to chat with the bot": func(_ *testing.T, f *worksFixture) { f.lose(org.ActionBotChat) },
		"the right to read chats":        func(_ *testing.T, f *worksFixture) { f.lose(org.ActionChatRead) },
		"the session": func(t *testing.T, f *worksFixture) {
			require.Equal(t, http.StatusNoContent, f.do(t, "POST", "/auth/logout", "", f.member).Code)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newWorksFixture(t)
			server := httptest.NewServer(f.handler)
			t.Cleanup(server.Close)
			res, lines := f.stream(t, server, f.member)
			require.Equal(t, http.StatusOK, res.StatusCode)
			var snapshot apigen.ChatWorkSnapshot
			nextEvent(t, lines, "works", &snapshot)

			lose(t, f)

			for lines.Scan() {
			}
			require.NoError(t, lines.Err(), "the stream ends before the client gives up")
		})
	}
}

func TestChatWorkStream_OneCallerHoldsAFewAtMost(t *testing.T) {
	f := newWorksFixture(t)
	server := httptest.NewServer(f.handler)
	t.Cleanup(server.Close)
	var first *http.Response
	for range 8 {
		res, _ := f.stream(t, server, f.member)
		require.Equal(t, http.StatusOK, res.StatusCode)
		if first == nil {
			first = res
		}
	}
	res, _ := f.stream(t, server, f.member)
	assert.Equal(t, http.StatusTooManyRequests, res.StatusCode)

	require.NoError(t, first.Body.Close())
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		res, _ := f.stream(t, server, f.member)
		defer res.Body.Close()
		assert.Equal(c, http.StatusOK, res.StatusCode)
	}, 5*time.Second, 20*time.Millisecond)
}
