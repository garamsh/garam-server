package document

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/sergi/go-diff/diffmatchpatch"
)

// A block is one line of a page's body, named by the Yjs item ID of the
// line break that opens it, so its ID holds while that break stands,
// whatever is written before it or in it (garam ADR-0363 decision 10).
// A write of a whole body therefore keeps the breaks of the lines it
// keeps. Which line of the new body is which of the old one is decided
// as the shared editor decides it (garam's lib/design,
// cowork/editor/markdown.ts, rereadMarkdown), so an editor and the
// platform name the same line the same.

// FirstBlock names the body's first line, which no line break opens.
const FirstBlock = "first"

// Block is one line of a page's body.
type Block struct {
	ID   string
	Text string
}

// blocksOf answers the blocks of the page d holds.
func blocksOf(d LiveDoc) ([]Block, error) {
	body, err := d.Text()
	if err != nil {
		return nil, err
	}
	breaks, err := d.Breaks()
	if err != nil {
		return nil, err
	}
	out := []Block{}
	for i, line := range strings.Split(body, "\n") {
		b := Block{ID: FirstBlock, Text: strings.TrimSuffix(line, "\r")}
		if i > 0 {
			b.ID = breaks[i-1]
		}
		out = append(out, b)
	}
	return out, nil
}

// Blocks answers the blocks of the page whose state is s.
func Blocks(e Engine, s LiveState) ([]Block, error) {
	d, err := open(e, s)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	return blocksOf(d)
}

// linePlan is what becomes of one line of a body: it says text, or is
// removed, and the lines added stand after it.
type linePlan struct {
	text    string
	removed bool
	added   []string
}

// delta collects the steps of a change to a text, joining those of a
// kind.
type delta []Op

func (d *delta) add(op Op) {
	if op == (Op{}) {
		return
	}
	if n := len(*d); n > 0 {
		last := &(*d)[n-1]
		switch {
		case op.Retain > 0 && last.Retain > 0:
			last.Retain += op.Retain
			return
		case op.Delete > 0 && last.Delete > 0:
			last.Delete += op.Delete
			return
		case op.Insert != "" && last.Insert != "":
			last.Insert += op.Insert
			return
		}
	}
	*d = append(*d, op)
}

// diff adds the steps that make from into to: a diff by characters, so
// each change keeps its place.
func (d *delta) diff(from, to string) {
	for _, part := range diffs(from, to) {
		switch part.Type {
		case diffmatchpatch.DiffEqual:
			d.add(Op{Retain: units(part.Text)})
		case diffmatchpatch.DiffDelete:
			d.add(Op{Delete: units(part.Text)})
		case diffmatchpatch.DiffInsert:
			d.add(Op{Insert: part.Text})
		}
	}
}

// steps are the collected ones: a retain at the end keeps what is there
// already.
func (d delta) steps() []Op {
	if n := len(d); n > 0 && d[n-1].Retain > 0 {
		return d[:n-1]
	}
	return d
}

// planDelta answers the steps that do to lines what plan says, with the
// lines before put ahead of the first, and the text they leave. A line
// that stays keeps the line break that opens it.
func planDelta(lines []string, before []string, plan []linePlan) ([]Op, string) {
	var d delta
	var made []string
	put := func(text string) {
		if len(made) > 0 {
			d.add(Op{Insert: "\n"})
		}
		d.add(Op{Insert: text})
		made = append(made, text)
	}
	for _, text := range before {
		put(text)
	}
	for i, line := range lines {
		p := plan[i]
		opens := i > 0
		switch {
		case p.removed:
			if opens {
				d.add(Op{Delete: 1})
			}
			d.add(Op{Delete: units(line)})
		default:
			switch {
			case opens && len(made) == 0:
				d.add(Op{Delete: 1})
			case opens:
				d.add(Op{Retain: 1})
			case len(made) > 0:
				d.add(Op{Insert: "\n"})
			}
			d.diff(line, p.text)
			made = append(made, p.text)
		}
		for _, text := range p.added {
			put(text)
		}
	}
	return d.steps(), strings.Join(made, "\n")
}

// lineDelta answers the steps that make the body from into to, each
// line to keeps of from left on its own line break.
func lineDelta(from, to string) []Op {
	was, now := strings.Split(from, "\n"), strings.Split(to, "\n")
	pairs := pairLines(was, now)
	plan := make([]linePlan, len(was))
	var before []string
	at, next := -1, 0
	// The lines put in between two that stay go after the first of them.
	put := func(until int) {
		if at < 0 {
			before = now[next:until]
		} else {
			plan[at].added = now[next:until]
		}
	}
	for i := range was {
		j := pairs[i]
		if j < 0 {
			plan[i].removed = true
			continue
		}
		put(j)
		plan[i].text = now[j]
		at, next = i, j+1
	}
	put(len(now))
	steps, _ := planDelta(was, before, plan)
	return steps
}

