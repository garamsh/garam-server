package api

import (
	"net/http"
	"slices"
	"strings"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// A chat room of an organization's Cowork (ADR-0293): its people and
// bots, what they say, and the meetings held in it. A member reads it
// with the document permissions and writes in it with chat.post; a
// registered bot reads and writes only a room it was added to, with
// its own credential.

func roomMembersToAPI(ms []document.RoomMember) []apigen.CoworkRoomMember {
	out := make([]apigen.CoworkRoomMember, 0, len(ms))
	for _, m := range ms {
		out = append(out, apigen.CoworkRoomMember{Id: m.ID, Name: m.Name, Bot: m.Bot, Look: lookToAPI(m.Look)})
	}
	return out
}

// meetingToAPI shows a meeting; path is the titles from the top down
// to its page.
func meetingToAPI(m document.Meeting, path []string) apigen.CoworkMeeting {
	out := apigen.CoworkMeeting{
		Id: m.ID, Room: m.Room, Page: m.Page, PagePath: "/" + strings.Join(path, "/"), Name: m.Title, StartedBy: m.StartedBy,
		StartedAt: m.StartedAt, EndedAt: m.EndedAt,
	}
	if m.NoteTaker != "" {
		taker := m.NoteTaker
		out.NoteTaker = &taker
	}
	return out
}

// meetings shows the meetings whose page the caller may read, with the
// path of each one's page. One whose page they may not read is left out
// whole: that it was held, by whom and when is not theirs either
// (ADR-0373). A page that is gone leaves its path to its title.
func (s *Server) meetings(r *http.Request, c *caller, ms []document.Meeting) []apigen.CoworkMeeting {
	readable := map[string]bool{}
	if kept, err := visible(s, r, c, org.ActionDocumentRead, ms, func(m document.Meeting) grn.GRN { return docOf(c.org, m.Page) }); err == nil {
		for _, m := range kept {
			readable[m.Page] = true
		}
	}
	var pages []string
	for _, m := range ms {
		if readable[m.Page] {
			pages = append(pages, m.Page)
		}
	}
	paths := s.paths(r, c, pages)
	out := make([]apigen.CoworkMeeting, 0, len(ms))
	for _, m := range ms {
		if !readable[m.Page] {
			continue
		}
		path, ok := paths[m.Page]
		if !ok {
			path = []string{m.Title}
		}
		out = append(out, meetingToAPI(m, path))
	}
	return out
}

// writeMeeting answers one meeting, and that there is none where its page
// is no longer the caller's to read.
func (s *Server) writeMeeting(w http.ResponseWriter, r *http.Request, c *caller, status int, m document.Meeting) {
	shown := s.meetings(r, c, []document.Meeting{m})
	if len(shown) == 0 {
		writeError(w, document.ErrNoMeeting)
		return
	}
	writeJSON(w, status, shown[0])
}

func (s *Server) roomToAPI(r *http.Request, c *caller, room document.Room) apigen.CoworkRoom {
	out := apigen.CoworkRoom{
		Members: roomMembersToAPI(room.Members), Joinable: roomMembersToAPI(room.Joinable),
		Meetings: s.meetings(r, c, room.Meetings),
	}
	if room.Live != nil {
		if live := s.meetings(r, c, []document.Meeting{*room.Live}); len(live) == 1 {
			out.Live = &live[0]
		}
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

// propsDraft reads the properties a meeting page or an action item is
// made with.
func propsDraft(title *string, body *string, props *apigen.CoworkPropertyValues) (document.NodeDraft, error) {
	p, err := propertiesFromAPI(props)
	return document.NodeDraft{Title: chatQuery(title), Body: body, Properties: p}, err
}

// GetCoworkRoom answers who is in a room and its meetings.
func (s *Server) GetCoworkRoom(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentRead, id)
	if err != nil {
		writeError(w, err)
		return
	}
	room, err := s.cowork.Room(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.roomToAPI(r, c, room))
}

// SetCoworkRoomMembers sets who is in a room.
func (s *Server) SetCoworkRoomMembers(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentWrite, id)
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
	writeJSON(w, http.StatusOK, s.roomToAPI(r, c, room))
}

// ListCoworkRoomMessages reads a room.
func (s *Server) ListCoworkRoomMessages(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID, params apigen.ListCoworkRoomMessagesParams) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentRead, id)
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
	if err := s.mayOn(r, c, id, org.ActionDocumentComment); err != nil {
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
func (s *Server) botRoom(r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, id, action string) (chatSelf, error) {
	if s.cowork == nil {
		return chatSelf{}, errorx.New(errorx.KindUnavailable, "Cowork is not configured")
	}
	held, err := s.botActor(r, orgSlug, bot, message.ActionSend)
	if err != nil {
		return chatSelf{}, err
	}
	who := chatSelf{org: orgGRN(orgSlug), me: held.GRN.String()}
	if err := s.mayAsBot(r, who.org, held, id, action); err != nil {
		return chatSelf{}, err
	}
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
	who, err := s.botRoom(r, orgSlug, bot, id, org.ActionDocumentRead)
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
	if err == nil {
		page.Messages, err = asGiven(s, r, page.Messages, unkept)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, roomMessagesToAPI(page))
}

// PostBotCoworkRoomMessage says something in a room as the bot that
// presents its credential.
func (s *Server) PostBotCoworkRoomMessage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, id apigen.CoworkNodeID) {
	who, err := s.botRoom(r, orgSlug, bot, id, org.ActionDocumentComment)
	if err != nil {
		writeError(w, err)
		return
	}
	s.postRoomMessage(w, r, who, id, false)
}

