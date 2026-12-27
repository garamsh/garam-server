package document

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// A chat room is a node of type chat_room where the organization's
// people and bots talk together (ADR-0293). It is not the app's Chat
// with one's own bots, nor the Inbox: what is said in it is kept with
// the room, and a meeting starts in it. A meeting's notes are the body
// of its meeting page, a page node made when it starts, and its action
// items are to-do nodes linked from those notes.

// The limits of a room.
const (
	// MaxRoomMembers is the most people and bots a room holds.
	MaxRoomMembers = 50
	// MaxRoomMessageBytes is the longest thing said in a room, an
	// organization chat message's limit (ADR-0274).
	MaxRoomMessageBytes = 32 << 10
	// RoomMessagesPerPage bounds how many messages one page of a room
	// holds.
	RoomMessagesPerPage = 50
	// RoomMeetings is how many of a room's latest meetings a read of
	// the room lists.
	RoomMeetings = 20
)

// Sentinel errors of a room.
var (
	ErrNotRoom      = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.not_room", "only a chat room holds messages and meetings", nil)
	ErrRoomMessage  = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.room_message", "a message is 1 byte to 32 KiB of text without control characters", nil)
	ErrRoomMember   = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.room_member", "a room holds members and active bots of the organization", nil)
	ErrRoomMembers  = errorx.NewWithCode(errorx.KindResourceExhausted, "cowork.room_members", fmt.Sprintf("a room holds at most %d people and bots", MaxRoomMembers), map[string]string{"max": strconv.Itoa(MaxRoomMembers)})
	ErrNotInRoom    = errorx.NewWithCode(errorx.KindNotFound, "cowork.not_in_room", "the bot is not in this room", nil)
	ErrMeetingLive  = errorx.NewWithCode(errorx.KindAlreadyExists, "cowork.meeting_live", "a meeting is already on in this room", nil)
	ErrMeetingEnded = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.meeting_ended", "the meeting has ended", nil)
	ErrNoMeeting    = errorx.NewWithCode(errorx.KindNotFound, "cowork.unknown_meeting", "no such meeting in this room", nil)
)

// RoomMember is one person or bot in a room. Name is their nickname or
// the bot's name, empty where neither is kept any more.
type RoomMember struct {
	ID   string
	Name string
	Bot  bool
	// Look is how a bot's owner draws it, zero for none.
	Look botlook.Look
}

// RoomMessage is one thing said in a room.
type RoomMessage struct {
	ID     string
	Sender string
	Body   string
	SentAt time.Time
}

// RoomMessagePage is one page of a room, oldest first. Next is the
// token of the page of older messages, nil when there is none.
type RoomMessagePage struct {
	Messages []RoomMessage
	Next     *string
}

// Meeting is a meeting held in a room. Page is the meeting page whose
// body is the notes and Title its title.
type Meeting struct {
	ID        string
	Room      string
	Page      string
	Title     string
	NoteTaker string
	StartedBy string
	StartedAt time.Time
	EndedAt   *time.Time
}

// Room is a room as it stands: who is in it, the meeting on now, and
// its latest meetings. Joinable is who may be added: the members and
// the active bots of the organization.
type Room struct {
	Members  []RoomMember
	Live     *Meeting
	Meetings []Meeting
	Joinable []RoomMember
}

// MeetingDraft is a meeting to start. Page is the meeting page made for
// it, by the rules of a node draft; it goes under the room's own parent
// where Parent is nil. NoteTaker, where set, is asked to take the notes
// and joins the room.
type MeetingDraft struct {
	Page      NodeDraft
	Parent    *string
	NoteTaker string
}

// ActionItem is a to-do a meeting decided: a page made by the rules of
// a node draft, assigned through its properties, under the meeting
// page's parent where Parent is nil, and linked from the meeting's
// notes.
type ActionItem struct {
	Todo   NodeDraft
	Parent *string
}

// RoomStore keeps the organizations' chat rooms. Every method is scoped
// to one organization, and a room of another answers as unknown.
type RoomStore interface {
	// Room answers who is in a room and its meetings.
	Room(ctx context.Context, org grn.GRN, id string) (Room, error)
	// SetRoomMembers makes members who is in a room.
	SetRoomMembers(ctx context.Context, org grn.GRN, id string, members []string) (Room, error)
	// InRoom answers whether member is in a room.
	InRoom(ctx context.Context, org grn.GRN, id, member string) (bool, error)
	// RoomMessages answers a page of a room, the latest, or the one
	// older than the page p's cursor names.
	RoomMessages(ctx context.Context, org grn.GRN, id string, p listfilter.Page) (RoomMessagePage, error)
	// PostRoomMessage keeps what sender said in a room; join adds the
	// sender to the room where they are not in it.
	PostRoomMessage(ctx context.Context, org grn.GRN, id, sender, body string, join bool) (RoomMessage, error)
	// StartMeeting makes the meeting page and starts a meeting in the
	// room.
	StartMeeting(ctx context.Context, org grn.GRN, editor, id string, d MeetingDraft) (Meeting, error)
	// Meeting answers one meeting of a room by its ID, however many
	// meetings the room has held since.
	Meeting(ctx context.Context, org grn.GRN, room, meeting string) (Meeting, error)
	// EndMeeting ends a meeting on in the room.
	EndMeeting(ctx context.Context, org grn.GRN, room, meeting string) (Meeting, error)
	// AddActionItem makes a to-do of a meeting and links it from the
	// end of the meeting page's body, as a version of the page.
	AddActionItem(ctx context.Context, org grn.GRN, editor, room, meeting string, a ActionItem) (Node, error)
}

// RoomMessageBody checks what is said in a room.
func RoomMessageBody(s string) (string, error) {
	if !utf8.ValidString(s) || strings.ContainsFunc(s, func(r rune) bool {
		return r < 0x20 && r != '\n' && r != '\t' && r != '\r' || r == 0x7f
	}) || strings.TrimSpace(s) == "" || len(s) > MaxRoomMessageBytes {
		return "", ErrRoomMessage
	}
	return s, nil
}

// RoomMemberIDs checks who is to be in a room: each once, at most
// MaxRoomMembers, each a GRN; the store checks each is a member or an
// active registered bot of the organization.
func RoomMemberIDs(ids []string) ([]string, error) {
	out := make([]string, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		if _, err := grn.Parse(id); err != nil {
			return nil, ErrRoomMember
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if len(out) > MaxRoomMembers {
		return nil, ErrRoomMembers
	}
	return out, nil
}

// ActionItemLine is the line that links the to-do todo from a
// meeting's notes (ADR-0298).
func ActionItemLine(todo Node) string {
	return "- [ ] " + LinkTo(todo.Title, todo.ID)
}

// AppendLine adds line at the end of body, on a line of its own.
func AppendLine(body, line string) string {
	if body != "" && !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	return body + line + "\n"
}
