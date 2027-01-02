package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/automation"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/card"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// WithChatCards gives the server the cards of bots' chats (ADR-0432).
// A server without them answers those routes unavailable.
func (s *Server) WithChatCards(cards chat.Cards) *Server {
	s.cards = cards
	return s
}

var (
	errNoCards      = errorx.New(errorx.KindUnavailable, "cards are not configured")
	errNotAsker     = errorx.New(errorx.KindPermissionDenied, "only a bot on a cluster asks with a card")
	errNoCardTarget = chat.ErrNoPartner
)

// cardBot is the bot on a cluster a delegated token stands for, which
// asks with a card as that bot alone (ADR-0432).
func (s *Server) cardBot(r *http.Request, orgSlug apigen.Org) (*caller, error) {
	if s.cards == nil || s.chats == nil {
		return nil, errNoCards
	}
	if !delegatedPresented(r) {
		// A person is who a card is asked of, and asks none.
		if _, err := s.currentUser(r); err != nil {
			return nil, err
		}
		return nil, errNotAsker
	}
	u, err := s.delegated(r)
	if err != nil {
		return nil, err
	}
	if u.Errand != nil {
		return nil, identity.ErrInsufficientScope
	}
	if err := identity.RequireScope(u.Scope, message.ActionSend); err != nil {
		return nil, err
	}
	c, err := s.callerIn(r, orgGRN(orgSlug), u)
	if err != nil {
		return nil, err
	}
	placed, err := s.chats.ClusterBot(r.Context(), c.org, u.GRN.String())
	if err != nil {
		return nil, err
	}
	if !placed {
		return nil, errNotAsker
	}
	return c, nil
}

// draftOf checks what a bot asks with, by lib/card's rules, and answers
// it as it is kept: its choices with their places, and the contacts it
// names.
func draftOf(body apigen.ChatCardDraft) (card.Draft, error) {
	var none card.Draft
	kind := card.Kind(body.Kind)
	multiple := body.Multiple != nil && *body.Multiple
	if (kind == chat.KindAutomation) != (body.Automation != nil) {
		return none, chat.ErrCardDraft
	}
	if kind == chat.KindAutomation {
		// Its words keep to the rules of every card's.
		asked := card.Draft{
			Kind: card.KindChoose, Message: body.Message, Context: chatQuery(body.Context),
			Choices: []card.Choice{{Title: "on"}},
		}
		if body.Task != nil || body.Choices != nil || body.Contacts != nil || multiple || card.Check(asked) != nil {
			return none, chat.ErrCardDraft
		}
		return card.Draft{Kind: kind, Message: asked.Message, Context: asked.Context}, nil
	}
	// A task's question a card draws takes one answer.
	if kind != card.KindChoose && kind != card.KindContact ||
		body.Task != nil && (kind != card.KindChoose || multiple) {
		return none, chat.ErrCardDraft
	}
	d := card.Draft{Kind: kind, Message: body.Message, Context: chatQuery(body.Context), Multiple: multiple}
	if body.Choices != nil {
		for _, one := range *body.Choices {
			d.Choices = append(d.Choices, card.Choice{
				Title: one.Label, Note: chatQuery(one.Note), Recommended: one.Recommended != nil && *one.Recommended,
			})
		}
	}
	if body.Contacts != nil {
		d.Refs = *body.Contacts
	}
	if err := card.Check(d); err != nil {
		return none, chat.ErrCardDraft
	}
	if kind == card.KindContact {
		d.Choices = make([]card.Choice, len(d.Refs))
	}
	for i := range d.Choices {
		d.Choices[i].Const = strconv.Itoa(i)
	}
	return d, nil
}

// asBot is bot acting in org with its own permissions for actions,
// whatever the scope of the token it asked with: what the policy
// service says of it, and of its owner, is still asked.
func asBot(orgGRN, bot, owner grn.GRN, actions ...string) *caller {
	return &caller{org: orgGRN, user: &user.User{GRN: bot, OnBehalfOf: owner, Scope: actions}}
}

// cardContacts is what garam says of the contacts of a card's choices,
// by place, looked up as the bot that asks by listContacts' rule. A
// contact the bot may not name has no fact.
func (s *Server) cardContacts(ctx context.Context, bot *caller, targets []string) ([]card.Fact, error) {
	if s.contacts == nil {
		return nil, errNoContacts
	}
	looked, err := s.contacts.Lookup(ctx, bot.org, s.contactCaller(bot), targets)
	if err != nil {
		return nil, err
	}
	facts := []card.Fact{}
	for i, id := range targets {
		found, ok := looked.At[id]
		if !ok {
			continue
		}
		of := strconv.Itoa(i)
		facts = append(facts, card.Fact{Name: card.FactName, Value: found.Name, Of: of})
		if from := affiliation(found); from != "" {
			facts = append(facts, card.Fact{Name: chat.FactAffiliation, Value: from, Of: of})
		}
	}
	return facts, nil
}

