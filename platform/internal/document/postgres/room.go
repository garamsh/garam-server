package postgres

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/grn"
)

var _ document.RoomStore = (*Store)(nil)

// joinableMax is the most members and bots a room offers to add.
const joinableMax = 500

// room locks the chat room id of the organization, in q's transaction.
func room(ctx context.Context, q *queries, org grn.GRN, id string) (document.Node, pgtype.UUID, error) {
	n, err := lock(ctx, q, org, id, "")
	if err != nil {
		return document.Node{}, pgtype.UUID{}, err
	}
	if n.Kind != document.NodeChatRoom {
		return document.Node{}, pgtype.UUID{}, document.ErrNotRoom
	}
	pid, _ := nodeID(n.ID)
	return n, pid, nil
}

// open locks a room that is written to: one in the trash is not.
func open(ctx context.Context, q *queries, org grn.GRN, id string) (document.Node, pgtype.UUID, error) {
	n, pid, err := room(ctx, q, org, id)
	if err == nil && n.TrashedAt != nil {
		err = document.ErrReserved
	}
	return n, pid, err
}

func meetingFrom(ctx context.Context, q *queries, org grn.GRN, r db.ListMeetingsRow) (document.Meeting, error) {
	title, err := q.nodeTitle(ctx, org, r.PageID, r.KeyVersion, r.Title, r.TitleSealed)
	if err != nil {
		return document.Meeting{}, err
	}
	m := document.Meeting{
		ID: uuidString(r.ID), Room: uuidString(r.RoomID), Page: uuidString(r.PageID), Title: title,
		NoteTaker: r.NoteTaker, StartedBy: r.StartedBy, StartedAt: r.StartedAt.Time,
	}
	if r.EndedAt.Valid {
		at := r.EndedAt.Time
		m.EndedAt = &at
	}
	return m, nil
}

// readRoom reads who is in the room pid and its meetings.
func readRoom(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID) (document.Room, error) {
	members, err := q.ListRoomMembers(ctx, pid)
	if err != nil {
		return document.Room{}, pgxerr.Classify(err, "read the room's members", nil, nil)
	}
	out := document.Room{
		Members: make([]document.RoomMember, 0, len(members)), Meetings: []document.Meeting{},
		Joinable: []document.RoomMember{},
	}
	for _, m := range members {
		look, err := botlook.FromColumn(m.Look)
		if err != nil {
			return document.Room{}, err
		}
		out.Members = append(out.Members, document.RoomMember{ID: m.ID, Name: m.Name, Bot: m.Bot, Look: look})
	}
	meetings, err := q.ListMeetings(ctx, db.ListMeetingsParams{RoomID: pid, Max: document.RoomMeetings})
	if err != nil {
		return document.Room{}, pgxerr.Classify(err, "read the room's meetings", nil, nil)
	}
	for _, r := range meetings {
		m, err := meetingFrom(ctx, q, org, r)
		if err != nil {
			return document.Room{}, err
		}
		if m.EndedAt == nil {
			live := m
			out.Live = &live
		}
		out.Meetings = append(out.Meetings, m)
	}
	joinable, err := q.JoinableParticipants(ctx, db.JoinableParticipantsParams{OrgGrn: org.String(), Max: joinableMax})
	if err != nil {
		return document.Room{}, pgxerr.Classify(err, "read who may join the room", nil, nil)
	}
	for _, j := range joinable {
		look, err := botlook.FromColumn(j.Look)
		if err != nil {
			return document.Room{}, err
		}
		out.Joinable = append(out.Joinable, document.RoomMember{ID: j.ID, Name: j.Name, Bot: j.Bot, Look: look})
	}
	return out, nil
}

// participants refuses an ID that is no member or active registered bot
// of the organization.
func participants(ctx context.Context, q *queries, org grn.GRN, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	found, err := q.RoomParticipants(ctx, db.RoomParticipantsParams{OrgGrn: org.String(), Ids: ids})
	if err != nil {
		return pgxerr.Classify(err, "read the organization's participants", nil, nil)
	}
	if len(found) != len(ids) {
		return document.ErrRoomMember
	}
	return nil
}

// join adds member to the room pid, within the room's limit.
func join(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID, member string) error {
	in, err := q.InRoom(ctx, db.InRoomParams{RoomID: pid, MemberGrn: member, OrgGrn: org.String()})
	if err != nil {
		return pgxerr.Classify(err, "read the room's members", nil, nil)
	}
	if in {
		return nil
	}
	count, err := q.CountRoomMembers(ctx, pid)
	if err != nil {
		return pgxerr.Classify(err, "count the room's members", nil, nil)
	}
	if count >= document.MaxRoomMembers {
		return document.ErrRoomMembers
	}
	return pgxerr.Classify(q.AddRoomMember(ctx, db.AddRoomMemberParams{RoomID: pid, MemberGrn: member}), "add to the room", nil, nil)
}

