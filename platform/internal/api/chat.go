package api

import (
	"net/http"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	apigen "github.com/garamsh/garam/platform/api"
	"github.com/garamsh/garam/platform/internal/chat"
	"github.com/garamsh/garam/platform/internal/org"
)

// WithChat gives the server the store of the organizations' chats
// (ADR-0274). A server without it answers those routes unavailable.
func (s *Server) WithChat(store chat.Store) *Server {
	s.chats = store
	return s
}

// chatCall is what a chat route reads before it acts: the signed-in
// member of the organization, who holds action in it.
func (s *Server) chatCall(r *http.Request, orgSlug apigen.Org, action string) (*caller, error) {
	if s.chats == nil {
		return nil, errorx.New(errorx.KindUnavailable, "chat is not configured")
	}
	u, err := s.currentUser(r)
	if err != nil {
		return nil, err
	}
	c, err := s.callerIn(r, orgGRN(orgSlug), u)
	if err != nil {
		return nil, err
	}
	if err := s.authorize(r, c.org, c.user, action); err != nil {
		return nil, err
	}
	return c, nil
}

// chatPeer checks that with names a group the caller is in or a member
// or bot of the organization other than the caller, and says which. A
// group the caller is not in, a participant of another organization and
// one that does not exist are refused alike, so a conversation says
// nothing of who exists.
//
// open says the conversation can be written to. A conversation with a
// member or bot who has since left, or whose registration has ended, is
// still the caller's to read, since it holds what they said to each
// other; it is not open, and a post to it is refused (writing).
func (s *Server) chatPeer(r *http.Request, c *caller, with string, writing bool) (isGroup, open bool, err error) {
	g, err := grn.Parse(with)
	if err != nil {
		return false, false, chat.ErrNoPartner
	}
	if g.Service == "iam" && g.ServiceType == "group" {
		in, err := s.chats.InGroup(r.Context(), c.org, with, c.user.GRN.String())
		if err != nil {
			return false, false, err
		}
		if !in {
			return false, false, chat.ErrNotInGroup
		}
		return true, true, nil
	}
	if with == c.user.GRN.String() {
		return false, false, chat.ErrSelf
	}
	open, err = s.chats.Participant(r.Context(), c.org, with)
	if err != nil {
		return false, false, err
	}
	if open {
		return false, true, nil
	}
	if writing {
		return false, false, chat.ErrNoPartner
	}
	had, err := s.chats.HasDirectChat(r.Context(), c.org, c.user.GRN.String(), with)
	if err != nil {
		return false, false, err
	}
	if !had {
		return false, false, chat.ErrNoPartner
	}
	return false, false, nil
}

func chatMessageToAPI(m chat.Message) apigen.ChatMessage {
	out := apigen.ChatMessage{
		Id: m.ID, Kind: apigen.ChatMessageKindChat, Sender: m.Sender, Recipient: m.Recipient,
		ToGroup: m.ToGroup, Body: m.Body, SentAt: m.SentAt,
	}
	if m.RepliedTo != "" {
		out.RepliedTo = &m.RepliedTo
	}
	return out
}

// ListChats lists the caller's conversations.
func (s *Server) ListChats(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListChatsParams) {
	c, err := s.chatCall(r, orgSlug, org.ActionChatRead)
	if err != nil {
		writeError(w, err)
		return
	}
	page, err := s.chats.Conversations(r.Context(), c.org, c.user.GRN.String(), chatQuery(params.Before))
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.ChatList{Conversations: make([]apigen.Conversation, 0, len(page.Conversations)), Unread: page.Unread}
	if page.Next != "" {
		out.Next = &page.Next
	}
	for _, v := range page.Conversations {
		item := apigen.Conversation{With: v.With, Group: v.IsGroup, Unread: v.Unread}
		if v.Last != nil {
			last := chatMessageToAPI(*v.Last)
			item.Last = &last
		}
		out.Conversations = append(out.Conversations, item)
	}
	writeJSON(w, http.StatusOK, out)
}

// ListChatMessages reads one conversation of the caller.
func (s *Server) ListChatMessages(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListChatMessagesParams) {
	c, err := s.chatCall(r, orgSlug, org.ActionChatRead)
	if err != nil {
		writeError(w, err)
		return
	}
	isGroup, open, err := s.chatPeer(r, c, params.With, false)
	if err != nil {
		writeError(w, err)
		return
	}
	page, err := s.chats.Messages(r.Context(), c.org, c.user.GRN.String(), params.With, isGroup, chatQuery(params.Before))
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.ChatMessageList{Messages: make([]apigen.ChatMessage, 0, len(page.Messages)), CanPost: open}
	if page.Next != "" {
		out.Next = &page.Next
	}
	for _, m := range page.Messages {
		out.Messages = append(out.Messages, chatMessageToAPI(m))
	}
	writeJSON(w, http.StatusOK, out)
}

// PostChatMessage says something to a member, a bot or a group.
func (s *Server) PostChatMessage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.chatCall(r, orgSlug, org.ActionChatPost)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.ChatDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	text, err := chat.Body(body.Body)
	if err != nil {
		writeError(w, err)
		return
	}
	isGroup, _, err := s.chatPeer(r, c, body.To, true)
	if err != nil {
		writeError(w, err)
		return
	}
	d := chat.Draft{To: body.To, Body: text}
	if body.RepliedTo != nil {
		d.RepliedTo = *body.RepliedTo
	}
	m, err := s.chats.Post(r.Context(), c.org, c.user.GRN.String(), isGroup, d)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, chatMessageToAPI(m))
}

// ReadChat marks a conversation of the caller read.
func (s *Server) ReadChat(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ReadChatParams) {
	c, err := s.chatCall(r, orgSlug, org.ActionChatRead)
	if err != nil {
		writeError(w, err)
		return
	}
	isGroup, _, err := s.chatPeer(r, c, params.With, false)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.chats.Read(r.Context(), c.org, c.user.GRN.String(), params.With, isGroup, params.UpTo); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// chatQuery reads an optional query parameter, empty when absent.
func chatQuery(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
