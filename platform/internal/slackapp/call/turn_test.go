package call_test

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/slackapp/call"
	"github.com/garamsh/garam/lib/grn"
)

// waiting has how many answers of each organization wait.
type waiting struct {
	mu   sync.Mutex
	orgs []string
	left map[string]int
}

func newWaiting(orgs ...string) *waiting {
	w := &waiting{orgs: orgs, left: map[string]int{}}
	for _, org := range orgs {
		w.left[org] = 2
	}
	return w
}

func (w *waiting) Turn(context.Context, call.Sort) (call.Turn, bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.orgs) == 0 {
		return call.Turn{}, false, nil
	}
	next := w.orgs[0]
	w.orgs = w.orgs[1:]
	return call.Turn{Org: next}, true, nil
}

func (*waiting) EndTurn(context.Context, call.Turn) error { return nil }

func (w *waiting) NextAnswer(_ context.Context, t call.Turn) (call.Said, bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.left[t.Org] == 0 {
		return call.Said{}, false, nil
	}
	w.left[t.Org]--
	return call.Said{Org: grn.Org(t.Org), Text: "ok", Run: uuid.New(), At: time.Now()}, true, nil
}

func (*waiting) EndAnswer(context.Context, call.Said, bool) error { return nil }

// made tells of each call that is made, by its organization, of which one
// has to wait.
type made struct {
	calls chan string
	slow  string
	until chan struct{}
	err   error
}

func (m made) Make(_ context.Context, r connection.Request) (connection.Call, error) {
	org := r.Org.Identifier
	if org == m.slow {
		<-m.until
	}
	m.calls <- org
	return connection.Call{}, m.err
}

func TestAnswers_AnOrganizationWhoseSlackIsSlowDelaysNoOther(t *testing.T) {
	m := made{calls: make(chan string, 4), slow: "slow", until: make(chan struct{})}
	ctx, cancel := context.WithCancel(t.Context())
	over := make(chan struct{})
	go func() {
		defer close(over)
		call.NewAnswers(newWaiting("slow", "other"), m, "post_message", slog.New(slog.DiscardHandler)).
			Run(ctx, time.Millisecond, func(err error) { t.Error(err) })
	}()
	for range 2 {
		select {
		case org := <-m.calls:
			assert.Equal(t, "other", org)
		case <-time.After(10 * time.Second):
			require.Fail(t, "the other organization waits for the slow one")
		}
	}
	close(m.until)
	assert.Equal(t, []string{"slow", "slow"}, []string{<-m.calls, <-m.calls})
	cancel()
	<-over
}

func TestAnswers_OneThatFailsLeavesTheOthersTheirs(t *testing.T) {
	m := made{calls: make(chan string, 4), err: errors.New("away")}
	err := call.NewAnswers(newWaiting("one", "two"), m, "post_message", slog.New(slog.DiscardHandler)).Post(t.Context())
	require.ErrorIs(t, err, m.err)
	close(m.calls)
	var tried []string
	for org := range m.calls {
		tried = append(tried, org)
	}
	assert.Equal(t, []string{"one", "one", "two", "two"}, tried)
}