// Room implements document.RoomStore.
func (s *Store) Room(ctx context.Context, org grn.GRN, id string) (document.Room, error) {
	var out document.Room
	err := s.tx(ctx, org, "read room", func(q *queries) error {
		_, pid, err := room(ctx, q, org, id)
		if err != nil {
			return err
		}
		out, err = readRoom(ctx, q, org, pid)
		return err
	})
	return out, err
}

// SetRoomMembers implements document.RoomStore.
func (s *Store) SetRoomMembers(ctx context.Context, org grn.GRN, id string, members []string) (document.Room, error) {
	var out document.Room
	err := s.tx(ctx, org, "set room members", func(q *queries) error {
		_, pid, err := open(ctx, q, org, id)
		if err != nil {
			return err
		}
		if err := participants(ctx, q, org, members); err != nil {
			return err
		}
		if err := q.KeepRoomMembers(ctx, db.KeepRoomMembersParams{RoomID: pid, Keep: members}); err != nil {
			return pgxerr.Classify(err, "set room members", nil, nil)
		}
		for _, m := range members {
			if err := q.AddRoomMember(ctx, db.AddRoomMemberParams{RoomID: pid, MemberGrn: m}); err != nil {
				return pgxerr.Classify(err, "set room members", nil, nil)
			}
		}
		out, err = readRoom(ctx, q, org, pid)
		return err
	})
	return out, err
}

// InRoom implements document.RoomStore.
func (s *Store) InRoom(ctx context.Context, org grn.GRN, id, member string) (bool, error) {
	pid, err := nodeID(id)
	if err != nil {
		return false, err
	}
	in, err := s.reads().InRoom(ctx, db.InRoomParams{OrgGrn: org.String(), RoomID: pid, MemberGrn: member})
	return in, pgxerr.Classify(err, "read the room's members", nil, nil)
}

