package slackapp

import (
	"strings"

	"github.com/garamsh/garam/lib/grn"
)

// Event is what Slack says happened, by the fields garam reads. A field it
// leaves out is empty.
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
	TS       string    `json:"ts"`
	ThreadTS string    `json:"thread_ts"`
	Edited   *struct{} `json:"edited"`
	BotID    string    `json:"bot_id"`
	AppID    string    `json:"app_id"`
	// DeletedTS is the message a deletion is of, and Message what a change
	// left in the place of one.
	DeletedTS string `json:"deleted_ts"`
	Message   *Event `json:"message"`
	// Tokens is whose tokens were revoked: people's, and the app's own
	// users'.
	Tokens struct {
		People []string `json:"oauth"`
		Bots   []string `json:"bot"`
	} `json:"tokens"`
	// SharedOutside is whether the channel is shared with another company,
	// nil where Slack does not say. The event's envelope carries it.
	SharedOutside *bool `json:"-"`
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
	// Deletion is that what was written is gone: deleted, or changed into
	// other words, which call nobody.
	Deletion
)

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
		if e.Message == nil {
			return Nothing, ""
		}
		return gone(e.Message.TS)
	case e.Edited != nil:
		return gone(e.TS)
	case !written[e.Subtype] || e.BotID != "" || e.AppID != "" || e.User == "" || e.User == r.BotUser:
		return Nothing, ""
	case !mentions(e.Text, r.BotUser):
		return Nothing, ""
	case e.SharedOutside == nil || *e.SharedOutside:
		return OtherCall, ""
	case e.Channel == "" || e.TS == "" || r.Team == "" || e.Team != r.Team || r.Member == (grn.GRN{}):
		return OtherCall, ""
	}
	return MemberCall, ""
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