// affiliation is where a contact is from: the teams they are in, or the
// path they are listed under.
func affiliation(c contact.Contact) string {
	if len(c.Teams) == 0 {
		return strings.Join(c.Path, " / ")
	}
	names := make([]string, len(c.Teams))
	for i, t := range c.Teams {
		names[i] = t.Name
	}
	return strings.Join(names, ", ")
}

// AskInBotChat puts a card in the chat of the turn the bot is working
// on, asked of who wrote it.
func (s *Server) AskInBotChat(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	if err := s.askCard(r, orgSlug); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) askCard(r *http.Request, orgSlug apigen.Org) error {
	c, err := s.cardBot(r, orgSlug)
	if err != nil {
		return err
	}
	var body apigen.ChatCardDraft
	if err := decodeJSON(r, &body); err != nil {
		return err
	}
	draft, err := draftOf(body)
	if err != nil {
		return err
	}
	ctx := r.Context()
	turn, err := s.cards.Turn(ctx, c.user.GRN)
	if err != nil {
		return err
	}
	if turn.Org != c.org || body.Turn != nil && *body.Turn != turn.Message {
		return chat.ErrNoCardTurn
	}
	asked, err := s.cards.Asked(ctx, turn.ID)
	if err != nil {
		return err
	}
	if asked {
		return chat.ErrCardAsked
	}
	if err := s.cards.Admit(ctx, c.user.GRN); err != nil {
		return err
	}
	asking := chat.Card{
		Card: card.Card{
			ID: uuid.NewString(), Kind: draft.Kind, Message: draft.Message, Context: draft.Context,
			Choices: draft.Choices, Multiple: draft.Multiple, State: card.StateOpen,
		},
		Org: c.org, Bot: c.user.GRN.String(), Person: turn.Person, Turn: turn.Message,
		CardKept: chat.CardKept{Targets: draft.Refs, Owner: c.user.OnBehalfOf.String()},
	}
	if asking.Kind == card.KindContact {
		bot := asBot(c.org, c.user.GRN, c.user.OnBehalfOf, contactActions...)
		if asking.Facts, err = s.cardContacts(ctx, bot, draft.Refs); err != nil {
			return err
		}
		for i := range draft.Refs {
			// Which one is not named is not said.
			if asking.Fact(card.FactName, strconv.Itoa(i)) == "" {
				return errNoCardTarget
			}
		}
	}
	if body.Automation != nil {
		asking.Automation = body.Automation.String()
		if asking.AutomationVersion, err = s.draftedIn(r, c, turn.Person, asking.Automation); err != nil {
			return err
		}
	}
	if body.Task != nil {
		asking.Task = body.Task.Id
		if asking.Question, err = s.askOnTask(r, c, turn.Person, body); err != nil {
			return err
		}
	}
	asking.Revision = card.Revision(asking.Card, asking.Effect())
	return s.cards.Ask(ctx, turn, asking)
}

// draftedIn answers the version of the automation id, which the bot made
// or changed for person in the run that asks.
func (s *Server) draftedIn(r *http.Request, c *caller, person, id string) (int, error) {
	if s.automations == nil {
		return 0, errNoAutomations
	}
	at := forRun(r)
	if at == nil {
		return 0, automation.ErrNotFound
	}
	maker, err := grn.Parse(person)
	if err != nil {
		return 0, errorx.Wrap(err, "read who wrote a turn", errorx.KindInternal)
	}
	return s.automations.Drafted(r.Context(), c.org, c.user.GRN, maker, id, at.run.ID)
}

