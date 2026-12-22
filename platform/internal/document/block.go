package document

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/sergi/go-diff/diffmatchpatch"
)

// A block is one line of a page's body, named by the Yjs item ID of the
// line break that opens it, so its ID holds while that break stands,
// whatever is written before it or in it (garam ADR-0363 decision 10).
// A write of a whole body therefore keeps the breaks of the lines it
// keeps. Which line of the new body is which of the old one is decided
// as the shared editor decides it (garam's lib/design,
// cowork/editor/markdown.ts, rereadMarkdown), and the first half of a
// split and the first line of a join keep theirs, as an editor's own
// Enter and Backspace leave them.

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

// largeGap is how many pairs of changed lines are compared for how
// alike they are. Past it they are lines of their own: the editor's own
// bound is largeMatch, which one request may not cost a server.
const largeGap = 250_000

// pairLines answers, for each line of was, the line of now that is the
// same one, or -1: a line that stands as it was, one changed where it
// stood, or the first line of a split or a join.
func pairLines(was, now []string) []int {
	pairs := commonLines(was, now)
	next, from := 0, 0
	settle := func(i, j int) {
		for k, at := range sameLines(was[next:i], now[from:j]) {
			if at >= 0 {
				pairs[next+k] = from + at
			}
		}
		next, from = i+1, j+1
	}
	for i := range was {
		if pairs[i] >= 0 {
			settle(i, pairs[i])
		}
	}
	settle(len(was), len(now))
	return pairs
}

// sameLines answers which of the changed lines now is which of the
// lines was, as the editor's sameLinesOf does: first those that say the
// same under another marker, then between those the ones most alike,
// all in order. A line that could as well be another is left out: taken
// for the wrong one, it would be overwritten by a change to that one.
func sameLines(was, now []string) []int {
	old, made := words(was, "was"), words(now, "now")
	pairs := commonLines(old.keys, made.keys)
	k, j := 0, 0
	anchors := slices.Clone(pairs)
	for x, y := range append(anchors, len(now)) {
		if y < 0 {
			continue
		}
		pairAlike(pairs, old.said, made.said, k, x, j, y)
		k, j = x+1, y+1
	}
	pairHalves(pairs, was, now)
	return pairs
}

// said is what lines say without their markers, and a key for each that
// no empty line shares: those all say the same, so they say nothing.
type said struct {
	said [][]uint16
	keys []string
}

func words(lines []string, side string) said {
	out := said{said: make([][]uint16, len(lines)), keys: make([]string, len(lines))}
	for i, line := range lines {
		text := strings.TrimFunc(marker.ReplaceAllString(line, ""), isSpace)
		out.said[i] = utf16.Encode([]rune(text))
		out.keys[i] = text
		if text == "" {
			out.keys[i] = side + " " + strconv.Itoa(i) + "\n"
		}
	}
	return out
}

// alike is how much of both lines is shared for one to be the other
// changed, and ahead how far that is to be of any other line it may be
// instead.
const (
	alike = 0.5
	ahead = 0.2
)

// most is the most any pair of a line holds of the shorter of the two,
// and the next to it.
type most struct{ score, next float64 }

func (m *most) note(part float64) {
	if part > m.score {
		m.score, m.next = part, m.score
	} else {
		m.next = max(m.next, part)
	}
}

// rival is what another pair of the line holds, beside one of part.
func (m most) rival(part float64) float64 {
	if part == m.score {
		return m.next
	}
	return m.score
}

