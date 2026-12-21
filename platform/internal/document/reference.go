package document

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/garamsh/garam/lib/cowork"
)

// A body refers to a node and mentions a person or a bot as markdown
// links, so a bot reads them as text (ADR-0295, ADR-0298): `[name](node:<id>)`
// links the node <id>, and `[@name](person:<id>)` mentions <id>, a GRN.
// The editors' `#` and `@` chips are written so.

// The schemes of a reference's target.
const (
	nodeScheme   = "node"
	personScheme = "person"
)

// reference is a markdown link whose target is a node or a person.
var reference = regexp.MustCompile(`\[([^\]\n]*)\]\((node|person):([^)\s]+)\)`)

// references answers the targets a body links of scheme, in the order
// they first stand.
func references(body, scheme string) []string {
	out := []string{}
	for _, m := range reference.FindAllStringSubmatch(body, -1) {
		if m[2] == scheme && !slices.Contains(out, m[3]) {
			out = append(out, m[3])
		}
	}
	return out
}

// viewReference is a markdown link to a view of a page,
// `[title](view:<page>/<view>)`, which links the page too.
var viewReference = regexp.MustCompile(`\]\(view:([^/)\s]+)/[^)\s]*\)`)

// Links answers the identifiers of the pages a body links, by a page
// link or by a view link, in the order they first stand.
func Links(body string) []string {
	out := references(body, nodeScheme)
	for _, m := range viewReference.FindAllStringSubmatch(body, -1) {
		if !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

// Mentions answers the people and bots a body mentions.
func Mentions(body string) []string { return references(body, personScheme) }

// LinkTarget is what a link to the node id is written to, which a
// search for the node's backlinks looks for.
func LinkTarget(id string) string { return "(" + nodeScheme + ":" + id + ")" }

// linkText is a name as a link's text: what would end the text or the
// line is left out.
var linkText = strings.NewReplacer("[", "", "]", "", "\n", " ", "\r", "")

// LinkTo is the markdown that links the node id named name.
func LinkTo(name, id string) string { return "[" + linkText.Replace(name) + "]" + LinkTarget(id) }

// WakeReason is why a change to a page calls on someone.
type WakeReason string

// The reasons a page wakes a bot.
const (
	// WakeMentioned is a body that mentions them where it did not.
	WakeMentioned WakeReason = "mentioned"
	// WakeAssigned is a page whose built-in values name them where
	// they did not.
	WakeAssigned WakeReason = "assigned"
	// WakeStarts is a meeting whose time came.
	WakeStarts WakeReason = "starts"
)

// Wake is one who a page calls on, and why. Who is whatever the page
// names; the caller wakes those of them that are bots.
type Wake struct {
	Who    string
	Reason WakeReason
}

// Wakes answers who a page written as after calls on that it did not
// as before, nil for a new page: whom its body newly mentions and whom
// its built-in values newly name. Nobody is called on twice, and the
// editor never.
func Wakes(before *Node, after Node) []Wake {
	var was Node
	if before != nil {
		was = *before
	}
	out := []Wake{}
	seen := map[string]bool{after.Editor: true}
	add := func(who string, why WakeReason) {
		if !seen[who] {
			seen[who] = true
			out = append(out, Wake{Who: who, Reason: why})
		}
	}
	had := Mentions(was.Body)
	for _, who := range Mentions(after.Body) {
		if !slices.Contains(had, who) {
			add(who, WakeMentioned)
		}
	}
	hadCalled := CalledOn(was)
	for _, who := range CalledOn(after) {
		if !slices.Contains(hadCalled, who) {
			add(who, WakeAssigned)
		}
	}
	return out
}

// CalledOn answers whom a page calls on: its assignee and its
// attendees, each once and sorted (ADR-0294).
func CalledOn(n Node) []string {
	v := n.Built()
	out := []string{}
	add := func(who string) {
		if who != "" && !slices.Contains(out, who) {
			out = append(out, who)
		}
	}
	add(v[cowork.PropertyAssignee].String())
	for _, who := range v[cowork.PropertyAttendees].People() {
		add(who)
	}
	slices.Sort(out)
	return out
}

// Starts answers when a meeting begins: the start of its `when` value
// where that holds a time of day (a day alone is none), and false for
// a page that is no meeting.
func Starts(n Node) (time.Time, bool) {
	when := n.Built()[cowork.PropertyWhen]
	if when.Empty() || when.Date().Day {
		return time.Time{}, false
	}
	return when.Date().Start, true
}