// askOnTask asks a card's question on the task it is about, as the bot
// that holds the task, and answers the question's ID. That question is
// the record (ADR-0432 decision 8).
func (s *Server) askOnTask(r *http.Request, c *caller, person string, body apigen.ChatCardDraft) (string, error) {
	if s.cowork == nil {
		return "", errorx.New(errorx.KindUnavailable, "Cowork is not configured")
	}
	id := body.Task.Id
	bot := asBot(c.org, c.user.GRN, c.user.OnBehalfOf, org.ActionDocumentRead, org.ActionDocumentWrite, message.ActionSend)
	if err := s.mayOn(r, bot, id, org.ActionDocumentWrite); err != nil {
		return "", err
	}
	if err := s.admitBot(r.Context(), bot); err != nil {
		return "", err
	}
	question := &cowork.Question{Text: body.Message}
	for _, one := range *body.Choices {
		question.Buttons = append(question.Buttons,
			cowork.Button{Label: one.Label, Kind: cowork.ButtonDefault, Note: chatQuery(one.Note)})
	}
	step := document.TaskStep{
		Move: cowork.MoveAsk, Over: body.Task.Over, To: person, Ask: question, Question: uuid.NewString(),
	}
	ctx, raised := s.recording(r.Context())
	if err := s.stepping(r, bot, id, step, func(given document.Given) error {
		step.Given = given
		return s.writes(r, bot, id, func(to document.NodeStore, _ string) error {
			return to.MoveTask(ctx, bot.org, bot.user.GRN.String(), id, step)
		})
	}); err != nil {
		return "", err
	}
	return step.Question, s.awaitRaised(r.Context(), raised, bot.org.String())
}

// goingOn marks the answer of a task's question that a card draws as
// one of a person who may still chat with the bot, whom the answer is
// then said to.
func (s *Server) goingOn(r *http.Request, c *caller, question string) (context.Context, error) {
	ctx := r.Context()
	if s.cards == nil || s.chats == nil || !c.user.OnBehalfOf.IsZero() || isRegisteredBot(c.user) {
		return ctx, nil
	}
	bot, err := s.cards.Drawing(ctx, c.org, c.user.GRN.String(), question)
	if err != nil || bot == "" {
		return ctx, err
	}
	switch err := s.mayChatWith(r, c, bot); {
	case err == nil:
		return chat.WithGoingOn(ctx), nil
	case errorx.IsKind(err, errorx.KindPermissionDenied), errors.Is(err, errBotTakesMessages):
		return ctx, nil
	default:
		return ctx, err
	}
}

// ListChatCards lists the cards of the caller's chat with a bot.
func (s *Server) ListChatCards(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListChatCardsParams) {
	out, err := s.chatCards(r, orgSlug, params)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) chatCards(r *http.Request, orgSlug apigen.Org, params apigen.ListChatCardsParams) (apigen.ChatCardList, error) {
	var out apigen.ChatCardList
	if s.cards == nil {
		return out, errNoCards
	}
	c, err := s.chatCall(r, orgSlug, org.ActionChatRead)
	if err != nil {
		return out, err
	}
	with := string(params.With)
	if err := s.hasWorkChat(r.Context(), c, with); err != nil {
		return out, err
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, chat.CardsPage)
	if err != nil {
		return out, err
	}
	kept, err := s.cards.Of(r.Context(), c.org, c.user.GRN.String(), with, false, p.After, p.Size+1)
	if err != nil {
		return out, err
	}
	calls, err := s.callCards(r, c.org, c.user, with, false, p.After, p.Size+1)
	if err != nil {
		return out, err
	}
	drawn := make([]apigen.ChatCard, 0, len(kept))
	for _, one := range kept {
		if err := s.asItStands(r.Context(), &one); err != nil {
			return out, err
		}
		drawn = append(drawn, cardToAPI(one))
	}
	drawn, out.NextPageToken = listfilter.Cut(mergedCards(drawn, calls, p.Size+1), p, apiCardCursor)
	out.Cards = append([]apigen.ChatCard{}, drawn...)
	cards := make([]*apigen.ChatCard, len(out.Cards))
	for i := range out.Cards {
		cards[i] = &out.Cards[i]
	}
	return out, s.sourceCards(r.Context(), c.org, cards)
}

// asItStands is c as the task's question it draws has it, which is the
// record of it.
func (s *Server) asItStands(ctx context.Context, c *chat.Card) error {
	if c.Task == "" {
		return nil
	}
	if s.cowork == nil {
		return errorx.New(errorx.KindUnavailable, "Cowork is not configured")
	}
	asked, err := s.cowork.Questions(ctx, c.Org, c.Task)
	if err != nil && !errorx.IsKind(err, errorx.KindNotFound) {
		return err
	}
	i := slices.IndexFunc(asked, func(a document.Asked) bool { return a.ID == c.Question })
	switch {
	case i >= 0 && asked[i].Answer != nil:
		a := asked[i].Answer
		c.State = card.StateAnswered
		c.Answer = &card.Answer{Action: card.Accept, Words: a.Words, By: a.By, At: a.At}
		if a.Button != nil {
			c.Answer.Pick = strconv.Itoa(*a.Button)
		}
	case i < 0 || asked[i].WithdrawnAt != nil:
		// The question or its task is gone.
		c.State = card.StateWithdrawn
	}
	return nil
}

