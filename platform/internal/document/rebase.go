// The merge of a change written over an earlier version is the desktop
// hub's (garam-desktop/internal/document/rebase.go, ADR-0228), kept
// the same so garam.sh and the hub merge two editors alike.

package document

import (
	"slices"
	"strings"

	"github.com/sergi/go-diff/diffmatchpatch"
)

// differ diffs text by characters.
var differ = diffmatchpatch.New()

// rebase carries what changed made of base onto current: a change
// written over an earlier version, merged into what others wrote since
// (ADR-0228). Each stretch changed alters in base moves to where it
// now stands in current; it answers false where others changed any of
// that stretch, or a character either side of it, since the change has
// then no place but a guess.
func rebase(base, changed, current string) (string, bool) {
	if base == current {
		return changed, true
	}
	kept := equalRuns(base, current)
	var out strings.Builder
	at := 0
	for _, e := range edits(base, changed) {
		start, ok := moved(kept, len(base), e.start, e.end)
		if !ok {
			return "", false
		}
		out.WriteString(current[at:start])
		out.WriteString(e.insert)
		at = start + e.end - e.start
	}
	out.WriteString(current[at:])
	return out.String(), true
}

// moved is where the bytes start to end of a text n bytes long stand in
// a later text that keeps the runs kept of it. They move only when they
// lie, with a byte either side, in one run the later text kept.
func moved(kept []run, n, start, end int) (int, bool) {
	lo, hi := max(start-1, 0), min(end+1, n)
	i := slices.IndexFunc(kept, func(r run) bool { return r.from <= lo && hi <= r.from+r.length })
	if i < 0 {
		return 0, false
	}
	return kept[i].to + start - kept[i].from, true
}

// run is a stretch of text two versions share: length bytes at from in
// one and at to in the other.
type run struct{ from, to, length int }

// equalRuns are the stretches of a that b keeps, in order.
func equalRuns(a, b string) []run {
	var all []run
	from, to := 0, 0
	for _, d := range diffs(a, b) {
		n := len(d.Text)
		switch d.Type {
		case diffmatchpatch.DiffEqual:
			all = append(all, run{from: from, to: to, length: n})
			from, to = from+n, to+n
		case diffmatchpatch.DiffDelete:
			from += n
		case diffmatchpatch.DiffInsert:
			to += n
		}
	}
	return all
}

// edit replaces the bytes start to end of a text with insert.
type edit struct {
	start, end int
	insert     string
}

// edits are what makes a into b, in order.
func edits(a, b string) []edit {
	var all []edit
	at := 0
	for _, d := range diffs(a, b) {
		switch d.Type {
		case diffmatchpatch.DiffEqual:
			at += len(d.Text)
			continue
		case diffmatchpatch.DiffDelete:
			if n := len(all); n > 0 && all[n-1].end == at {
				all[n-1].end += len(d.Text)
			} else {
				all = append(all, edit{start: at, end: at + len(d.Text)})
			}
			at += len(d.Text)
		case diffmatchpatch.DiffInsert:
			if n := len(all); n > 0 && all[n-1].end == at {
				all[n-1].insert += d.Text
			} else {
				all = append(all, edit{start: at, end: at, insert: d.Text})
			}
		}
	}
	return all
}

func diffs(from, to string) []diffmatchpatch.Diff {
	return differ.DiffCleanupSemantic(differ.DiffMain(from, to, false))
}
