package slackapp

import (
	"cmp"
	"encoding/json"
	"strings"

	"github.com/garamsh/garam/lib/grn"
)

// Event is a message as Slack tells of it, by the fields garam reads. A
// field it leaves out is empty.
type Event struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
	Channel string `json:"channel"`
	// Team is the workspace of who wrote, and User is who.
	Team string `json:"team"`
	User string `json:"user"`
	Text string `json:"text"`
	// TS is the message's time, which is its name in its channel, and
	// ThreadTS its thread's first message's.
	TS       string `json:"ts"`
	ThreadTS string `json:"thread_ts"`
	// Edited is who changed the words, and when.
	Edited *Edit  `json:"edited"`
	BotID  string `json:"bot_id"`
	AppID  string `json:"app_id"`
	// DeletedTS is the message a deletion is of, Message what a change left
	// in the place of one, and Previous what was there.
	DeletedTS string `json:"deleted_ts"`
	Message   *Event `json:"message"`
	Previous  *Event `json:"previous_message"`
	// Attachments and Files are what Slack sends beside the text: a message
	// that was shared, a preview, a file.
	Attachments json.RawMessage `json:"attachments"`
	Files       json.RawMessage `json:"files"`
	// SharedOutside is whether the channel is shared with another company,
	// nil where Slack does not say. The event's envelope carries it.
	SharedOutside *bool `json:"-"`
}

// Edit is the last change of a message's words.
type Edit struct {
	TS string `json:"ts"`
}

// Rows is what garam's own rows say of an event's writer and workspace.
type Rows struct {
	// Team is the workspace the event is for, and BotUser the app's own
	// user there.
	Team, BotUser string
	// Member is the active member whose own account the writer is, zero
	// where it is nobody's.
	Member grn.GRN
}

// Sort is what a message is to garam.
type Sort int

// The sorts of a message (ADR-0478 decision 6).
const (
	// Nothing is a message garam has no use for.
	Nothing Sort = iota
	// MemberCall is a call of a linked member.
	MemberCall
	// OtherCall is a call of somebody else.
	OtherCall
	// MemberWords and OtherWords are an answer in a thread that calls
	// nobody, of a linked member and of somebody else.
	MemberWords
	OtherWords
	// Deletion is that what was written is gone: deleted, or changed into
	// other words, which call nobody.
	Deletion
)

// tombstone is the subtype of what stands in the place of a deleted message
// that was answered.
const tombstone = "tombstone"

// says reports whether e is was with nobody's hand on its words: Slack tells
// of a preview it put under a message, and of an answer to it, as of a
// change (ADR-0478 §Errata).
func (e Event) says(was *Event) bool {
	return was != nil && e.Subtype != tombstone && was.Subtype != tombstone && e.Text == was.Text && e.editedAt() == was.editedAt()
}

// editedAt is when the words were changed last, empty where they never were.
func (e Event) editedAt() string {
	if e.Edited == nil {
		return ""
	}
	return e.Edited.TS
}

// thread is the time of the first message of the thread of e, which e is
// itself where nobody answered anything.
func (e Event) thread() string { return cmp.Or(e.ThreadTS, e.TS) }

// leavesOut is whether Slack sent more with e than what was typed.
func (e Event) leavesOut() bool { return some(e.Attachments) || some(e.Files) }

// some is whether list, as JSON writes one, has something in it.
func some(list json.RawMessage) bool {
	var in []json.RawMessage
	return json.Unmarshal(list, &in) == nil && len(in) > 0
}

// written are the subtypes of a message somebody wrote. Every other one is
// a notice of the channel or of an app.
var written = map[string]bool{"": true, "file_share": true, "thread_broadcast": true}

// sortMessage says what the message of e is, and for a Deletion the time of
// the message that is gone. What e leaves out never makes it a member's
// call.
func sortMessage(e Event, r Rows) (Sort, string) {
	switch {
	case e.Subtype == "message_deleted":
		return gone(e.DeletedTS)
	case e.Subtype == "message_changed":
		if e.Message == nil || e.Message.says(e.Previous) {
			return Nothing, ""
		}
		return gone(e.Message.TS)
	case e.Edited != nil:
		return gone(e.TS)
	case !written[e.Subtype] || e.BotID != "" || e.AppID != "" || e.User == "" || e.User == r.BotUser:
		return Nothing, ""
	}
	// What Slack does not say of the channel, or of who wrote, makes them
	// somebody else.
	member := e.SharedOutside != nil && !*e.SharedOutside && e.Channel != "" && e.TS != "" &&
		r.Team != "" && e.Team == r.Team && r.Member != (grn.GRN{})
	calls := mentions(e.Text, r.BotUser)
	switch {
	case !calls && (e.ThreadTS == "" || e.ThreadTS == e.TS):
		return Nothing, ""
	case calls && member:
		return MemberCall, ""
	case calls:
		return OtherCall, ""
	case member:
		return MemberWords, ""
	}
	return OtherWords, ""
}

// gone is the deletion of the message of that time.
func gone(ts string) (Sort, string) {
	if ts == "" {
		return Nothing, ""
	}
	return Deletion, ts
}

// mentions reports whether text mentions user, as Slack writes it.
func mentions(text, user string) bool {
	return user != "" && (strings.Contains(text, "<@"+user+">") || strings.Contains(text, "<@"+user+"|"))
}
