package slackapp

import (
	"context"
	"net/url"

	"github.com/google/uuid"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The reasons of the refusals below.
const (
	ReasonNoChannel     = "slack_channel_not_found"
	ReasonChannelShared = "slack_channel_shared"
	ReasonNotGiven      = "slack_not_given"
)

var (
	// ErrNoChannel is a channel that is not there for who asks: none of the
	// workspace's, a private one they are not in, one the app is not in, and
	// one Slack did not answer for, which are not told from each other.
	ErrNoChannel = errorx.NewWithReason(errorx.KindNotFound, errorx.Reason{Code: ReasonNoChannel},
		"there is no such channel, or garam's app or you are not in it")
	// ErrChannelShared is a channel another company is in, or was asked to
	// be.
	ErrChannelShared = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonChannelShared},
		"the channel is shared with another company")
	// ErrBotNotGiven is a bot that was not given the connection, or the
	// channel.
	ErrBotNotGiven = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonNotGiven},
		"the bot was not given Slack, or this channel")
	// ErrBotOnComputer is a bot that runs on its owner's computer, where
	// nothing starts it on a call from Slack yet. The contract has no code
	// for it at the version in use.
	ErrBotOnComputer = errorx.New(errorx.KindFailedPrecondition,
		"a bot on its owner's computer cannot be called from Slack yet")
)

// Closed is why nobody who reads it can give a channel, as they are told.
type Closed string

// The reasons, in the order in which one is told where several hold.
const (
	ClosedNotInIt  Closed = "not_in_it"
	ClosedShared   Closed = "shared"
	ClosedLeft     Closed = "left"
	ClosedNoAnswer Closed = "no_answer"
)

// Seen is a channel as one reader sees it.
type Seen struct {
	ID    uuid.UUID
	Slack string
	Label Label
	// Left is that the app is not in it, as far as Slack said.
	Left bool
	// Closed is empty where the reader can give it to a bot.
	Closed Closed
}

// ChannelBot is a bot that was given a channel.
type ChannelBot struct {
	Channel uuid.UUID
	Bot     grn.GRN
	Face
	// Picked is that it was picked to answer a call that names none.
	Picked bool
	// Off is that the bot is switched off.
	Off bool
	// Connected is that it has the connection of Slack still.
	Connected bool
}

// Giving is a bot given a channel, by who was told whether another company is
// in it.
type Giving struct {
	Workspace Workspace
	Channel   uuid.UUID
	Bot       grn.GRN
	Outside   bool
}

// Unnamed answers which of a channel's bots a call that names none is for:
// the one that was picked, or the only one. It is zero where none is.
func Unnamed(bots []ChannelBot) grn.GRN {
	if len(bots) == 1 {
		return bots[0].Bot
	}
	for _, b := range bots {
		if b.Picked {
			return b.Bot
		}
	}
	return grn.GRN{}
}

// All answers, as the reader sees them, every channel the app is in and each
// one a bot was given that it has left.
func (c *Channels) All(ctx context.Context, w Workspace, reader grn.GRN) ([]Seen, error) {
	ctx, cancel := context.WithTimeout(ctx, labelsWithin)
	defer cancel()
	used, err := c.Used(ctx, w)
	if err != nil {
		return nil, err
	}
	now := c.cfg.Now()
	listed, err := c.list(ctx, w, url.Values{"types": {"public_channel,private_channel"}})
	if err != nil {
		c.unanswered(ctx, w, err)
		out := make([]Seen, len(used))
		for i, ch := range used {
			out[i] = Seen{ID: ch.ID, Slack: ch.Slack, Label: Label{Private: true}, Closed: ClosedNoAnswer}
		}
		return out, nil
	}
	found := make([]Channel, 0, len(listed))
	in := make(map[string]bool, len(listed))
	for _, ch := range listed {
		if !in[ch.ID] {
			found = append(found, Channel{Slack: ch.ID, Facts: ch.facts(true), ReadAt: now})
			in[ch.ID] = true
		}
	}
	if found, err = c.Found(ctx, w, found); err != nil {
		return nil, err
	}
	rooms := c.roomsOf(ctx, w, reader)
	out := make([]Seen, 0, len(found)+len(used))
	for _, ch := range found {
		out = append(out, seen(ch, nil, rooms))
	}
	for _, ch := range used {
		if !in[ch.Slack] {
			ch.Facts, err = c.FactsOf(ctx, w, ch)
			c.unanswered(ctx, w, err)
			out = append(out, seen(ch, err, rooms))
		}
	}
	return out, nil
}

