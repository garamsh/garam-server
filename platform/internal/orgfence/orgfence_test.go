package orgfence_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/orgfence"
	"github.com/garamsh/garam/lib/grn"
)

// stands answers the same standing always.
type stands orgfence.Standing

func (s stands) Read(context.Context, grn.GRN, []grn.GRN) (orgfence.Standing, error) {
	return orgfence.Standing(s), nil
}

func (stands) Hold(context.Context, grn.GRN) error { return nil }

// counters reads what a fence counted.
func counters(t *testing.T, r *prometheus.Registry) map[string]float64 {
	t.Helper()
	families, err := r.Gather()
	require.NoError(t, err)
	out := map[string]float64{}
	for _, f := range families {
		out[f.GetName()] = f.GetMetric()[0].GetCounter().GetValue()
	}
	return out
}

var acme, ada = grn.Org("acme"), grn.New(grn.RootOwner, "user", "ada")

func look(changed bool) func(bool) (orgfence.Look, error) {
	return func(bool) (orgfence.Look, error) { return orgfence.Look{Changed: changed}, nil }
}

func TestRun_RestsBeforeItRunsAgainAndCountsBoth(t *testing.T) {
	registry := prometheus.NewRegistry()
	f := orgfence.New(stands{}, 0)
	require.NoError(t, f.RegisterMetrics(registry))
	var began []time.Time
	counted := 0
	attempt := func(ctx context.Context, c *orgfence.Change) {
		began = append(began, time.Now())
		assert.NoError(t, f.Ask(ctx, []grn.GRN{ada}))
		if c.Once("x") {
			counted++
		}
		assert.Error(t, c.Hold(acme, look(true)))
	}
	require.ErrorIs(t, f.Run(context.Background(), acme, false, attempt), orgfence.ErrBusy)
	require.Len(t, began, orgfence.Tries)
	for i := 1; i < len(began); i++ {
		assert.GreaterOrEqual(t, began[i].Sub(began[i-1]), 10*time.Millisecond)
	}
	assert.Equal(t, 1, counted, "one request was counted for each of its attempts")
	assert.Equal(t, map[string]float64{orgfence.RerunsMetric: 2, orgfence.BusyMetric: 1}, counters(t, registry))

	ctx, cancel := context.WithCancel(context.Background())
	began = nil
	require.Error(t, f.Run(ctx, acme, false, func(ctx context.Context, c *orgfence.Change) {
		attempt(ctx, c)
		cancel()
	}))
	assert.Len(t, began, 1, "whoever asked has left")
}

func TestAsk_CountsWhoWasRefusedWhileItWaited(t *testing.T) {
	registry := prometheus.NewRegistry()
	f := orgfence.New(stands{Writing: true}, time.Millisecond)
	require.NoError(t, f.RegisterMetrics(registry))
	require.NoError(t, f.Run(context.Background(), acme, false, func(ctx context.Context, _ *orgfence.Change) {
		assert.ErrorIs(t, f.Ask(ctx, []grn.GRN{ada}), orgfence.ErrBusy)
	}))
	assert.Equal(t, map[string]float64{orgfence.RerunsMetric: 0, orgfence.BusyMetric: 1}, counters(t, registry))
}

// What the address names and the policy service had not heard of is
// waited for once a question was allowed, and nothing is written without.
func TestAllowed_WaitsForWhatTheAddressNames(t *testing.T) {
	team := grn.New("acme", "group", "core")
	behind := behindOn{team, new(int)}
	f := orgfence.New(behind, time.Second)
	for name, takesAway := range map[string]bool{"gives": false, "takes away": true} {
		t.Run(name, func(t *testing.T) {
			*behind.reads = 0
			ran := 0
			require.NoError(t, f.Run(context.Background(), acme, takesAway, func(ctx context.Context, c *orgfence.Change) {
				require.NoError(t, f.Ask(ctx, []grn.GRN{ada}, team))
				if takesAway {
					return
				}
				if ran++; ran == 1 {
					*behind.reads = 0
					require.Error(t, c.Hold(acme, look(false)))
					return
				}
				again, err := f.Allowed(ctx)
				require.NoError(t, err)
				assert.True(t, again)
				again, err = f.Allowed(ctx)
				require.NoError(t, err)
				assert.False(t, again)
				require.NoError(t, c.Hold(acme, look(false)))
			}))
			assert.Equal(t, takesAway, *behind.reads == 0)
		})
	}
}

// behindOn has not heard of one GRN the first two times it is read.
type behindOn struct {
	of    grn.GRN
	reads *int
}

func (b behindOn) Read(_ context.Context, _ grn.GRN, of []grn.GRN) (orgfence.Standing, error) {
	if !slices.Contains(of, b.of) {
		return orgfence.Standing{}, nil
	}
	*b.reads++
	return orgfence.Standing{Behind: *b.reads <= 2}, nil
}

func (behindOn) Hold(context.Context, grn.GRN) error { return nil }

// A write after the first is held to who asks alone, and ends the
// request where it is refused. One that takes back is held to nothing.
func TestHold_AFurtherWriteEndsTheRequestAndIsNotRunAgain(t *testing.T) {
	f := orgfence.New(stands{}, 0)
	ran := 0
	require.NoError(t, f.Run(context.Background(), acme, false, func(ctx context.Context, c *orgfence.Change) {
		ran++
		require.NoError(t, f.Ask(ctx, []grn.GRN{ada}))
		var asked []bool
		saw := func(changed bool) func(bool) (orgfence.Look, error) {
			return func(further bool) (orgfence.Look, error) {
				asked = append(asked, further)
				return orgfence.Look{Changed: changed}, nil
			}
		}
		require.NoError(t, c.Hold(acme, saw(false)))
		// A transaction that was given up wrote nothing.
		c.LetGo()
		require.NoError(t, c.Hold(acme, saw(false)))
		require.NoError(t, c.Hold(acme, saw(false)))
		c.LetGo()
		require.ErrorIs(t, c.Hold(acme, saw(true)), orgfence.ErrBusy)
		assert.False(t, c.Moved())
		assert.Equal(t, []bool{false, false, true, true}, asked)
		assert.Nil(t, orgfence.In(orgfence.TakingBack(ctx)))
	}))
	assert.Equal(t, 1, ran)
}

// Where the server has no Cowork there is no page for a request to rest
// on, and it is written as any other.
func TestRestsOnPages_WithoutCoworkThereIsNone(t *testing.T) {
	f := orgfence.New(stands{}, 0)
	require.NoError(t, f.Run(t.Context(), grn.Org("acme"), false, func(ctx context.Context, c *orgfence.Change) {
		require.NoError(t, f.Ask(ctx, nil))
		require.NoError(t, f.RestsOnPages(ctx, "page"))
		changed, err := c.SharedOtherwise(ctx, nil)
		require.NoError(t, err)
		assert.False(t, changed)
	}))
}
