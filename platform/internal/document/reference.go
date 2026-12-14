package document

import (
	"regexp"
	"slices"
	"strings"
	"time"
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

// Links answers the identifiers of the nodes a body links.
func Links(body string) []string { return references(body, nodeScheme) }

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

// Named answers the text a node's properties hold, one value or a
// list's each: a person field's people among them.
func Named(p Properties) []string {
	out := []string{}
	add := func(v any) {
		if s, ok := v.(string); ok && s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	for _, v := range p {
		if list, ok := v.([]any); ok {
			for _, each := range list {
				add(each)
			}
			continue
		}
		add(v)
	}
	slices.Sort(out)
	return out
}

// WakeReason is why a change to a node calls on someone.
type WakeReason string

// The reasons a node wakes a bot.
const (
	// WakeMentioned is a body that mentions them where it did not.
	WakeMentioned WakeReason = "mentioned"
	// WakeAssigned is a to-do or a meeting whose properties name them
	// where they did not.
	WakeAssigned WakeReason = "assigned"
	// WakeStarts is a meeting whose time came.
	WakeStarts WakeReason = "starts"
)

// Wake is one who a node calls on, and why. Who is whatever the
// node names; the caller wakes those of them that are bots.
type Wake struct {
	Who    string
	Reason WakeReason
}

// Wakes answers who a node written as after calls on that it did not
// as before, nil for a new node: whom its body newly mentions, and,
// for a to-do or a meeting, whom its properties newly name. Nobody is
// called on twice, and the editor never.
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
	if after.Type == NodeTodo || after.Type == NodeSchedule {
		had := CalledOn(was)
		for _, who := range CalledOn(after) {
			if !slices.Contains(had, who) {
				add(who, WakeAssigned)
			}
		}
	}
	return out
}

// CalledOn answers whom a schedule or a to-do calls on: what its
// properties name, a schedule's attendees and a to-do's assignee
// (ADR-0294), each once and sorted.
func CalledOn(n Node) []string {
	out := Named(n.Properties)
	add := func(who string) {
		if who != "" && !slices.Contains(out, who) {
			out = append(out, who)
		}
	}
	if n.Schedule != nil {
		for _, who := range n.Schedule.Attendees {
			add(who)
		}
	}
	if n.Todo != nil {
		add(n.Todo.Assignee)
	}
	slices.Sort(out)
	return out
}

// Starts answers when a meeting begins: its schedule's start where it
// keeps one (ADR-0294), otherwise the earliest of its properties that
// holds a time of day (a date alone is none), and false for a node that
// is no meeting or holds none.
func Starts(n Node) (time.Time, bool) {
	if n.Type != NodeSchedule {
		return time.Time{}, false
	}
	if n.Schedule != nil && !n.Schedule.Start.IsZero() {
		return n.Schedule.Start, true
	}
	var first time.Time
	for _, v := range Named(n.Properties) {
		at, err := time.Parse(time.RFC3339, v)
		if err == nil && (first.IsZero() || at.Before(first)) {
			first = at
		}
	}
	return first, !first.IsZero()
}
