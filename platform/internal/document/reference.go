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

// NodeLinks answers the identifiers of the pages a body names by a page
// link alone, the first named first: a task's line is one.
func NodeLinks(body string) []string { return references(body, nodeScheme) }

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

// newly answers those of now that are not in was, without editor.
func newly(was, now []string, editor string) []string {
	var out []string
	for _, who := range now {
		if who != "" && who != editor && !slices.Contains(was, who) && !slices.Contains(out, who) {
			out = append(out, who)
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
// a page that is no meeting. A task is none, whatever its `when`, so it
// wakes no bot (garam ADR-0377 decision 12).
func Starts(n Node) (time.Time, bool) {
	when := n.Built()[cowork.PropertyWhen]
	if TaskOf(n).Is() || when.Empty() || when.Date().Day {
		return time.Time{}, false
	}
	return when.Date().Start, true
}