// StartCoworkPageMeeting starts a meeting in a room.
func (s *Server) StartCoworkPageMeeting(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentWrite, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkPageMeetingDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	page, err := propsDraft(body.Title, body.Body, body.Properties)
	if err != nil {
		writeError(w, err)
		return
	}
	s.startMeeting(w, r, c, id, document.MeetingDraft{Page: page, Parent: body.Parent, NoteTaker: chatQuery(body.NoteTaker)})
}

// startMeeting starts a meeting whose page goes where the caller was
// asked about, and is shared with whoever its values give it to.
func (s *Server) startMeeting(w http.ResponseWriter, r *http.Request, c *caller, room string, d document.MeetingDraft) {
	under, err := s.mayStartMeeting(r, c, room, d.Parent)
	if err != nil {
		writeError(w, err)
		return
	}
	d.Parent = &under
	ctx, raised := s.recording(r.Context())
	var m document.Meeting
	if err := s.giving(r, c, under, assigneeIn(d.Page.Properties), func(given document.Given) (err error) {
		d.Page.Given = given
		m, err = s.cowork.StartMeeting(ctx, c.org, c.user.GRN.String(), room, d)
		return err
	}); err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitRaised(r.Context(), raised, c.org.String()); err != nil {
		writeError(w, err)
		return
	}
	s.writeMeeting(w, r, c, http.StatusCreated, m)
}

// EndCoworkMeeting ends a meeting of a room.
func (s *Server) EndCoworkMeeting(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID, meeting apigen.CoworkMeetingID) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentWrite, id)
	if err != nil {
		writeError(w, err)
		return
	}
	m, err := s.cowork.Meeting(r.Context(), c.org, id, meeting)
	if err == nil && len(s.meetings(r, c, []document.Meeting{m})) == 0 {
		err = document.ErrNoMeeting
	}
	if err != nil {
		writeError(w, err)
		return
	}
	if m, err = s.cowork.EndMeeting(r.Context(), c.org, id, meeting); err != nil {
		writeError(w, err)
		return
	}
	s.writeMeeting(w, r, c, http.StatusOK, m)
}

// AddCoworkPageActionItem makes an action item of a meeting.
func (s *Server) AddCoworkPageActionItem(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID, meeting apigen.CoworkMeetingID) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentWrite, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkPageActionItem
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	todo, err := propsDraft(body.Title, body.Body, body.Properties)
	if err != nil {
		writeError(w, err)
		return
	}
	n, err := s.addActionItem(r, c, id, meeting, document.ActionItem{Todo: todo, Parent: body.Parent})
	if err != nil {
		writeError(w, err)
		return
	}
	s.writePage(w, r, c, http.StatusCreated, n, saidOf(todo))
}

// addActionItem makes an action item of a meeting where the caller was
// asked about, shared with whoever its values give it to.
func (s *Server) addActionItem(r *http.Request, c *caller, room, meeting string, a document.ActionItem) (n document.Node, err error) {
	under, err := s.mayAddActionItem(r, c, room, meeting, a.Parent)
	if err != nil {
		return n, err
	}
	a.Parent = &under
	ctx, raised := s.recording(r.Context())
	if err := s.giving(r, c, under, assigneeIn(a.Todo.Properties), func(given document.Given) (err error) {
		a.Todo.Given = given
		n, err = s.cowork.AddActionItem(ctx, c.org, c.user.GRN.String(), room, meeting, a)
		return err
	}); err != nil {
		return n, err
	}
	return n, s.awaitRaised(r.Context(), raised, c.org.String())
}

// mayStartMeeting refuses unless the caller may write where the meeting
// page goes: under the parent the draft names, or else under the
// room's own parent, which the caller was never asked about. It answers
// where that is.
func (s *Server) mayStartMeeting(r *http.Request, c *caller, room string, parent *string) (string, error) {
	under, err := s.defaultParent(r, c, room, parent)
	if err != nil {
		return "", err
	}
	return under, s.mayUnder(r, c, under, org.ActionDocumentWrite)
}

// mayAddActionItem refuses unless the caller may write the meeting page,
// which the action item is linked from, and where the to-do goes: under
// the parent the draft names, or else under the meeting page's own. A
// meeting page shared only to those listed keeps its action items under
// itself, so they are shut as it is. It answers where the to-do goes.
func (s *Server) mayAddActionItem(r *http.Request, c *caller, room, meeting string, parent *string) (string, error) {
	m, err := s.cowork.Meeting(r.Context(), c.org, room, meeting)
	if err != nil {
		return "", err
	}
	page := m.Page
	if err := s.mayOn(r, c, page, org.ActionDocumentWrite); err != nil {
		return "", err
	}
	if parent == nil {
		listed, err := s.cowork.ListedAbove(r.Context(), c.org, page)
		if err != nil {
			return "", err
		}
		if slices.Contains(listed, page) {
			parent = &page
		}
	}
	under, err := s.defaultParent(r, c, page, parent)
	if err != nil {
		return "", err
	}
	return under, s.mayUnder(r, c, under, org.ActionDocumentWrite)
}

// defaultParent is the page a new page goes under: parent where the
// draft names one, and else the parent of the page from.
func (s *Server) defaultParent(r *http.Request, c *caller, from string, parent *string) (string, error) {
	if parent != nil {
		return *parent, nil
	}
	n, err := s.cowork.Node(r.Context(), c.org, from)
	if err != nil {
		return "", err
	}
	return n.Parent, nil
}
