package api

import (
	"cmp"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/slackapp"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Why a bot is not called in a channel it was given.
const (
	unusableOff        = "off"
	unusableNotGiven   = "not_given"
	unusableOwnerNotIn = "owner_not_in_it"
)

var (
	errSlackBot      = errorx.New(errorx.KindInvalidArgument, "bot is no bot of this organization")
	errSlackByPerson = errorx.New(errorx.KindPermissionDenied, "only a person reads and sets where a bot is called from Slack")
	errPickMoving    = errorx.New(errorx.KindUnavailable, "the channel's bots went on changing; ask again")
)

// pickTries is how often a pick is made again where who answered changed
// under it.
const pickTries = 3

// ListSlackChannels lists the channels bots can be called in.
func (s *Server) ListSlackChannels(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListSlackChannelsParams) {
	c, only, err := s.slackChannelsReader(r, orgSlug, params.Bot)
	if err != nil {
		writeError(w, err)
		return
	}
	page, err := listfilter.ParsePage(params.PageSize, params.PageToken, listfilter.MaxPageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.slackChannels == nil {
		writeError(w, slackapp.ErrNotConnected)
		return
	}
	ws, err := s.slackChannels.WorkspaceOf(r.Context(), c.org)
	if err != nil {
		writeError(w, err)
		return
	}
	channels, err := s.slackChannels.All(r.Context(), ws, c.user.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	bots, err := s.slackChannels.Bots(r.Context(), channelIDs(channels))
	if err != nil {
		writeError(w, err)
		return
	}
	if !only.IsZero() {
		channels = slices.DeleteFunc(channels, func(ch slackapp.Seen) bool {
			return !slices.ContainsFunc(bots[ch.ID], func(b slackapp.ChannelBot) bool { return b.Bot == only })
		})
	}
	// The place in the list is the ID alone: a token can be logged, and a
	// private channel's name may not be.
	slices.SortFunc(channels, byLabel)
	if at := page.After.ID; at != "" {
		i := slices.IndexFunc(channels, func(ch slackapp.Seen) bool { return ch.ID.String() == at })
		if i < 0 {
			writeError(w, listfilter.ErrToken)
			return
		}
		channels = channels[i+1:]
	}
	channels, next := listfilter.Cut(channels, page, func(ch slackapp.Seen) listfilter.Cursor {
		return listfilter.Cursor{ID: ch.ID.String()}
	})
	out, err := s.slackChannelsToAPI(r, c, ws, channels, bots)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.SlackChannelList{Channels: out, NextPageToken: next})
}

// byLabel orders channels by name, and after them those with none.
func byLabel(a, b slackapp.Seen) int {
	if (a.Label.Name == "") != (b.Label.Name == "") {
		if a.Label.Name == "" {
			return 1
		}
		return -1
	}
	return cmp.Or(strings.Compare(strings.ToLower(a.Label.Name), strings.ToLower(b.Label.Name)), strings.Compare(a.ID.String(), b.ID.String()))
}

func channelIDs(channels []slackapp.Seen) []uuid.UUID {
	out := make([]uuid.UUID, len(channels))
	for i, ch := range channels {
		out[i] = ch.ID
	}
	return out
}

// slackChannelsReader admits a person who may configure the bot, or without
// one, who may change the organization, or configure any bot of it that was
// given a connection.
func (s *Server) slackChannelsReader(r *http.Request, orgSlug apigen.Org, botParam *string) (*caller, grn.GRN, error) {
	u, err := s.inPerson(r)
	if err != nil {
		return nil, grn.GRN{}, err
	}
	if botParam != nil && *botParam != "" {
		only, err := slackBot(orgSlug, *botParam)
		if err != nil {
			return nil, grn.GRN{}, err
		}
		c, err := s.authorizedCaller(r, orgGRN(orgSlug), only, u, org.ActionBotConfigure)
		return c, only, err
	}
	c, err := s.callerIn(r, orgGRN(orgSlug), u)
	if err != nil {
		return nil, grn.GRN{}, err
	}
	probe := r.WithContext(policydecision.AsProbe(r.Context()))
	for _, action := range []string{org.ActionBotConfigure, org.ActionOrgUpdate} {
		may, err := s.allows(probe, c, c.org, action)
		if err != nil || may {
			return c, grn.GRN{}, err
		}
	}
	if s.connections != nil {
		given, err := s.connections.GivenBots(r.Context(), c.org)
		if err != nil {
			return nil, grn.GRN{}, err
		}
		asked := map[grn.GRN]bool{}
		var bots []grn.GRN
		for _, of := range given {
			for _, g := range of {
				if !asked[g.Bot] {
					asked[g.Bot] = true
					bots = append(bots, g.Bot)
				}
			}
		}
		theirs, err := visible(s, r, c, org.ActionBotConfigure, bots, func(b grn.GRN) grn.GRN { return b })
		if err != nil || len(theirs) > 0 {
			return c, grn.GRN{}, err
		}
	}
	return nil, grn.GRN{}, s.authorize(r, c.org, u, org.ActionBotConfigure)
}

// inPerson is who is signed in, where it is a person.
func (s *Server) inPerson(r *http.Request) (*user.User, error) {
	u, err := s.currentUser(r)
	if err == nil && !u.InPerson() {
		err = errSlackByPerson
	}
	return u, err
}

// slackBot is the bot of the organization that g names.
func slackBot(orgSlug apigen.Org, g string) (grn.GRN, error) {
	out, err := grn.Parse(g)
	if err != nil || out != botGRN(orgSlug, out.Identifier) {
		return grn.GRN{}, errSlackBot
	}
	return out, nil
}

// GiveBotSlackChannel lets a bot be called in a channel, and post there.
func (s *Server) GiveBotSlackChannel(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, channel apigen.SlackChannelID, botSlug apigen.BotSlug) {
	given, person, err := s.botSetting(r, orgSlug, botSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	ws, ch, err := s.openSlackChannel(r, orgSlug, channel, person)
	if err == nil {
		err = s.slackChannels.Give(r.Context(), slackapp.Giving{Workspace: ws, Channel: ch.ID, Bot: given})
	}
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeSlackChannel(w, r, ws, ch)
}

// openSlackChannel is a channel that by may change the use of.
func (s *Server) openSlackChannel(r *http.Request, orgSlug apigen.Org, channel apigen.SlackChannelID, by grn.GRN) (slackapp.Workspace, slackapp.Seen, error) {
	id, err := uuid.Parse(channel)
	if err != nil || s.slackChannels == nil {
		return slackapp.Workspace{}, slackapp.Seen{}, slackapp.ErrNoChannel
	}
	ws, err := s.slackChannels.WorkspaceOf(r.Context(), orgGRN(orgSlug))
	if errors.Is(err, slackapp.ErrNotConnected) {
		err = slackapp.ErrNoChannel
	}
	if err != nil {
		return slackapp.Workspace{}, slackapp.Seen{}, err
	}
	ch, err := s.slackChannels.Open(r.Context(), ws, id, by)
	return ws, ch, err
}

// TakeBotSlackChannel takes a channel from a bot.
func (s *Server) TakeBotSlackChannel(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, channel apigen.SlackChannelID, botSlug apigen.BotSlug) {
	from, _, err := s.botSetting(r, orgSlug, botSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	// An ID that is none is a channel the bot does not have.
	if id, err := uuid.Parse(channel); err == nil && s.slackChannels != nil {
		if err := s.slackChannels.Take(r.Context(), orgGRN(orgSlug), id, from); err != nil {
			writeError(w, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// SetSlackChannelUnnamed picks which bot answers a call that names none.
func (s *Server) SetSlackChannelUnnamed(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, channel apigen.SlackChannelID) {
	u, err := s.byHand(r, errSlackByPerson)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.SlackChannelUnnamed
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	var to grn.GRN
	if body.Bot != nil {
		if to, err = slackBot(orgSlug, *body.Bot); err == nil {
			err = s.authorizeOn(r, orgGRN(orgSlug), to, u, org.ActionBotConfigure)
		}
	} else {
		_, _, err = s.slackChannelsReader(r, orgSlug, nil)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	ws, ch, err := s.openSlackChannel(r, orgSlug, channel, u.GRN)
	if err != nil {
		writeError(w, err)
		return
	}
	bots, err := s.slackChannels.Bots(r.Context(), []uuid.UUID{ch.ID})
	if err != nil {
		writeError(w, err)
		return
	}
	// Who answers now may change between being asked about and being put out
	// of its place, and is then asked about again.
	had, done := slackapp.Unnamed(bots[ch.ID]), false
	for range pickTries {
		if !had.IsZero() && had != to {
			if err := s.authorizeOn(r, orgGRN(orgSlug), had, u, org.ActionBotConfigure); err != nil {
				writeError(w, err)
				return
			}
		}
		if had, done, err = s.slackChannels.Pick(r.Context(), ws.Org, ch.ID, to, had); err != nil {
			writeError(w, err)
			return
		}
		if done {
			s.writeSlackChannel(w, r, ws, ch)
			return
		}
	}
	writeError(w, errPickMoving)
}

// writeSlackChannel answers ch as it now stands.
func (s *Server) writeSlackChannel(w http.ResponseWriter, r *http.Request, ws slackapp.Workspace, ch slackapp.Seen) {
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	c, err := s.callerIn(r, ws.Org, u)
	if err != nil {
		writeError(w, err)
		return
	}
	bots, err := s.slackChannels.Bots(r.Context(), []uuid.UUID{ch.ID})
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.slackChannelsToAPI(r, c, ws, []slackapp.Seen{ch}, bots)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out[0])
}

// slackChannelsToAPI draws channels for c, each with those of its bots that
// c may read.
func (s *Server) slackChannelsToAPI(r *http.Request, c *caller, ws slackapp.Workspace, channels []slackapp.Seen, bots map[uuid.UUID][]slackapp.ChannelBot) ([]apigen.SlackChannel, error) {
	var all []grn.GRN
	met := map[grn.GRN]bool{}
	for _, ch := range channels {
		for _, b := range bots[ch.ID] {
			if !met[b.Bot] {
				met[b.Bot] = true
				all = append(all, b.Bot)
			}
		}
	}
	itself := func(b grn.GRN) grn.GRN { return b }
	readable, err := visible(s, r, c, org.ActionBotRead, all, itself)
	if err != nil {
		return nil, err
	}
	theirs, err := visible(s, r, c, org.ActionBotConfigure, readable, itself)
	if err != nil {
		return nil, err
	}
	out := make([]apigen.SlackChannel, len(channels))
	for i, ch := range channels {
		drawn := apigen.SlackChannel{Id: ch.ID.String(), Bots: []apigen.SlackChannelBot{}, MayGive: ch.Closed == "", WhyNot: optional(string(ch.Closed)),
			Channel: apigen.SlackChannelLabel{Private: ch.Label.Private, Name: optional(ch.Label.Name)}}
		unnamed := slackapp.Unnamed(bots[ch.ID])
		shown := slices.DeleteFunc(slices.Clone(bots[ch.ID]), func(b slackapp.ChannelBot) bool { return !slices.Contains(readable, b.Bot) })
		slices.SortFunc(shown, func(a, b slackapp.ChannelBot) int {
			return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.Bot.String(), b.Bot.String()))
		})
		// A private channel has a name for who is in it alone.
		owners := map[grn.GRN]bool{}
		if ch.Label.Private && ch.Label.Name != "" {
			if owners, err = s.slackChannels.OwnersIn(r.Context(), ws, ch, shown); err != nil {
				return nil, err
			}
		}
		for _, b := range shown {
			p := apigen.SlackChannelBot{Bot: apigen.TaskPerson{Id: b.Bot.String(), Name: b.Name, Bot: true, Look: lookToAPI(b.Look)},
				MayChange: slices.Contains(theirs, b.Bot)}
			in, asked := owners[b.Owner]
			switch {
			case b.Off:
				p.Unusable = optional(unusableOff)
			case !b.Connected:
				p.Unusable = optional(unusableNotGiven)
			case asked && !in:
				p.Unusable = optional(unusableOwnerNotIn)
			}
			drawn.Bots = append(drawn.Bots, p)
			if b.Bot == unnamed {
				drawn.Unnamed = optional(b.Bot.String())
			}
		}
		out[i] = drawn
	}
	return out, nil
}