// ListMyChatCards lists the caller's open cards in every organization.
func (s *Server) ListMyChatCards(w http.ResponseWriter, r *http.Request, params apigen.ListMyChatCardsParams) {
	if s.cards == nil || s.chats == nil {
		writeError(w, errNoCards)
		return
	}
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.myCards(r, u, params)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// listedCard is one of the caller's cards with its names.
type listedCard struct {
	card             apigen.ChatCard
	orgName, botName string
}

func (s *Server) myCards(r *http.Request, u *user.User, params apigen.ListMyChatCardsParams) (apigen.MyChatCardList, error) {
	var out apigen.MyChatCardList
	p, err := listfilter.ParsePage(params.PageSize, nil, chat.CardsPage)
	if err != nil {
		return out, err
	}
	at, err := placesOf(params.PageToken)
	if err != nil {
		return out, err
	}
	r, cancel, orgs, err := s.listOf(r, u.GRN, params.OnlyOrg, at)
	if err != nil {
		return out, err
	}
	defer cancel()
	read, err := eachOrg(s, r, orgs, params.OnlyOrg != nil, func(r *http.Request, o ownOrg) ([]listedCard, error) {
		return s.openCards(r, u, o, at.after(o.grn.String()), p.Size+1)
	}, nil)
	if err != nil {
		return out, err
	}
	out.Orgs = read.orgs
	listed, next := mergeParts(read.values, p.Size, at,
		func(a, b listedCard) int { return byAsked(a.card, b.card) },
		func(c listedCard) listfilter.Cursor { return apiCardCursor(c.card) })
	out.NextPageToken = next
	out.Cards = make([]apigen.ChatCard, 0, len(listed))
	for _, l := range listed {
		one := l.card
		one.OrgName, one.BotName = &l.orgName, &l.botName
		out.Cards = append(out.Cards, one)
	}
	return out, nil
}

// openCards answers up to n of u's open cards in o after the cursor.
// Where u may not read chat there, there are none, and nothing is
// recorded against them.
func (s *Server) openCards(r *http.Request, u *user.User, o ownOrg, after listfilter.Cursor, n int) ([]listedCard, error) {
	probe := r.WithContext(policydecision.AsProbe(r.Context()))
	err := s.authorize(probe, o.grn, u, org.ActionChatRead)
	if errorx.IsKind(err, errorx.KindPermissionDenied) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var open []apigen.ChatCard
	for at := after; len(open) < n; {
		kept, err := s.cards.Of(r.Context(), o.grn, u.GRN.String(), "", true, at, n)
		if err != nil {
			return nil, err
		}
		for _, one := range kept {
			at = chat.CardCursor(one)
			// A task's question may have been answered on the task.
			if err := s.asItStands(r.Context(), &one); err != nil {
				return nil, err
			}
			if one.State == card.StateOpen && len(open) < n {
				open = append(open, cardToAPI(one))
			}
		}
		if len(kept) < n {
			break
		}
	}
	calls, err := s.yourCallCards(r, o.grn, u, after, n)
	if err != nil {
		return nil, err
	}
	var out []listedCard
	var bots []string
	for _, one := range mergedCards(open, calls, n) {
		out, bots = append(out, listedCard{card: one, orgName: o.name}), append(bots, one.Bot)
	}
	if len(out) == 0 {
		return nil, nil
	}
	names, err := s.chats.Parties(r.Context(), o.grn, bots)
	if err != nil {
		return nil, err
	}
	cards := make([]*apigen.ChatCard, len(out))
	for i := range out {
		out[i].botName = names[out[i].card.Bot].Name
		cards[i] = &out[i].card
	}
	return out, s.sourceCards(r.Context(), o.grn, cards)
}

// AnswerChatCard keeps the answer of who was asked and says it in the
// chat.
func (s *Server) AnswerChatCard(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id string) {
	answered, said, err := s.answerCard(r, orgSlug, id)
	if errors.Is(err, chat.ErrCardAnswered) || errors.Is(err, chat.ErrCardWithdrawn) || errors.Is(err, chat.ErrCardChanged) {
		p := problemOf(w, err)
		now := cardToAPI(answered)
		// The card as it stands is drawn in the place of the one pressed.
		if err := s.sourceCards(r.Context(), orgGRN(orgSlug), []*apigen.ChatCard{&now}); err != nil {
			writeError(w, err)
			return
		}
		writeProblem(w, p.Status, apigen.ChatCardRefusal{
			Type: p.Type, Title: p.Title, Status: p.Status, Detail: p.Detail, Instance: p.Instance, Kind: p.Kind,
			Reason: p.Reason, Path: p.Path, Resource: p.Resource, Card: &now,
		})
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.ChatCardAnswered{Card: cardToAPI(answered)}
	if said != nil {
		m := chatMessageToAPI(*said)
		out.Message = &m
	}
	if err := s.sourceCards(r.Context(), orgGRN(orgSlug), []*apigen.ChatCard{&out.Card}); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) answerCard(r *http.Request, orgSlug apigen.Org, id string) (chat.Card, *chat.Message, error) {
	var none chat.Card
	if s.cards == nil {
		return none, nil, errNoCards
	}
	c, err := s.chatCall(r, orgSlug, org.ActionChatPost)
	if err != nil {
		return none, nil, err
	}
	var body apigen.ChatCardAnswerDraft
	if err := decodeJSON(r, &body); err != nil {
		return none, nil, err
	}
	ctx, me := r.Context(), c.user.GRN.String()
	kept, err := s.cards.Card(ctx, c.org, me, id)
	if err != nil {
		return none, nil, err
	}
	var picked []string
	if body.Picks != nil {
		picked = *body.Picks
	}
	a := chat.CardAnswer{
		Org: c.org, Person: me, ID: id, Revision: body.Revision, GoesOn: true,
		Answer: card.Answer{
			Action: card.Action(body.Action), Pick: chatQuery(body.Pick), Picks: picked, Words: chatQuery(body.Words),
			By: me, At: time.Now().UTC(),
		},
	}
	if err := s.mayChatWith(r, c, kept.Bot); err != nil {
		lost := errorx.IsKind(err, errorx.KindPermissionDenied) || errors.Is(err, errBotTakesMessages)
		if !lost || a.Answer.Action != card.Cancel {
			return none, nil, err
		}
		// Closing is still theirs, and begins no turn.
		a.GoesOn = false
	}
	// Only a press does what a fact says, so only one looks again.
	if kept.Kind == card.KindContact && kept.State == card.StateOpen && a.Answer.Action == card.Accept {
		bot, err := grn.Parse(kept.Bot)
		if err != nil {
			return none, nil, errorx.Wrap(err, "read a card's bot", errorx.KindInternal)
		}
		owner, err := grn.Parse(kept.Owner)
		if err != nil {
			return none, nil, errorx.Wrap(err, "read a card's owner", errorx.KindInternal)
		}
		if a.Facts, err = s.cardContacts(ctx, asBot(c.org, bot, owner, contactActions...), kept.Targets); err != nil {
			return none, nil, err
		}
	}
	return s.cards.Answer(ctx, a)
}

func cardToAPI(c chat.Card) apigen.ChatCard {
	out := apigen.ChatCard{
		Id: c.ID, Org: c.Org.Identifier, Bot: c.Bot, Turn: c.Turn, Kind: string(c.Kind), Message: c.Message,
		Choices: make([]apigen.ChatCardChoice, 0, len(c.Choices)), Facts: make([]apigen.ChatCardFact, 0, len(c.Facts)),
		Revision: c.Revision, State: apigen.ChatCardState(c.State), AskedAt: c.AskedAt,
	}
	for _, one := range c.Choices {
		choice := apigen.ChatCardChoice{Const: one.Const, Title: one.Title}
		if one.Recommended {
			choice.Recommended = &one.Recommended
		}
		if one.Note != "" {
			choice.Note = &one.Note
		}
		out.Choices = append(out.Choices, choice)
	}
	if c.Context != "" {
		out.Context = &c.Context
	}
	if c.Multiple {
		out.Multiple = &c.Multiple
	}
	for _, one := range c.Facts {
		fact := apigen.ChatCardFact{Name: one.Name, Value: one.Value}
		if one.Of != "" {
			fact.Of = &one.Of
		}
		out.Facts = append(out.Facts, fact)
	}
	if id, err := uuid.Parse(c.Automation); err == nil {
		out.Automation = &id
	}
	if c.Task != "" {
		out.Task = &struct {
			Id       string `json:"id"`
			Question string `json:"question"`
		}{Id: c.Task, Question: c.Question}
	}
	if a := c.Answer; a != nil {
		answer := apigen.ChatCardAnswer{Action: apigen.ChatCardAnswerAction(a.Action), By: a.By, At: a.At}
		if a.Pick != "" {
			answer.Pick = &a.Pick
		}
		if len(a.Picks) > 0 {
			answer.Picks = &a.Picks
		}
		if a.Words != "" {
			answer.Words = &a.Words
		}
		out.Answer = &answer
	}
	return out
}
