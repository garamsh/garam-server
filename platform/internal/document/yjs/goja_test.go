package yjs_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/yjs"
)

func TestEngine_DiffAnswersWhatAStateVectorLacksAndPendingWhatWaits(t *testing.T) {
	e, err := yjs.New()
	require.NoError(t, err)
	a, err := e.Open(nil)
	require.NoError(t, err)
	defer a.Close()
	_, err = a.Edit([]document.Op{{Insert: "plan 🌱"}})
	require.NoError(t, err)
	state, err := a.State()
	require.NoError(t, err)

	b, err := e.Open(state)
	require.NoError(t, err)
	defer b.Close()
	vector, err := b.StateVector()
	require.NoError(t, err)
	// "plan 🌱" is 7 UTF-16 units: the emoji takes two.
	skipped, err := a.Edit([]document.Op{{Retain: 7}, {Insert: " one"}})
	require.NoError(t, err)
	_, err = a.Edit([]document.Op{{Retain: 11}, {Insert: " two"}})
	require.NoError(t, err)

	diff, err := a.Diff(vector)
	require.NoError(t, err)
	require.NoError(t, b.Apply(diff))
	text, err := b.Text()
	require.NoError(t, err)
	assert.Equal(t, "plan 🌱 one two", text)

	pending, err := b.Pending()
	require.NoError(t, err)
	assert.False(t, pending, "control: an update whose edits it builds on are held waits on nothing")

	d, err := e.Open(nil)
	require.NoError(t, err)
	defer d.Close()
	require.NoError(t, d.Apply(skipped))
	pending, err = d.Pending()
	require.NoError(t, err)
	assert.True(t, pending, "an update built on edits the state lacks waits")

	_, err = a.Diff([]byte{0xff, 0xff, 0xff})
	assert.Error(t, err, "bytes that are not a state vector are refused")
}

// TestEngine_ACharacterIsFoundByItsIDWhereverItWent holds that an ID
// names its character through what is typed around it and in a state
// opened again, and that a deleted one answers where it stood.
func TestEngine_ACharacterIsFoundByItsIDWhereverItWent(t *testing.T) {
	e, err := yjs.New()
	require.NoError(t, err)
	d, err := e.Open(nil)
	require.NoError(t, err)
	defer d.Close()
	edit := func(ops ...document.Op) {
		t.Helper()
		_, err := d.Edit(ops)
		require.NoError(t, err)
	}
	edit(document.Op{Insert: "a 🌱 small boat\n"})
	// "small" is at 5: the emoji takes two units.
	ids, err := d.IDs([]int{5, 9})
	require.NoError(t, err)
	require.Len(t, ids, 2)
	at := func(d document.LiveDoc) []int {
		t.Helper()
		out, err := d.Offsets(ids)
		require.NoError(t, err)
		return out
	}
	assert.Equal(t, []int{5, 10}, at(d), "a first one answers where it starts and a last one where it ends")
	edit(document.Op{Insert: "xx"})
	edit(document.Op{Retain: 9}, document.Op{Insert: "--"})
	assert.Equal(t, []int{7, 14}, at(d))
	state, err := d.State()
	require.NoError(t, err)
	again, err := e.Open(state)
	require.NoError(t, err)
	defer again.Close()
	assert.Equal(t, []int{7, 14}, at(again))
	edit(document.Op{Retain: 6}, document.Op{Delete: 9})
	assert.Equal(t, []int{6, 6}, at(d), "both were deleted, where they stood")
}

// TestEngine_ManyPlacesAreFoundInOneWalk holds that a page's places are
// found together: as many conversations as a page holds, after many
// edits, take about what a hundredth of them spread over the same text
// takes. Finding each by a walk of its own takes a hundred times that.
// The two are timed one after the other in the same process, so a busy
// machine slows both.
func TestEngine_ManyPlacesAreFoundInOneWalk(t *testing.T) {
	const places, few, edits = 500, 5, 2000
	e, err := yjs.New()
	require.NoError(t, err)
	d, err := e.Open(nil)
	require.NoError(t, err)
	defer d.Close()
	_, err = d.Edit([]document.Op{{Insert: strings.Repeat("a line of a page\n", edits)}})
	require.NoError(t, err)
	// Each insertion splits the text once more.
	split := make([]document.Op, 0, 2*edits)
	for range edits {
		split = append(split, document.Op{Insert: "+"}, document.Op{Retain: 17})
	}
	_, err = d.Edit(split)
	require.NoError(t, err)
	// find times n places over the whole text, the fastest of three.
	find := func(n int) time.Duration {
		step := places / n * 60
		at := make([]int, 0, 2*n)
		for i := range n {
			at = append(at, i*step, i*step+9)
		}
		var fastest time.Duration
		for range 3 {
			start := time.Now()
			ids, err := d.IDs(at)
			require.NoError(t, err)
			found, err := d.Offsets(ids)
			require.NoError(t, err)
			took := time.Since(start)
			for i := range n {
				assert.Equal(t, []int{i * step, i*step + 10}, found[2*i:2*i+2])
			}
			if fastest == 0 || took < fastest {
				fastest = took
			}
		}
		return fastest
	}
	one, all := find(few), find(places)
	t.Logf("%d places: %v, %d places: %v, after %d edits", few, one, places, all, edits)
	assert.Less(t, all, 20*one)
}
