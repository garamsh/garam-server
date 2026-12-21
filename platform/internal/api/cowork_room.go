package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
)

// A chat room of an organization's Cowork (ADR-0293): its people and
// bots, what they say, and the meetings held in it. A member reads it
// with the document permissions and writes in it with chat.post; a
// registered bot reads and writes only a room it was added to, with
// its own credential.

func roomMembersToAPI(ms []document.RoomMember) []apigen.CoworkRoomMember {
	out := make([]apigen.CoworkRoomMember, 0, len(ms))
	for _, m := range ms {
		out = append(out, apigen.CoworkRoomMember{Id: m.ID, Name: m.Name, Bot: m.Bot})
	}
	return out
}

func meetingToAPI(m document.Meeting) apigen.CoworkMeeting {
	out := apigen.CoworkMeeting{
		Id: m.ID, Room: m.Room, Page: m.Page, PagePath: m.PagePath, Name: m.Name, StartedBy: m.StartedBy,
		StartedAt: m.StartedAt, EndedAt: m.EndedAt,
	}
	if m.NoteTaker != "" {
		taker := m.NoteTaker
		out.NoteTaker = &taker
	}
	return out
}

func roomToAPI(r document.Room) apigen.CoworkRoom {
	out := apigen.CoworkRoom{
		Members: roomMembersToAPI(r.Members), Joinable: roomMembersToAPI(r.Joinable),
		Meetings: make([]apigen.CoworkMeeting, 0, len(r.Meetings)),
	}
	for _, m := range r.Meetings {
		out.Meetings = append(out.Meetings, meetingToAPI(m))
	}
	if r.Live != nil {
		live := meetingToAPI(*r.Live)
		out.Live = &live
	}
	return out
}

func roomMessagesToAPI(p document.RoomMessagePage) apigen.CoworkRoomMessageList {
	out := apigen.CoworkRoomMessageList{Messages: make([]apigen.CoworkRoomMessage, 0, len(p.Messages)), NextPageToken: p.Next}
	for _, m := range p.Messages {
		out.Messages = append(out.Messages, roomMessageToAPI(m))
	}
	return out
}

func roomMessageToAPI(m document.RoomMessage) apigen.CoworkRoomMessage {
	return apigen.CoworkRoomMessage{Id: m.ID, Sender: m.Sender, Body: m.Body, SentAt: m.SentAt}
}

// draftOf reads a node draft of a meeting page or an action item.
func draftOf(name string, body *string, props *apigen.CoworkProperties) document.NodeDraft {
	d := document.NodeDraft{Name: name, Body: body}
	if props != nil {
		d.Properties = document.Properties(*props)
	}
	return d
}

// GetCoworkRoom answers who is in a room and its meetings.
func (s *Server) GetCoworkRoom(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	room, err := s.cowork.Room(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, roomToAPI(room))
}

// SetCoworkRoomMembers sets who is in a room.
func (s *Server) SetCoworkRoomMembers(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkRoomMembers
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	members, err := document.RoomMemberIDs(body.Members)
	if err != nil {
		writeError(w, err)
		return
	}
	room, err := s.cowork.SetRoomMembers(r.Context(), c.org, id, members)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, roomToAPI(room))
}

// ListCoworkRoomMessages reads a room.
func (s *Server) ListCoworkRoomMessages(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID, params apigen.ListCoworkRoomMessagesParams) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, document.RoomMessagesPerPage)
	if err != nil {
		writeError(w, err)
		return
	}
	page, err := s.cowork.RoomMessages(r.Context(), c.org, id, p)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, roomMessagesToAPI(page))
}

// PostCoworkRoomMessage says something in a room as the member, who
// joins it.
func (s *Server) PostCoworkRoomMessage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCall(r, orgSlug, org.ActionChatPost)
	if err != nil {
		writeError(w, err)
		return
	}
	s.postRoomMessage(w, r, chatSelf{org: c.org, me: c.user.GRN.String()}, id, true)
}

func (s *Server) postRoomMessage(w http.ResponseWriter, r *http.Request, who chatSelf, id string, join bool) {
	var body apigen.CoworkRoomMessageDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	text, err := document.RoomMessageBody(body.Body)
	if err != nil {
		writeError(w, err)
		return
	}
	m, err := s.cowork.PostRoomMessage(r.Context(), who.org, id, who.me, text, join)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, roomMessageToAPI(m))
}

// botRoom is the call of a registered bot in a room it was added to: a
// room it is not in answers as one that does not exist.
func (s *Server) botRoom(r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, id string) (chatSelf, error) {
	if s.cowork == nil {
		return chatSelf{}, errorx.New(errorx.KindUnavailable, "Cowork is not configured")
	}
	held, err := s.botCall(r, orgSlug, bot, message.ActionSend)
	if err != nil {
		return chatSelf{}, err
	}
	who := chatSelf{org: orgGRN(orgSlug), me: held.String()}
	in, err := s.cowork.InRoom(r.Context(), who.org, id, who.me)
	if err != nil {
		return chatSelf{}, err
	}
	if !in {
		return chatSelf{}, document.ErrNotInRoom
	}
	return who, nil
}

// ListBotCoworkRoomMessages reads a room as the bot that presents its
// credential.
func (s *Server) ListBotCoworkRoomMessages(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, id apigen.CoworkNodeID, params apigen.ListBotCoworkRoomMessagesParams) {
	who, err := s.botRoom(r, orgSlug, bot, id)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, document.RoomMessagesPerPage)
	if err != nil {
		writeError(w, err)
		return
	}
	page, err := s.cowork.RoomMessages(r.Context(), who.org, id, p)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, roomMessagesToAPI(page))
}

// PostBotCoworkRoomMessage says something in a room as the bot that
// presents its credential.
func (s *Server) PostBotCoworkRoomMessage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, id apigen.CoworkNodeID) {
	who, err := s.botRoom(r, orgSlug, bot, id)
	if err != nil {
		writeError(w, err)
		return
	}
	s.postRoomMessage(w, r, who, id, false)
}

// StartCoworkMeeting starts a meeting in a room.
func (s *Server) StartCoworkMeeting(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkMeetingDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	d := document.MeetingDraft{Page: draftOf(body.Name, body.Body, body.Properties), Parent: body.Parent}
	if body.NoteTaker != nil {
		d.NoteTaker = *body.NoteTaker
	}
	m, err := s.cowork.StartMeeting(r.Context(), c.org, c.user.GRN.String(), id, d)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, meetingToAPI(m))
}

// EndCoworkMeeting ends a meeting of a room.
func (s *Server) EndCoworkMeeting(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID, meeting apigen.CoworkMeetingID) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	m, err := s.cowork.EndMeeting(r.Context(), c.org, id, meeting)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, meetingToAPI(m))
}

// AddCoworkMeetingTodo makes an action item of a meeting.
func (s *Server) AddCoworkMeetingTodo(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID, meeting apigen.CoworkMeetingID) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkActionItem
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	a := document.ActionItem{Todo: draftOf(body.Name, body.Body, body.Properties), Parent: body.Parent}
	n, err := s.cowork.AddActionItem(r.Context(), c.org, c.user.GRN.String(), id, meeting, a)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, nodeToAPI(n, true))
}