// RoomMessages implements document.RoomStore.
func (s *Store) RoomMessages(ctx context.Context, org grn.GRN, id string, p listfilter.Page) (document.RoomMessagePage, error) {
	var cursor int64
	if !p.After.IsZero() {
		c, err := strconv.ParseInt(p.After.Key, 10, 64)
		if err != nil || c <= 0 {
			return document.RoomMessagePage{}, listfilter.ErrToken
		}
		cursor = c
	}
	var out document.RoomMessagePage
	err := s.tx(ctx, org, "read room", func(q *queries) error {
		_, pid, err := room(ctx, q, org, id)
		if err != nil {
			return err
		}
		rows, err := q.RoomMessages(ctx, db.RoomMessagesParams{RoomID: pid, Before: cursor, Max: int32(p.Filter().Limit)})
		if err != nil {
			return pgxerr.Classify(err, "read room", nil, nil)
		}
		rows, out.Next = listfilter.Cut(rows, p, func(r db.RoomMessagesRow) listfilter.Cursor {
			return listfilter.Cursor{Key: strconv.FormatInt(r.Seq.Int64, 10), ID: uuidString(r.ID)}
		})
		out.Messages = make([]document.RoomMessage, len(rows))
		for i, r := range rows {
			if out.Messages[len(rows)-1-i], err = q.openRoomMessage(ctx, org, pid, r); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// PostRoomMessage implements document.RoomStore.
func (s *Store) PostRoomMessage(ctx context.Context, org grn.GRN, id, sender, body string, joining bool) (document.RoomMessage, error) {
	var out document.RoomMessage
	err := s.tx(ctx, org, "post in room", func(q *queries) error {
		_, pid, err := open(ctx, q, org, id)
		if err != nil {
			return err
		}
		if joining {
			if err := join(ctx, q, org, pid, sender); err != nil {
				return err
			}
		}
		if err := fits(ctx, q, org, int64(len(body)+seal.Overhead)); err != nil {
			return err
		}
		row, err := q.insertRoomMessage(ctx, org, pid, sender, body)
		if err != nil {
			return err
		}
		out = document.RoomMessage{ID: uuidString(row.ID), Sender: sender, Body: body, SentAt: row.SentAt.Time}
		return nil
	})
	return out, err
}

// StartMeeting implements document.RoomStore. The meeting page is made
// under the room's parent unless the draft names another, and a meeting
// already on in the room refuses a second.
func (s *Store) StartMeeting(ctx context.Context, org grn.GRN, editor, id string, d document.MeetingDraft) (document.Meeting, error) {
	var out document.Meeting
	err := s.tx(ctx, org, "start meeting", func(q *queries) error {
		if d.Parent != nil {
			if err := holdReach(ctx, q, org, *d.Parent, d.Page.Given); err != nil {
				return err
			}
		}
		r, pid, err := open(ctx, q, org, id)
		if err != nil {
			return err
		}
		page := d.Page
		page.Parent = r.Parent
		if d.Parent != nil {
			page.Parent = *d.Parent
		}
		page.Kind = document.NodePage
		taker := pgtype.Text{}
		if d.NoteTaker != "" {
			if err := participants(ctx, q, org, []string{d.NoteTaker}); err != nil {
				return err
			}
			if err := join(ctx, q, org, pid, d.NoteTaker); err != nil {
				return err
			}
			taker = pgtype.Text{String: d.NoteTaker, Valid: true}
		}
		if err := join(ctx, q, org, pid, editor); err != nil {
			return err
		}
		made, err := s.create(ctx, q, org, editor, page, "", nil)
		if err != nil {
			return err
		}
		mid, _ := nodeID(made.ID)
		row, err := q.InsertMeeting(ctx, db.InsertMeetingParams{RoomID: pid, PageID: mid, NoteTaker: taker, StartedBy: editor})
		if err != nil {
			return pgxerr.Classify(err, "start meeting", nil, document.ErrMeetingLive)
		}
		out = document.Meeting{
			ID: uuidString(row.ID), Room: r.ID, Page: made.ID, Title: made.Title,
			NoteTaker: d.NoteTaker, StartedBy: editor, StartedAt: row.StartedAt.Time,
		}
		return nil
	})
	return out, err
}

// meeting locks a meeting of the room pid.
func meeting(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID, id string) (document.Meeting, error) {
	mid, err := nodeID(id)
	if err != nil {
		return document.Meeting{}, document.ErrNoMeeting
	}
	row, err := q.LockMeeting(ctx, db.LockMeetingParams{RoomID: pid, ID: mid})
	if err != nil {
		return document.Meeting{}, pgxerr.Classify(err, "read meeting", document.ErrNoMeeting, nil)
	}
	return meetingFrom(ctx, q, org, db.ListMeetingsRow(row))
}

// Meeting implements document.RoomStore.
func (s *Store) Meeting(ctx context.Context, org grn.GRN, roomID, meetingID string) (document.Meeting, error) {
	var out document.Meeting
	err := s.tx(ctx, org, "read meeting", func(q *queries) error {
		_, pid, err := room(ctx, q, org, roomID)
		if err != nil {
			return err
		}
		out, err = meeting(ctx, q, org, pid, meetingID)
		return err
	})
	return out, err
}

// EndMeeting implements document.RoomStore.
func (s *Store) EndMeeting(ctx context.Context, org grn.GRN, roomID, meetingID string) (document.Meeting, error) {
	var out document.Meeting
	err := s.tx(ctx, org, "end meeting", func(q *queries) error {
		_, pid, err := room(ctx, q, org, roomID)
		if err != nil {
			return err
		}
		if out, err = meeting(ctx, q, org, pid, meetingID); err != nil {
			return err
		}
		if out.EndedAt != nil {
			return document.ErrMeetingEnded
		}
		mid, _ := nodeID(out.ID)
		at, err := q.EndMeeting(ctx, mid)
		if err != nil {
			return pgxerr.Classify(err, "end meeting", document.ErrNoMeeting, nil)
		}
		ended := at.Time
		out.EndedAt = &ended
		return nil
	})
	return out, err
}

// AddActionItem implements document.RoomStore. The to-do is made under
// the meeting page's parent unless the item names another, and the
// page's body gains the line that links it, as a version of the page.
func (s *Store) AddActionItem(ctx context.Context, org grn.GRN, editor, roomID, meetingID string, a document.ActionItem) (document.Node, error) {
	var out document.Node
	err := s.tx(ctx, org, "add action item", func(q *queries) error {
		if err := q.oldTaskWrite(ctx); err != nil {
			return err
		}
		if a.Parent != nil {
			if err := holdReach(ctx, q, org, *a.Parent, a.Todo.Given); err != nil {
				return err
			}
		}
		_, pid, err := room(ctx, q, org, roomID)
		if err != nil {
			return err
		}
		m, err := meeting(ctx, q, org, pid, meetingID)
		if err != nil {
			return err
		}
		page, err := lock(ctx, q, org, m.Page, "")
		if err != nil {
			return err
		}
		todo := a.Todo
		todo.Parent = page.Parent
		if a.Parent != nil {
			todo.Parent = *a.Parent
		}
		todo.Kind = document.NodePage
		if out, err = s.create(ctx, q, org, editor, todo, "", nil); err != nil {
			return err
		}
		body := document.AppendLine(page.Body, document.ActionItemLine(out))
		_, err = s.changeHeld(ctx, q, org, editor, page, document.NodeChange{Body: &body})
		return err
	})
	return out, err
}
