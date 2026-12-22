package document_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
)

func (s *server) blocks() []document.Block {
	s.t.Helper()
	b, err := document.Blocks(s.e, s.state)
	require.NoError(s.t, err)
	return b
}

// ids are the block IDs of the page by what each block says.
func (s *server) ids() map[string]string {
	s.t.Helper()
	out := map[string]string{}
	for _, b := range s.blocks() {
		out[b.Text] = b.ID
	}
	return out
}

func TestBlocks_AreTheSameOnEveryReadAndAfterAFold(t *testing.T) {
	s := newServer(t, document.NodePage, "one\ntwo\n\nthree")
	first := s.blocks()
	require.Len(t, first, 4)
	assert.Equal(t, document.FirstBlock, first[0].ID)
	assert.Equal(t, first, s.blocks())

	require.NoError(t, s.push(s.join().edit(document.Op{Retain: 1}, document.Op{Insert: "N"})))
	after := s.blocks()
	folded, err := document.Fold(s.e, s.state)
	require.NoError(t, err)
	s.state = document.LiveState{State: folded, Revision: s.state.Revision}
	assert.Equal(t, after, s.blocks(), "a fold renames no block")
	for i := range first {
		assert.Equal(t, first[i].ID, after[i].ID, "writing in a line renames none")
	}
}

// TestBlocks_AWholeBodyKeepsTheIDsOfTheLinesItKeeps holds the rules the
// web and the desktop editor's rereadMarkdown keeps: a line unchanged or
// changed where it stood is the same block, one put in is new, the new
// half of a split is new, and a join ends the second.
func TestBlocks_AWholeBodyKeepsTheIDsOfTheLinesItKeeps(t *testing.T) {
	for name, c := range map[string]struct {
		from, to string
		// same names the lines of to and the line of from each is.
		same map[string]string
		// fresh are the lines of to that are blocks of their own.
		fresh []string
	}{
		"a line put in before": {
			from: "alpha\nbravo\ncharlie", to: "alpha\nnew\nbravo\ncharlie",
			same: map[string]string{"bravo": "bravo", "charlie": "charlie"}, fresh: []string{"new"},
		},
		"a line changed where it stood": {
			from: "alpha\nbravo is here\ncharlie", to: "alpha\nbravo was here\ncharlie",
			same: map[string]string{"bravo was here": "bravo is here", "charlie": "charlie"},
		},
		"a line changed under one put in": {
			from: "alpha\nbravo is here\ncharlie", to: "alpha\nzulu\nbravo was here\ncharlie",
			same: map[string]string{"bravo was here": "bravo is here"}, fresh: []string{"zulu"},
		},
		"a line split": {
			from: "alpha\nbravo golf\ncharlie", to: "alpha\nbravo\n golf\ncharlie",
			same: map[string]string{"bravo": "bravo golf", "charlie": "charlie"}, fresh: []string{" golf"},
		},
		"two lines joined": {
			from: "alpha\nbravo long\ngo\ncharlie", to: "alpha\nbravo longgo\ncharlie",
			same: map[string]string{"bravo longgo": "bravo long", "charlie": "charlie"},
		},
		"a paragraph made a heading": {
			from: "alpha\nbravo\ncharlie", to: "alpha\n## bravo\ncharlie",
			same: map[string]string{"## bravo": "bravo"},
		},
		"a task put in above one that was ticked": {
			from: "alpha\n- [ ] ship task 1", to: "alpha\n- [ ] ship task 2\n- [x] ship task 1",
			same: map[string]string{"- [x] ship task 1": "- [ ] ship task 1"}, fresh: []string{"- [ ] ship task 2"},
		},
		"two lines both like the one that went": {
			from: "alpha\n- [ ] ship task 1", to: "alpha\n- [ ] ship task 2\n- [x] ship task 3",
			fresh: []string{"- [ ] ship task 2", "- [x] ship task 3"},
		},
		"two changed lines": {
			from: "alpha\nthe first line here\nanother thing entirely",
			to:   "alpha\nthe first line here now\nanother thing entirely now",
			same: map[string]string{
				"the first line here now":    "the first line here",
				"another thing entirely now": "another thing entirely",
			},
		},
		"a line split at a space that went": {
			from: "alpha\nbravo golf\ncharlie", to: "alpha\nbravo\ngolf\ncharlie",
			same: map[string]string{"bravo": "bravo golf"}, fresh: []string{"golf"},
		},
		"a line taken out": {
			from: "alpha\nbravo\ncharlie", to: "alpha\ncharlie",
			same: map[string]string{"charlie": "charlie"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t, document.NodePage, c.from)
			was := s.ids()
			require.NoError(t, s.write(c.from, c.to))
			require.Equal(t, c.to, s.body)
			now := s.ids()
			for line, before := range c.same {
				assert.Equal(t, was[before], now[line], line)
			}
			for _, line := range c.fresh {
				for _, id := range was {
					assert.NotEqual(t, id, now[line], line)
				}
			}
			assert.Equal(t, document.FirstBlock, now["alpha"])
		})
	}
}

func TestBlocks_AMovedLineIsANewBlockAndTheRestStand(t *testing.T) {
	const from = "alpha\nbravo\ncharlie\ndelta"
	s := newServer(t, document.NodePage, from)
	was := s.ids()
	require.NoError(t, s.write(from, "alpha\ncharlie\ndelta\nbravo"))
	now := s.ids()
	assert.Equal(t, was["charlie"], now["charlie"])
	assert.Equal(t, was["delta"], now["delta"])
	assert.NotEqual(t, was["bravo"], now["bravo"])
}

func TestBlocks_LeaveTheReturnOfALineOutOfItsText(t *testing.T) {
	s := newServer(t, document.NodePage, "one\r\ntwo")
	assert.Equal(t, "one", s.blocks()[0].Text)
}

func TestBlocksChanged_CountsLinesChangedPutInAndTakenOut(t *testing.T) {
	assert.Zero(t, document.BlocksChanged("a\nb", "a\nb"))
	assert.Equal(t, 1, document.BlocksChanged("alpha\nbravo is", "alpha\nbravo was"))
	assert.Equal(t, 2, document.BlocksChanged("alpha", "alpha\nx\ny"))
	assert.Equal(t, 1, document.BlocksChanged("alpha\nbravo", "alpha"))
	assert.Equal(t, 50, document.BlocksChanged("alpha", "alpha"+strings.Repeat("\nz", 50)))
}
