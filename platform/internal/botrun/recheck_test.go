package botrun_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// rechecked keeps the runs and who asked in each, by ID.
type rechecked struct {
	open    []botrun.Open
	asked   map[string][]botrun.Asker
	fails   map[string]error
	stopped []string
}

func (r *rechecked) Open(_ context.Context, after string, most int) (out []botrun.Open, err error) {
	for _, run := range r.open {
		if run.ID > after && len(out) < most {
			out = append(out, run)
		}
	}
	return out, nil
}

func (r *rechecked) Asked(_ context.Context, id string, _, _ grn.GRN) ([]botrun.Asker, error) {
	return r.asked[id], r.fails[id]
}

func (r *rechecked) StopAsked(_ context.Context, id string) error {
	r.stopped = append(r.stopped, id)
	return nil
}

var (
	acme = grn.Org("acme")
	bot  = grn.New("acme", "bot", "triage")
	ada  = grn.New("acme", "user", "ada")
	bo   = grn.New("acme", "user", "bo")
)

// add is a run of the bot that who asked for, each nameable.
func (r *rechecked) add(id string, who ...grn.GRN) {
	r.open = append(r.open, botrun.Open{ID: id, Org: acme, Bot: bot})
	if r.asked == nil {
		r.asked = map[string][]botrun.Asker{}
	}
	for _, w := range who {
		r.asked[id] = append(r.asked[id], botrun.Asker{Who: w.String(), Subject: w.String()})
	}
}

func TestRecheck_ARunStopsWhereOneWhoAskedMayNoLongerGiveWork(t *testing.T) {
	runs := &rechecked{}
	runs.add("1", ada)
	runs.add("2", bo)
	runs.add("3", bo, ada)
	runs.add("4", bot)
	var questions []string
	require.NoError(t, botrun.Recheck(t.Context(), runs, func(_ context.Context, who, _ grn.GRN) (bool, error) {
		questions = append(questions, who.Identifier)
		return who != ada, nil
	}))
	assert.Equal(t, []string{"1", "3"}, runs.stopped)
	assert.Equal(t, []string{"ada", "bo"}, questions, "each is asked once, and the bot not of itself")
}

func TestRecheck_OneWhoCannotBeNamedNeedsNoAnswer(t *testing.T) {
	runs := &rechecked{}
	runs.add("1", ada)
	runs.asked["1"][0].Subject = ""
	require.NoError(t, botrun.Recheck(t.Context(), runs, func(context.Context, grn.GRN, grn.GRN) (bool, error) {
		t.Fatal("the policy service is not asked")
		return false, nil
	}))
	assert.Equal(t, []string{"1"}, runs.stopped)
}

func TestRecheck_ARunWhoseQuestionHasNoAnswerRunsOn(t *testing.T) {
	runs := &rechecked{}
	runs.add("1", ada)
	runs.add("2", bo)
	silent := errorx.New(errorx.KindUnavailable, "the policy service does not answer")
	err := botrun.Recheck(t.Context(), runs, func(_ context.Context, who, _ grn.GRN) (bool, error) {
		if who == ada {
			return false, silent
		}
		return false, nil
	})
	assert.ErrorIs(t, err, silent)
	assert.Equal(t, []string{"2"}, runs.stopped, "what was answered still holds")
}

func TestRecheck_EveryPageIsGoneThrough(t *testing.T) {
	runs := &rechecked{}
	for i := range botrun.SweepBatch + 1 {
		runs.add(fmt.Sprintf("%05d", i), ada)
	}
	require.NoError(t, botrun.Recheck(t.Context(), runs, func(context.Context, grn.GRN, grn.GRN) (bool, error) {
		return false, nil
	}))
	assert.Len(t, runs.stopped, botrun.SweepBatch+1)
}

func TestRecheck_ThoseWhoCannotBeNamedStopBeforeAnythingIsAsked(t *testing.T) {
	runs := &rechecked{}
	runs.add("1", ada)
	runs.add("2", bo)
	runs.asked["2"][0].Subject = ""
	require.NoError(t, botrun.Recheck(t.Context(), runs, func(context.Context, grn.GRN, grn.GRN) (bool, error) {
		assert.Equal(t, []string{"2"}, runs.stopped)
		return true, nil
	}))
	assert.Equal(t, []string{"2"}, runs.stopped)
}

func TestRecheck_ARunThatFailsKeepsNoOtherFromBeingAskedAbout(t *testing.T) {
	broken, bad := errorx.New(errorx.KindInternal, "unread"), errorx.New(errorx.KindInternal, "no name")
	runs := &rechecked{fails: map[string]error{"1": broken}}
	runs.add("1", ada)
	runs.add("2", ada)
	runs.add("3", ada)
	runs.open[1].Err = bad
	err := botrun.Recheck(t.Context(), runs, func(context.Context, grn.GRN, grn.GRN) (bool, error) {
		return false, nil
	})
	assert.ErrorIs(t, err, broken, "the first failure")
	assert.Equal(t, []string{"3"}, runs.stopped)
}