// pairAlike pairs the lines of was from k to x with those of now from j
// to y that are alike, the most alike first.
func pairAlike(pairs []int, was, now [][]uint16, k, x, j, y int) {
	if (x-k)*(y-j) > largeGap {
		return
	}
	type match struct {
		old, made   int
		score, part float64
	}
	var found []match
	olds, mades := make([]most, x-k), make([]most, y-j)
	for a := k; a < x; a++ {
		for b := j; b < y; b++ {
			n := shared(was[a], now[b])
			if n == 0 {
				continue
			}
			part := float64(n) / float64(min(len(was[a]), len(now[b])))
			olds[a-k].note(part)
			mades[b-j].note(part)
			score := float64(2*n) / float64(len(was[a])+len(now[b]))
			if score >= alike {
				found = append(found, match{a, b, score, part})
			}
		}
	}
	slices.SortStableFunc(found, func(a, b match) int { return cmp.Compare(b.score, a.score) })
	for _, m := range found {
		if m.score >= olds[m.old-k].rival(m.part)+ahead &&
			m.score >= mades[m.made-j].rival(m.part)+ahead &&
			inOrder(pairs[k:x], m.old-k, m.made) {
			pairs[m.old] = m.made
		}
	}
}

// inOrder reports whether line old may be paired with made and cross no
// pair there is.
func inOrder(pairs []int, old, made int) bool {
	if pairs[old] >= 0 {
		return false
	}
	for i := old - 1; i >= 0; i-- {
		if pairs[i] >= 0 {
			if pairs[i] >= made {
				return false
			}
			break
		}
	}
	for i := old + 1; i < len(pairs); i++ {
		if pairs[i] >= 0 {
			return pairs[i] > made
		}
	}
	return true
}

// pairHalves pairs a line split in two with its first half, and the
// first of two lines joined with the line they made. Each half is as
// like the whole as the other, so pairAlike takes neither.
func pairHalves(pairs []int, was, now []string) {
	if len(was)*len(now) > largeMatch {
		return
	}
	taken := make([]bool, len(now))
	for _, j := range pairs {
		if j >= 0 {
			taken[j] = true
		}
	}
	free := func(i int) bool { return i < len(pairs) && pairs[i] < 0 }
	open := func(j int) bool { return j < len(now) && !taken[j] }
	wholes := map[string][]int{}
	for j := range now {
		if open(j) {
			wholes[bare(now[j])] = append(wholes[bare(now[j])], j)
		}
		if open(j) && open(j+1) && !blank(now[j]) && !blank(now[j+1]) {
			for _, whole := range joined(now[j], now[j+1]) {
				wholes[whole] = append(wholes[whole], j)
			}
		}
	}
	take := func(i int, whole string) {
		for _, j := range wholes[whole] {
			if !taken[j] && inOrder(pairs, i, j) {
				pairs[i], taken[j] = j, true
				return
			}
		}
	}
	for i := range was {
		if !free(i) {
			continue
		}
		take(i, bare(was[i]))
		if free(i) && free(i+1) && !blank(was[i]) && !blank(was[i+1]) {
			for _, whole := range joined(was[i], was[i+1]) {
				if free(i) {
					take(i, whole)
				}
			}
		}
	}
}

// joined is what two lines say as one, with a space between or without.
func joined(one, other string) [2]string {
	return [2]string{bare(one) + bare(other), bare(one) + " " + bare(other)}
}

func bare(line string) string { return strings.TrimSuffix(line, "\r") }

func blank(line string) bool { return strings.TrimFunc(line, isSpace) == "" }

// commonLines pairs the lines of a longest run a and b have in common,
// in order, a carriage return at the end of a line aside.
func commonLines(a, b []string) []int {
	a, b = bareLines(a), bareLines(b)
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

func bareLines(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = bare(l)
	}
	return out
}

// marker is what a line of markdown opens with that is not its words.
var marker = regexp.MustCompile(`^(#{1,3}|[-*]( \[[ x]\])?|\d+[.)]|>)[\s\v\p{Z}\x{feff}]`)

// isSpace is what the editor's language calls a space.
func isSpace(r rune) bool {
	return r == '\ufeff' || r != '\u0085' && unicode.IsSpace(r)
}

// shared is how many characters two lines both begin and end with.
func shared(a, b []uint16) int {
	least := min(len(a), len(b))
	head := 0
	for head < least && a[head] == b[head] {
		head++
	}
	tail := 0
	for tail < least-head && a[len(a)-1-tail] == b[len(b)-1-tail] {
		tail++
	}
	return head + tail
}
