package api

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/card"
	"github.com/garamsh/garam/lib/grn"
)

// The cards of the calls a bot asked in a chat (ADR-0477 decision 8).
// Nothing is kept for one: it is the call's row, drawn under the turn
// that asked, and answered by `answerConnectionCall`.

// callCardKind is the kind of a call's card.
const callCardKind = "call"

// callCardLine is what a call's card says to who answers.
const callCardLine = "The bot asked to use a connector."

// callCards are up to n cards of the calls of person's chats after the
// cursor, the latest first: those of the chat with bot, or of all where
// it is empty.
func (s *Server) callCards(r *http.Request, org grn.GRN, u *user.User, bot string, open bool,
	after listfilter.Cursor, n int) ([]apigen.ChatCard, error) {
	if s.connectionAsks == nil || !s.callsShown(r, u) {
		return nil, nil
	}
	l := connection.CardListing{Open: open, Max: n}
	if bot != "" {
		var err error
		if l.Bot, err = grn.Parse(bot); err != nil {
			return nil, err
		}
	}
	if !after.IsZero() {
		at, err := time.Parse(time.RFC3339Nano, after.Key)
		if err != nil {
			return nil, listfilter.ErrToken
		}
		l.Before, l.BeforeID = at, after.ID
	}
	found, err := s.connectionAsks.Cards(r.Context(), org, u.GRN, l)
	if err != nil {
		return nil, err
	}
	out, drawn := make([]apigen.ChatCard, len(found)), make([]*apigen.ConnectionCall, len(found))
	for i, f := range found {
		if out[i], err = callCard(org, u.GRN, f); err != nil {
			return nil, err
		}
		drawn[i] = out[i].Call
	}
	return out, s.nameSlackChannels(r.Context(), org, u.GRN, drawn...)
}

func callCard(org, person grn.GRN, c connection.Card) (apigen.ChatCard, error) {
	drawn, err := connectionCallToAPI(apigen.Org(org.Identifier), c.Shown)
	if err != nil {
		return apigen.ChatCard{}, err
	}
	out := apigen.ChatCard{
		Id: c.ID.String(), Org: org.Identifier, Bot: c.Bot.String(), Turn: c.Message.String(), Kind: callCardKind,
		Choices: []apigen.ChatCardChoice{}, Facts: []apigen.ChatCardFact{}, Call: &drawn,
		Revision: strconv.Itoa(c.Revision), State: apigen.ChatCardState(callCardState(c.State)), AskedAt: c.AskedAt,
	}
	if c.WaitsFor == person {
		out.Message = callCardLine
	}
	return out, nil
}

// callCardState is what a card says of where its call stands.
func callCardState(state connection.CallState) card.State {
	switch state {
	case connection.CallDid, connection.CallDenied, connection.CallEnded:
		return card.StateAnswered
	case connection.CallCanceled, connection.CallLapsed:
		return card.StateWithdrawn
	default:
		return card.StateOpen
	}
}

// yourCallCards are up to n open cards of calls that person answers, in
// their own chats. One that waits for somebody else is not among them.
func (s *Server) yourCallCards(r *http.Request, org grn.GRN, u *user.User, after listfilter.Cursor,
	n int) ([]apigen.ChatCard, error) {
	var out []apigen.ChatCard
	for len(out) < n {
		found, err := s.callCards(r, org, u, "", true, after, n)
		if err != nil {
			return nil, err
		}
		for _, one := range found {
			after = apiCardCursor(one)
			if who := one.Call.WaitsFor; who != nil && who.Id == u.GRN.String() && len(out) < n {
				out = append(out, one)
			}
		}
		if len(found) < n {
			break
		}
	}
	return out, nil
}

// byAsked orders cards as their pages do, the latest first.
func byAsked(a, b apigen.ChatCard) int {
	if c := b.AskedAt.Compare(a.AskedAt); c != 0 {
		return c
	}
	return strings.Compare(b.Id, a.Id)
}

func apiCardCursor(c apigen.ChatCard) listfilter.Cursor {
	return chat.CardCursor(chat.Card{Card: card.Card{ID: c.Id, AskedAt: c.AskedAt}})
}

// mergedCards are the first n of the two lists, each in order.
func mergedCards(a, b []apigen.ChatCard, n int) []apigen.ChatCard {
	out := slices.Concat(a, b)
	slices.SortFunc(out, byAsked)
	return out[:min(len(out), n)]
}
