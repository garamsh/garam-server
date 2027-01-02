package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// WithChat gives the server the store of the organizations' chats
// (ADR-0274). A server without it answers those routes unavailable.
func (s *Server) WithChat(store chat.Store) *Server {
	s.chats = store
	return s
}

// WithSuggestions gives the server the suggestions its process holds
// and what tells the others that a chat's is gone (ADR-0423).
func (s *Server) WithSuggestions(held *chat.Suggestions, others chat.Announcer) *Server {
	s.suggested, s.suggesting = held, others
	return s
}

// forgetSuggestion drops the suggestion of c here and, where it can,
// everywhere else. The chat is deleted by then, so one that cannot be
// told is logged and ages out.
func (s *Server) forgetSuggestion(ctx context.Context, c chat.Dialogue) {
	if s.suggested != nil {
		s.suggested.Forget(c)
	}
	if s.suggesting == nil {
		return
	}
	if err := s.suggesting.Announce(ctx, chat.Suggestion{Dialogue: c}); err != nil {
		slog.WarnContext(ctx, "chat suggestion not forgotten elsewhere", slog.String("error", err.Error()))
	}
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

// chatSelf is who a chat route acts as: a member through a session, or a
// registered bot through its own credential (ADR-0276). The routes of both
// are one set of handlers over it, so a person and a bot are one kind of
// participant in what they read and write.
type chatSelf struct {
	org grn.GRN
	me  string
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
func (s *Server) chatPeer(r *http.Request, who chatSelf, with string, writing bool) (isGroup, open bool, err error) {
	g, err := grn.Parse(with)
	if err != nil {
		return false, false, chat.ErrNoPartner
	}
	if g.Service == "iam" && g.ServiceType == "group" {
		in, err := s.chats.InGroup(r.Context(), who.org, with, who.me)
		if err != nil {
			return false, false, err
		}
		if !in {
			return false, false, chat.ErrNotInGroup
		}
		return true, true, nil
	}
	if with == who.me {
		return false, false, chat.ErrSelf
	}
	open, err = s.chats.Participant(r.Context(), who.org, with)
	if err != nil {
		return false, false, err
	}
	if open {
		return false, true, nil
	}
	if writing {
		return false, false, chat.ErrNoPartner
	}
	had, err := s.chats.HasDirectChat(r.Context(), who.org, who.me, with)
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
	if m.Card != "" {
		out.Card = &m.Card
	}
	if id, err := uuid.Parse(m.Automation); err == nil {
		out.Automation = &id
	}
	if m.RequestID != "" {
		out.RequestId = &m.RequestID
	}
	if f := m.Failure; f != nil {
		out.Failure = &apigen.ChatFailure{Reason: f.Reason, Alone: f.Alone}
	}
	if q := m.Quoted; q != nil {
		out.Quoted = &apigen.ChatQuote{Sender: q.Sender, Body: q.Body, Again: q.Again}
		if said := q.Quoted; said != nil {
			out.Quoted.Quoted = &apigen.ChatSaid{Sender: said.Sender, Body: said.Body}
		}
	}
	return out
}

// memberChat is the chat call of a signed-in member: the organization
// and the member, once they hold action.
func (s *Server) memberChat(r *http.Request, orgSlug apigen.Org, action string) (chatSelf, error) {
	c, err := s.chatCall(r, orgSlug, action)
	if err != nil {
		return chatSelf{}, err
	}
	return chatSelf{org: c.org, me: c.user.GRN.String()}, nil
}

// botChat is the chat call of a registered bot: the organization and the
// bot the credential stands for. The credential is the whole of its
// authority, as for its mail, so no action is asked.
func (s *Server) botChat(r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) (chatSelf, error) {
	if s.chats == nil {
		return chatSelf{}, errorx.New(errorx.KindUnavailable, "chat is not configured")
	}
	held, err := s.botCall(r, orgSlug, bot, message.ActionSend)
	if err != nil {
		return chatSelf{}, err
	}
	return chatSelf{org: orgGRN(orgSlug), me: held.String()}, nil
}

// ListChats lists the caller's conversations.
func (s *Server) ListChats(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListChatsParams) {
	who, err := s.memberChat(r, orgSlug, org.ActionChatRead)
	if err != nil {
		writeError(w, err)
		return
	}
	person, err := grn.Parse(who.me)
	if err != nil {
		writeError(w, err)
		return
	}
	s.listChats(w, r, who, person, params.PageSize, params.PageToken)
}

// ListBotChats lists the conversations of the bot that presents its
// credential.
func (s *Server) ListBotChats(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, params apigen.ListBotChatsParams) {
	who, err := s.botChat(r, orgSlug, bot)
	if err != nil {
		writeError(w, err)
		return
	}
	s.listChats(w, r, who, grn.GRN{}, params.PageSize, params.PageToken)
}

// listChats answers who's conversations, with their works where person
// names the member they are: a bot is told none.
func (s *Server) listChats(w http.ResponseWriter, r *http.Request, who chatSelf, person grn.GRN, size *int32, token *string) {
	p, err := listfilter.ParsePage(size, token, chat.PageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	page, err := s.chats.Conversations(r.Context(), who.org, who.me, p)
	if err != nil {
		writeError(w, err)
		return
	}
	if page.Conversations, err = asGiven(s, r, page.Conversations, unkept); err != nil {
		writeError(w, err)
		return
	}
	out := apigen.ChatList{
		Conversations: make([]apigen.Conversation, 0, len(page.Conversations)), Unread: page.Unread, NextPageToken: page.Next,
	}
	with := make([]string, len(page.Conversations))
	for i, v := range page.Conversations {
		with[i] = v.With
	}
	parties, err := s.chats.Parties(r.Context(), who.org, with)
	if err != nil {
		writeError(w, err)
		return
	}
	var works map[string][]apigen.ChatWork
	if !person.IsZero() {
		if works, err = s.currentWorks(r.Context(), who.org, person, with); err != nil {
			writeError(w, err)
			return
		}
	}
	for _, v := range page.Conversations {
		item := apigen.Conversation{With: v.With, Group: v.IsGroup, Unread: v.Unread}
		if v.Last != nil {
			last := chatMessageToAPI(*v.Last)
			item.Last = &last
		}
		if v.Name != "" {
			item.Name = &v.Name
		}
		if v.Archived {
			item.Archived = &v.Archived
		}
		if party := parties[v.With]; party.Gone {
			item.Gone, item.WithName = &party.Gone, optional(party.Name)
		}
		if of := works[v.With]; len(of) > 0 {
			item.Works = &of
		}
		out.Conversations = append(out.Conversations, item)
	}
	var last []*apigen.ChatMessage
	for _, item := range out.Conversations {
		if item.Last != nil {
			last = append(last, item.Last)
		}
	}
	if err := s.sourceMessages(r.Context(), who.org, last); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// SetChatSettings names or archives one of the caller's chats
// (ADR-0413).
func (s *Server) SetChatSettings(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.SetChatSettingsParams) {
	who, err := s.memberChat(r, orgSlug, org.ActionChatRead)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.ChatSettings
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	set := chat.Settings{Archived: body.Archived, Suggest: body.Suggest}
	if body.Name != nil {
		name, err := chat.Name(*body.Name)
		if err != nil {
			writeError(w, err)
			return
		}
		set.Name = &name
	}
	// Stopping suggestions alone needs no message yet, so who it is
	// said of is checked here.
	if chat.SuggestOnly(params.With, set) {
		if _, _, err := s.chatPeer(r, who, params.With, false); err != nil {
			writeError(w, err)
			return
		}
	}
	if err := s.chats.SetSettings(r.Context(), who.org, who.me, params.With, set); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DeleteChat deletes the caller's chat with a bot for good (ADR-0413).
// Only the caller's own messages with that bot are reached, so another's
// chat is one that is not there.
func (s *Server) DeleteChat(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.DeleteChatParams) {
	who, err := s.memberChat(r, orgSlug, org.ActionChatRead)
	if err != nil {
		writeError(w, err)
		return
	}
	if !chat.IsBot(params.With) {
		writeError(w, chat.ErrNotBot)
		return
	}
	if err := s.chats.Delete(r.Context(), who.org, who.me, params.With); err != nil {
		writeError(w, err)
		return
	}
	s.forgetSuggestion(r.Context(), chat.Dialogue{Org: who.org.String(), Person: who.me, Bot: params.With})
	w.WriteHeader(http.StatusNoContent)
}

// ListChatMessages reads one conversation of the caller.
func (s *Server) ListChatMessages(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListChatMessagesParams) {
	who, err := s.memberChat(r, orgSlug, org.ActionChatRead)
	if err != nil {
		writeError(w, err)
		return
	}
	s.listChatMessages(w, r, who, params.With, params.PageSize, params.PageToken)
}

// ListBotChatMessages reads one conversation of the bot that presents its
// credential.
func (s *Server) ListBotChatMessages(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, params apigen.ListBotChatMessagesParams) {
	who, err := s.botChat(r, orgSlug, bot)
	if err != nil {
		writeError(w, err)
		return
	}
	s.listChatMessages(w, r, who, params.With, params.PageSize, params.PageToken)
}

func (s *Server) listChatMessages(w http.ResponseWriter, r *http.Request, who chatSelf, with string, size *int32, token *string) {
	p, err := listfilter.ParsePage(size, token, chat.PageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	isGroup, open, err := s.chatPeer(r, who, with, false)
	if err != nil {
		writeError(w, err)
		return
	}
	page, err := s.chats.Messages(r.Context(), who.org, who.me, with, isGroup, p)
	if err != nil {
		writeError(w, err)
		return
	}
	if page.Messages, err = asGiven(s, r, page.Messages, unkept); err != nil {
		writeError(w, err)
		return
	}
	out := apigen.ChatMessageList{Messages: make([]apigen.ChatMessage, 0, len(page.Messages)), CanPost: open, NextPageToken: page.Next}
	for _, m := range page.Messages {
		out.Messages = append(out.Messages, chatMessageToAPI(m))
	}
	drawn := make([]*apigen.ChatMessage, len(out.Messages))
	for i := range out.Messages {
		drawn[i] = &out.Messages[i]
	}
	if err := s.sourceMessages(r.Context(), who.org, drawn); err != nil {
		writeError(w, err)
		return
	}
	// Only a person's own chat with a bot has a suggestion, and only on
	// the page that ends with the answer it came with (ADR-0423).
	if chat.IsBot(with) && !chat.IsBot(who.me) {
		on, err := s.chats.Suggests(r.Context(), who.org, who.me, with)
		if err != nil {
			writeError(w, err)
			return
		}
		out.Suggest = &on
		if on && s.suggested != nil && token == nil && len(page.Messages) > 0 {
			key := chat.Dialogue{Org: who.org.String(), Person: who.me, Bot: with}
			out.Suggestion = optional(s.suggested.After(key, page.Messages[len(page.Messages)-1].ID))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// PostChatMessage says something to a bot (ADR-0321). A bot
// placed on a cluster of the organization is written to only where the
// member may chat with it (ADR-0303).
func (s *Server) PostChatMessage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.chatCall(r, orgSlug, org.ActionChatPost)
	if err != nil {
		writeError(w, err)
		return
	}
	s.postChatMessage(w, r, chatSelf{org: c.org, me: c.user.GRN.String()}, func(to string) error {
		return s.mayChatWith(r, c, to)
	})
}

// Sentinel errors of a chat with a member's bot, which has a seat.
var (
	errBotTakesMessages = errorx.NewWithCode(errorx.KindInvalidArgument, "chat.bot_takes_messages",
		"a member's bot takes messages and does not chat; write to it at its seat", nil)
	errSeatedBotChats = errorx.NewWithCode(errorx.KindInvalidArgument, "chat.bot_takes_messages",
		"a member's bot does not chat; use send_mail to write to this member", nil)
)

// mayChatWith refuses a member's message to a bot placed on a cluster
// of the organization that `iam:bot.chat` on that bot does not allow, and
// every message to a member's bot, which is mailed at its seat (ADR-0393
// decision 13).
func (s *Server) mayChatWith(r *http.Request, c *caller, to string) error {
	isBot, err := s.chats.ClusterBot(r.Context(), c.org, to)
	if err != nil {
		return err
	}
	if !isBot {
		return errBotTakesMessages
	}
	bot, err := grn.Parse(to)
	if err != nil {
		return chat.ErrNoPartner
	}
	allowed, err := s.allows(r, c, bot, org.ActionBotChat)
	if err != nil {
		return err
	}
	if !allowed {
		return errorx.New(errorx.KindPermissionDenied, "insufficient role")
	}
	return nil
}

// ListChatBots lists the bots placed on the organization's clusters
// that the caller may chat with, each asked `iam:bot.chat` on the bot
// as a probe, so a bot left out records no refused attempt (ADR-0303).
func (s *Server) ListChatBots(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.chatCall(r, orgSlug, org.ActionChatRead)
	if err != nil {
		writeError(w, err)
		return
	}
	bots, err := s.chats.Bots(r.Context(), c.org)
	if err != nil {
		writeError(w, err)
		return
	}
	probe := r.WithContext(policydecision.AsProbe(r.Context()))
	reports := map[string]*bot.Report{}
	out := apigen.ChatBotList{Bots: make([]apigen.ChatBot, 0, len(bots))}
	// targets holds the GRN of each bot of out.Bots, at its index.
	targets := make([]grn.GRN, 0, len(bots))
	for _, b := range bots {
		target, err := grn.Parse(b.GRN)
		if err != nil {
			writeError(w, err)
			return
		}
		allowed, err := s.allows(probe, c, target, org.ActionBotChat)
		if err != nil {
			writeError(w, err)
			return
		}
		if !allowed {
			continue
		}
		// The AI is shown and decides nothing, so one bot's report that
		// does not read costs that bot its AI and no more.
		ai, err := s.declaredAI(r.Context(), b, reports)
		if err != nil {
			slog.WarnContext(r.Context(), "a chat bot is listed without its AI",
				slog.String("bot", b.GRN), slog.String("error", err.Error()))
		}
		out.Bots = append(out.Bots, apigen.ChatBot{
			Grn: b.GRN, Name: b.Name, Namespace: b.Namespace,
			Instance: b.Instance, InstanceName: b.InstanceName, Ai: ai, Look: lookToAPI(b.Look),
		})
		targets = append(targets, target)
	}
	judged := s.availabilityOf(r.Context(), targets)
	for i, target := range targets {
		out.Bots[i].Availability = judged[target]
	}
	writeJSON(w, http.StatusOK, out)
}

// availabilityOf is how available each of bots on a cluster is, so a
// screen marks every bot it lists from one read. One that was not judged
// is not in it, and is listed all the same.
func (s *Server) availabilityOf(ctx context.Context, bots []grn.GRN) map[grn.GRN]*apigen.ChatBotAvailability {
	out := map[grn.GRN]*apigen.ChatBotAvailability{}
	if s.availability == nil {
		return out
	}
	verdicts, err := s.availability.Judged(ctx, bots, func(b grn.GRN, err error) {
		slog.WarnContext(ctx, "a bot is listed without its availability",
			slog.String("bot", b.String()), slog.String("error", err.Error()))
	})
	if err != nil {
		slog.WarnContext(ctx, "the bots are listed without their availability", slog.String("error", err.Error()))
	}
	for g, v := range verdicts {
		out[g] = &apigen.ChatBotAvailability{Status: apigen.ChatBotAvailabilityStatus(v.Status), Reason: v.Reason}
	}
	return out
}

// declaredAI is the AI b's declaration reads as, with the company of
// the model routes its instance last reported; nil where it names no
// engine. reports keeps each instance's report for one answer.
func (s *Server) declaredAI(ctx context.Context, b chat.Bot, reports map[string]*bot.Report) (*apigen.BotAI, error) {
	report, read := reports[b.Instance]
	if !read && s.apps != nil && s.apps.reports != nil {
		instance, err := grn.Parse(b.Instance)
		if err != nil {
			return nil, err
		}
		kept, err := s.apps.reports.LatestReport(ctx, instance)
		// An instance deleted since its bots were listed has no report.
		if err != nil && !errors.Is(err, app.ErrInstanceNotFound) {
			return nil, err
		}
		report, reports[b.Instance] = kept.Report, kept.Report
	}
	ai, ok := bot.DeclaredAI(b.Declared, report)
	if !ok {
		return nil, nil
	}
	return aiToAPI(ai.Engine, ai.Company, ai.Model, apigen.BotAIReportedByDeclaration), nil
}

// aiToAPI renders which AI runs a bot, leaving out what is not known.
func aiToAPI(engine, company, model string, by apigen.BotAIReportedBy) *apigen.BotAI {
	out := &apigen.BotAI{Engine: engine, ReportedBy: by}
	if company != "" {
		out.Company = &company
	}
	if model != "" {
		out.Model = &model
	}
	return out
}

// PostBotChatMessage says something as the bot that presents its
// credential.
//
// A member's bot chats with nobody: what it opened a member could answer,
// and that is a chat (ADR-0393 decision 13).
func (s *Server) PostBotChatMessage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug) {
	who, err := s.botChat(r, orgSlug, bot)
	if err != nil {
		writeError(w, err)
		return
	}
	onCluster, err := s.chats.ClusterBot(r.Context(), who.org, who.me)
	if err == nil && !onCluster {
		err = errSeatedBotChats
	}
	if err != nil {
		writeError(w, err)
		return
	}
	s.postChatMessage(w, r, who, nil)
}

// postChatMessage keeps the message of who. may, where given, is asked
// of the recipient once it is known to be one who may be written to.
func (s *Server) postChatMessage(w http.ResponseWriter, r *http.Request, who chatSelf, may func(to string) error) {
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
	isGroup, _, err := s.chatPeer(r, who, body.To, true)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := chat.Ends(who.me, body.To, isGroup); err != nil {
		writeError(w, err)
		return
	}
	if may != nil {
		if err := may(body.To); err != nil {
			writeError(w, err)
			return
		}
	}
	d := chat.Draft{To: body.To, Body: text}
	if body.RequestId != nil {
		if d.RequestID, err = chat.RequestID(*body.RequestId); err != nil {
			writeError(w, err)
			return
		}
	}
	if body.RepliedTo != nil {
		d.RepliedTo = *body.RepliedTo
	}
	m, err := s.chats.Post(r.Context(), who.org, who.me, isGroup, d)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, chatMessageToAPI(m))
}

// ReadChat marks a conversation of the caller read.
func (s *Server) ReadChat(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ReadChatParams) {
	who, err := s.memberChat(r, orgSlug, org.ActionChatRead)
	if err != nil {
		writeError(w, err)
		return
	}
	s.readChat(w, r, who, params.With, params.UpTo)
}

// ReadBotChat marks a conversation of the bot that presents its
// credential read.
func (s *Server) ReadBotChat(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, params apigen.ReadBotChatParams) {
	who, err := s.botChat(r, orgSlug, bot)
	if err != nil {
		writeError(w, err)
		return
	}
	s.readChat(w, r, who, params.With, params.UpTo)
}

func (s *Server) readChat(w http.ResponseWriter, r *http.Request, who chatSelf, with, upTo string) {
	isGroup, _, err := s.chatPeer(r, who, with, false)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.chats.Read(r.Context(), who.org, who.me, with, isGroup, upTo); err != nil {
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