// BlocksChanged counts the lines that differ between two bodies: those
// changed where they stand, those put in and those taken out.
func BlocksChanged(from, to string) int {
	if from == to {
		return 0
	}
	was, now := strings.Split(from, "\n"), strings.Split(to, "\n")
	changed, kept := 0, 0
	for i, j := range pairLines(was, now) {
		switch {
		case j < 0:
			changed++
		case was[i] != now[j]:
			changed++
			kept++
		default:
			kept++
		}
	}
	return changed + len(now) - kept
}

// largeMatch is how many pairs of lines are compared before the first
// match after the last one is taken instead, as the editor does.
const largeMatch = 4_000_000

// pairLines answers, for each line of was, the line of now that is the
// same one, or -1: a line that stands as it was, or one changed where it
// stood.
func pairLines(was, now []string) []int {
	pairs := commonLines(was, now)
	next, from := 0, 0
	// settle gives the changed lines before a line that stayed to the old
	// ones there, each to the first it is like.
	settle := func(i, j int) {
		if (i-next)*(j-from) <= largeMatch {
			for k := from; k < j; k++ {
				for old := next; old < i; old++ {
					if likeness(was[old], now[k]) >= 0.5 {
						pairs[old], next = k, old+1
						break
					}
				}
			}
		}
		next, from = i+1, j+1
	}
	for i := range was {
		if i >= next && pairs[i] >= 0 {
			settle(i, pairs[i])
		}
	}
	settle(len(was), len(now))
	return pairs
}

// commonLines pairs the lines of a longest run a and b have in common,
// in order, a carriage return at the end of a line aside.
func commonLines(a, b []string) []int {
	bare := func(lines []string) []string {
		out := make([]string, len(lines))
		for i, l := range lines {
			out[i] = strings.TrimSuffix(l, "\r")
		}
		return out
	}
	a, b = bare(a), bare(b)
	pairs := make([]int, len(a))
	for i := range pairs {
		pairs[i] = -1
	}
	start, endA, endB := 0, len(a), len(b)
	for start < endA && start < endB && a[start] == b[start] {
		pairs[start] = start
		start++
	}
	for endA > start && endB > start && a[endA-1] == b[endB-1] {
		endA--
		endB--
		pairs[endA] = endB
	}
	n, m := endA-start, endB-start
	if n*m > largeMatch {
		places := map[string][]int{}
		for j := start; j < endB; j++ {
			places[b[j]] = append(places[b[j]], j)
		}
		from := start
		for i := start; i < endA; i++ {
			held := places[a[i]]
			if k, _ := slices.BinarySearch(held, from); k < len(held) {
				pairs[i], from = held[k], held[k]+1
			}
		}
		return pairs
	}
	length := make([][]uint32, n+1)
	for i := range length {
		length[i] = make([]uint32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[start+i] == b[start+j] {
				length[i][j] = length[i+1][j+1] + 1
			} else {
				length[i][j] = max(length[i+1][j], length[i][j+1])
			}
		}
	}
	for i, j := 0, 0; i < n && j < m; {
		switch {
		case a[start+i] == b[start+j]:
			pairs[start+i] = start + j
			i++
			j++
		case length[i+1][j] >= length[i][j+1]:
			i++
		default:
			j++
		}
	}
	return pairs
}

// marker is what a line of markdown opens with that is not its words.
var marker = regexp.MustCompile(`^(#{1,3}|[-*]( \[[ x]\])?|\d+[.)]|>)[\s\p{Z}\x{feff}]`)

// likeness is how much of the shorter of two lines the other begins and
// ends with, their markers left out: from 0 to 1.
func likeness(one, other string) float64 {
	a := utf16.Encode([]rune(marker.ReplaceAllString(one, "")))
	b := utf16.Encode([]rune(marker.ReplaceAllString(other, "")))
	least := min(len(a), len(b))
	if least == 0 {
		if len(a) == len(b) {
			return 1
		}
		return 0
	}
	head := 0
	for head < least && a[head] == b[head] {
		head++
	}
	tail := 0
	for tail < least-head && a[len(a)-1-tail] == b[len(b)-1-tail] {
		tail++
	}
	return float64(head+tail) / float64(least)
}