// See answers the channel of that ID as the reader sees it, or ErrNoChannel
// where the workspace has none.
func (c *Channels) See(ctx context.Context, w Workspace, id uuid.UUID, reader grn.GRN) (Seen, error) {
	found, err := c.Channels(ctx, w, []uuid.UUID{id})
	if err != nil {
		return Seen{}, err
	}
	if len(found) == 0 {
		return Seen{}, ErrNoChannel
	}
	ch := found[0]
	ch.Facts, err = c.FactsOf(ctx, w, ch)
	c.unanswered(ctx, w, err)
	return seen(ch, err, c.roomsOf(ctx, w, reader)), nil
}

// Open answers the channel for a member who changes how it is used, which
// takes them to be in a private one and the app to be in any (ADR-0478
// decision 7): ErrNoChannel, and ErrChannelShared only to who would else have
// been let.
func (c *Channels) Open(ctx context.Context, w Workspace, id uuid.UUID, by grn.GRN) (Seen, error) {
	s, err := c.See(ctx, w, id, by)
	switch {
	case err != nil:
		return Seen{}, err
	case s.Closed == ClosedShared && !s.Left:
		return Seen{}, ErrChannelShared
	case s.Closed != "":
		return Seen{}, ErrNoChannel
	}
	return s, nil
}

// membership is the private channels a reader shares with the app, by Slack's
// IDs with their names.
type membership func() (map[string]string, error)

// roomsOf answers what rooms of the reader's own account are, asked once and
// only where it is needed. A reader with no link is in none.
func (c *Channels) roomsOf(ctx context.Context, w Workspace, reader grn.GRN) membership {
	asked := false
	var rooms map[string]string
	var failed error
	return func() (map[string]string, error) {
		if asked {
			return rooms, failed
		}
		asked = true
		p, linked, err := c.Person(ctx, w.Org, reader)
		if err == nil && linked {
			rooms, err = c.rooms(ctx, w, p.SlackUser)
		}
		c.unanswered(ctx, w, err)
		failed = err
		return rooms, failed
	}
}

// seen is ch as somebody in rooms sees it, where unanswered is why Slack did
// not say what it is.
func seen(ch Channel, unanswered error, rooms membership) Seen {
	out := Seen{ID: ch.ID, Slack: ch.Slack, Label: Label{Private: true}}
	if unanswered != nil {
		out.Closed = ClosedNoAnswer
		return out
	}
	if ch.Private {
		in, err := rooms()
		if err != nil {
			out.Closed = ClosedNoAnswer
			return out
		}
		name, is := in[ch.Slack]
		if !is {
			out.Closed = ClosedNotInIt
			return out
		}
		out.Label.Name = name
	} else {
		out.Label = Label{Name: ch.Name}
	}
	out.Left = !ch.AppIn
	switch {
	case ch.Outside:
		out.Closed = ClosedShared
	case out.Left:
		out.Closed = ClosedLeft
	}
	return out
}

// OwnersIn reports, for each of the bots that have an owner, whether that
// owner is in the private channel s. It is told to who is in it alone.
func (c *Channels) OwnersIn(ctx context.Context, w Workspace, s Seen, bots []ChannelBot) (map[grn.GRN]bool, error) {
	out := map[grn.GRN]bool{}
	for _, b := range bots {
		if _, asked := out[b.Owner]; b.Owner.IsZero() || asked {
			continue
		}
		in, err := c.IsIn(ctx, w, Channel{ID: s.ID, Slack: s.Slack}, b.Owner)
		if err != nil {
			return nil, err
		}
		out[b.Owner] = in
	}
	return out, nil
}
