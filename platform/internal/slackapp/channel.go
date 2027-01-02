package slackapp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam/lib/grn"
)

// Channel is a channel of a workspace.
type Channel struct {
	// ID is garam's own, and Slack is Slack's.
	ID    uuid.UUID
	Slack string
	Facts
	// ReadAt is when Slack answered the facts, zero where none are kept.
	ReadAt time.Time
}

// Facts is what Slack says a channel is. What it leaves out is read as the
// narrower one.
type Facts struct {
	Private bool
	// Outside is that another company is in it, or was asked to be.
	Outside bool
	// AppIn is that garam's app is in it.
	AppIn bool
	// Name is a public channel's, and empty for any other.
	Name string
}

// Given is a channel as a bot was given it.
type Given struct {
	Channel
	Workspace Workspace
	// OutsideWhenGiven is that another company was in it then, which who
	// gave it was told.
	OutsideWhenGiven bool
}

// Label is a channel as its reader may see it. The name is empty where they
// are told only that it is a private one.
type Label struct {
	Private bool
	Name    string
}

// Person is a member's account in the workspace, and the private channels
// Slack said at RoomsAt that it shares with the app.
type Person struct {
	SlackUser string
	Rooms     []string
	RoomsAt   time.Time
}

// Face is how a bot's posts show it. Owner is who registered it, zero for a
// bot of the organization's own.
type Face struct {
	Name  string
	Look  botlook.Look
	Owner grn.GRN
}

// ChannelStore keeps the channels, and for AnswerKept what Slack answered.
type ChannelStore interface {
	// WorkspaceOf answers the organization's workspace, or ErrNotConnected.
	WorkspaceOf(ctx context.Context, org grn.GRN) (Workspace, error)
	// Given answers the channels the bot was given.
	Given(ctx context.Context, org, bot grn.GRN) ([]Given, error)
	// Channels answers those of ids that are of the workspace.
	Channels(ctx context.Context, w Workspace, ids []uuid.UUID) ([]Channel, error)
	// Used answers the channels of the workspace that a bot was given.
	Used(ctx context.Context, w Workspace) ([]Channel, error)
	// Found keeps channels that Slack answered, all read at one time, and
	// answers them with their IDs, which each that is new gets.
	Found(ctx context.Context, w Workspace, channels []Channel) ([]Channel, error)
	// Bots answers the bots of each of the channels.
	Bots(ctx context.Context, channels []uuid.UUID) (map[uuid.UUID][]ChannelBot, error)
	// Give gives a bot a channel, and where it is the second there leaves
	// the first picked. It answers ErrBotNotGiven for a bot without the
	// connection, and ErrBotOnComputer for one on its owner's computer.
	Give(ctx context.Context, g Giving) error
	// Take takes a channel of the organization from a bot.
	Take(ctx context.Context, org grn.GRN, channel uuid.UUID, bot grn.GRN) error
	// Pick picks the bot that answers a call that names none, or none with
	// the zero one, where the one that does now is had. Otherwise it picks
	// nothing and answers who that is and false. It answers ErrBotNotGiven
	// for a bot without the channel.
	Pick(ctx context.Context, org grn.GRN, channel uuid.UUID, bot, had grn.GRN) (grn.GRN, bool, error)
	// KeepChannels keeps what Slack answered of channels at their ReadAt.
	KeepChannels(ctx context.Context, channels []Channel) error
	// Person answers a linked member's account, or false where they have
	// none.
	Person(ctx context.Context, org, user grn.GRN) (Person, bool, error)
	// KeepRooms keeps the private channels of an account of the workspace.
	KeepRooms(ctx context.Context, w Workspace, p Person) error
	// Forget deletes what Slack answered before before.
	Forget(ctx context.Context, before time.Time) error
	// Face answers how the bot is shown.
	Face(ctx context.Context, org, bot grn.GRN) (Face, error)
	// TakeTurn takes the next second in which a post may go to the channel,
	// and answers how long until it, or false where that is not within.
	TakeTurn(ctx context.Context, id uuid.UUID, within time.Duration) (time.Duration, bool, error)
	// HoldBack keeps every post from the channel for held.
	HoldBack(ctx context.Context, id uuid.UUID, held time.Duration) error
	// Picture answers the address of look in the workspace, 128 random bits
	// that it makes the first time.
	Picture(ctx context.Context, w Workspace, look botlook.Look) ([]byte, error)
	// PictureAt answers the look at an address, or false.
	PictureAt(ctx context.Context, id []byte) (botlook.Look, bool, error)
}

// ChannelMethods are the addresses of Slack's methods that answer what a
// channel is, which channels the app shares with a person, or is in, and who
// a person is.
type ChannelMethods struct{ Info, List, Person string }

// SlackChannelMethods are Slack's (docs.slack.dev/reference/methods/conversations.info,
// /users.conversations and /users.info, read 2027-01-01).
var SlackChannelMethods = ChannelMethods{
	Info:   "https://slack.com/api/conversations.info",
	List:   "https://slack.com/api/users.conversations",
	Person: "https://slack.com/api/users.info",
}

// ChannelsConfig is what Channels are made with.
type ChannelsConfig struct {
	Store   ChannelStore
	Methods ChannelMethods
	// Client is nil for one of this package's own.
	Client *http.Client
	// Token answers the app's own token in a workspace.
	Token func(ctx context.Context, w Workspace) (string, error)
	// Ended is told that Slack ended the app in a workspace.
	Ended  func(ctx context.Context, w Workspace) error
	Logger *slog.Logger
	Now    func() time.Time
}

// Channels answers what the channels of a workspace are, and is the one way
// a channel's name leaves garam (ADR-0478 decision 14).
type Channels struct {
	ChannelStore
	cfg     ChannelsConfig
	silence silence
}

// silence is the questions that Slack gave no answer to, each until it may
// be put again. It is one process's own: another asks for itself.
type silence struct {
	mu    sync.Mutex
	until map[string]time.Time
}

const (
	// silenceKept is how long a question with no answer is not put again.
	silenceKept = 10 * time.Second
	// maxSilence is how many such questions are held at once. One past them
	// is put again.
	maxSilence = 10_000
)

// errSilent is the answer to a question that had none a moment ago.
var errSilent = errors.New("slack did not answer this a moment ago, so it is not asked again yet")

func (s *silence) holds(question string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return now.Before(s.until[question])
}

func (s *silence) hold(question string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.until, func(_ string, until time.Time) bool { return !now.Before(until) })
	if len(s.until) < maxSilence {
		s.until[question] = now.Add(silenceKept)
	}
}

// once puts a question about w to Slack by ask, unless it had no answer a
// moment ago. One whose asker went away is no answer that did not come.
func (c *Channels) once(w Workspace, question string, ask func() error) error {
	question = strings.Join([]string{w.Team, w.InstalledAt.String(), question}, "\x00")
	if c.silence.holds(question, c.cfg.Now()) {
		return errSilent
	}
	err := ask()
	if err != nil && !errors.Is(err, context.Canceled) {
		c.silence.hold(question, c.cfg.Now())
	}
	return err
}

// NewChannels makes Channels.
func NewChannels(cfg ChannelsConfig) *Channels {
	cfg.Client = bounded(cfg.Client)
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Channels{ChannelStore: cfg.Store, cfg: cfg, silence: silence{until: map[string]time.Time{}}}
}

const (
	// labelsWithin bounds what a screen waits for the names of channels.
	labelsWithin = 5 * time.Second
	// listPage is how many channels Slack answers at once at most, and
	// maxListPages ends the paging far past what one app is in.
	listPage     = 999
	maxListPages = 20
)

// slackChannel is a channel as Slack writes one.
type slackChannel struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Private        *bool  `json:"is_private"`
	Outside        *bool  `json:"is_ext_shared"`
	PendingOutside bool   `json:"is_pending_ext_shared"`
	Member         *bool  `json:"is_member"`
}

// facts reads c, whose app is in it where in or Slack says so.
func (c slackChannel) facts(in bool) Facts {
	out := Facts{Private: c.Private == nil || *c.Private, Outside: c.Outside == nil || *c.Outside || c.PendingOutside,
		AppIn: in || c.Member != nil && *c.Member}
	if !out.Private {
		out.Name = c.Name
	}
	return out
}

// FactsOf answers what ch is now, as Slack said a minute ago at most. An
// error is no answer, which each caller reads as the narrower one.
func (c *Channels) FactsOf(ctx context.Context, w Workspace, ch Channel) (Facts, error) {
	now := c.cfg.Now()
	if now.Before(ch.ReadAt.Add(AnswerKept)) {
		return ch.Facts, nil
	}
	if err := c.once(w, "channel "+ch.Slack, func() (err error) {
		ch.Facts, err = c.askFacts(ctx, w, ch.Slack)
		return err
	}); err != nil {
		return Facts{}, err
	}
	ch.ReadAt = now
	c.keep(ctx, w, []Channel{ch})
	return ch.Facts, nil
}

func (c *Channels) askFacts(ctx context.Context, w Workspace, channel string) (Facts, error) {
	var answer struct {
		Channel slackChannel `json:"channel"`
	}
	refused, err := c.Ask(ctx, w, c.cfg.Methods.Info, url.Values{"channel": {channel}}, &answer)
	switch {
	case err != nil:
		return Facts{}, err
	case refused == "channel_not_found":
		// A private channel the app is not in any more is answered so.
		return Facts{Private: true, Outside: true}, nil
	case refused != "":
		return Facts{}, fmt.Errorf("slack refused a channel: %s", Word(refused))
	case answer.Channel.ID != channel:
		return Facts{}, errors.New("slack answered another channel")
	}
	return answer.Channel.facts(false), nil
}

// keep keeps what Slack answered of channels. What is not kept is asked
// again.
func (c *Channels) keep(ctx context.Context, w Workspace, channels []Channel) {
	if err := c.KeepChannels(ctx, channels); err != nil {
		c.cfg.Logger.WarnContext(ctx, "what Slack answered of its channels was not kept",
			slog.String("org", w.Org.String()), slog.String("error", err.Error()))
	}
}

// IsIn reports whether the member's linked account is in the private channel
// ch, as Slack said a minute ago at most. No link and no answer are no.
func (c *Channels) IsIn(ctx context.Context, w Workspace, ch Channel, member grn.GRN) (bool, error) {
	p, linked, err := c.Person(ctx, w.Org, member)
	if err != nil || !linked {
		return false, err
	}
	if c.cfg.Now().Before(p.RoomsAt.Add(AnswerKept)) {
		return slices.Contains(p.Rooms, ch.Slack), nil
	}
	rooms, err := c.rooms(ctx, w, p.SlackUser)
	if err != nil {
		c.unanswered(ctx, w, err)
		return false, nil
	}
	_, in := rooms[ch.Slack]
	return in, nil
}

// rooms answers the private channels the account shares with the app, with
// their names, which nothing keeps.
func (c *Channels) rooms(ctx context.Context, w Workspace, slackUser string) (map[string]string, error) {
	now := c.cfg.Now()
	found, err := c.list(ctx, w, url.Values{"user": {slackUser}, "types": {"private_channel"}})
	if err != nil {
		return nil, err
	}
	p := Person{SlackUser: slackUser, Rooms: []string{}, RoomsAt: now}
	out := make(map[string]string, len(found))
	for _, ch := range found {
		p.Rooms = append(p.Rooms, ch.ID)
		out[ch.ID] = ch.Name
	}
	if err := c.KeepRooms(ctx, w, p); err != nil {
		c.cfg.Logger.WarnContext(ctx, "which Slack channels a member is in was not kept",
			slog.String("org", w.Org.String()), slog.String("error", err.Error()))
	}
	return out, nil
}

// list answers every channel users.conversations has for form.
func (c *Channels) list(ctx context.Context, w Workspace, form url.Values) ([]slackChannel, error) {
	var out []slackChannel
	err := c.once(w, "channels of "+form.Get("user"), func() (err error) {
		out, err = c.askList(ctx, w, form)
		return err
	})
	return out, err
}

func (c *Channels) askList(ctx context.Context, w Workspace, form url.Values) ([]slackChannel, error) {
	form.Set("limit", strconv.Itoa(listPage))
	var out []slackChannel
	for range maxListPages {
		var answer struct {
			Channels []slackChannel `json:"channels"`
			Next     struct {
				Cursor string `json:"next_cursor"`
			} `json:"response_metadata"`
		}
		refused, err := c.Ask(ctx, w, c.cfg.Methods.List, form, &answer)
		if err != nil {
			return nil, err
		}
		if refused != "" {
			return nil, fmt.Errorf("slack refused its channels: %s", Word(refused))
		}
		out = append(out, answer.Channels...)
		if answer.Next.Cursor == "" {
			return out, nil
		}
		form.Set("cursor", answer.Next.Cursor)
	}
	return nil, errors.New("slack's channels have no end")
}

// Labels answers channels of w as they are shown to somebody who reads for
// every one of readers, in their order: a private channel has its name where
// Slack says now that each of them is in it. Nobody to read for, a reader
// with no link, and an answer that did not come leave it "a private one".
func (c *Channels) Labels(ctx context.Context, w Workspace, channels []Channel, readers []grn.GRN) []Label {
	ctx, cancel := context.WithTimeout(ctx, labelsWithin)
	defer cancel()
	channels = c.fresh(ctx, w, channels)
	out := make([]Label, len(channels))
	hidden := false
	for i, ch := range channels {
		out[i] = Label{Private: ch.Private || ch.ReadAt.IsZero(), Name: ch.Name}
		if out[i].Private {
			out[i].Name = ""
			hidden = hidden || !ch.ReadAt.IsZero()
		}
	}
	if !hidden || len(readers) == 0 {
		return out
	}
	var shared map[string]string
	for i, reader := range readers {
		p, linked, err := c.Person(ctx, w.Org, reader)
		if err != nil || !linked {
			c.unanswered(ctx, w, err)
			return out
		}
		rooms, err := c.rooms(ctx, w, p.SlackUser)
		if err != nil {
			c.unanswered(ctx, w, err)
			return out
		}
		if i == 0 {
			shared = rooms
			continue
		}
		for id := range shared {
			if _, in := rooms[id]; !in {
				delete(shared, id)
			}
		}
	}
	for i, ch := range channels {
		if out[i].Private && !ch.ReadAt.IsZero() {
			out[i].Name = shared[ch.Slack]
		}
	}
	return out
}

// fresh answers channels with what Slack said of each a minute ago at most.
// One it did not answer for has no ReadAt.
func (c *Channels) fresh(ctx context.Context, w Workspace, channels []Channel) []Channel {
	now := c.cfg.Now()
	out := slices.Clone(channels)
	var stale []int
	for i, ch := range out {
		if !now.Before(ch.ReadAt.Add(AnswerKept)) {
			stale = append(stale, i)
		}
	}
	switch len(stale) {
	case 0:
		return out
	case 1:
		ch := &out[stale[0]]
		facts, err := c.FactsOf(ctx, w, *ch)
		ch.Facts, ch.ReadAt = facts, now
		if err != nil {
			ch.ReadAt = time.Time{}
			c.unanswered(ctx, w, err)
		}
		return out
	}
	found, err := c.list(ctx, w, url.Values{"types": {"public_channel,private_channel"}})
	if err != nil {
		c.unanswered(ctx, w, err)
		for _, i := range stale {
			out[i].Facts, out[i].ReadAt = Facts{}, time.Time{}
		}
		return out
	}
	in := make(map[string]slackChannel, len(found))
	for _, ch := range found {
		in[ch.ID] = ch
	}
	kept := make([]Channel, 0, len(stale))
	for _, i := range stale {
		// A channel the app is not in is not among these, and what it is
		// cannot be said.
		out[i].Facts, out[i].ReadAt = Facts{Private: true, Outside: true}, now
		if ch, ok := in[out[i].Slack]; ok {
			out[i].Facts = ch.facts(true)
		}
		kept = append(kept, out[i])
	}
	c.keep(ctx, w, kept)
	return out
}

// LabelsFor is Labels of the channels of the organization's workspace with
// those IDs, for one member. An ID that is no channel there has none.
func (c *Channels) LabelsFor(ctx context.Context, org, reader grn.GRN, ids []uuid.UUID) (map[uuid.UUID]Label, error) {
	out := map[uuid.UUID]Label{}
	if len(ids) == 0 {
		return out, nil
	}
	w, err := c.WorkspaceOf(ctx, org)
	if errors.Is(err, ErrNotConnected) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	channels, err := c.Channels(ctx, w, ids)
	if err != nil {
		return nil, err
	}
	for i, l := range c.Labels(ctx, w, channels, []grn.GRN{reader}) {
		out[channels[i].ID] = l
	}
	return out, nil
}

// unanswered logs that Slack did not say something of w, and no word of it.
func (c *Channels) unanswered(ctx context.Context, w Workspace, err error) {
	if err != nil {
		c.cfg.Logger.WarnContext(ctx, "Slack did not say what its channels are", slog.String("org", w.Org.String()),
			slog.String("error", err.Error()))
	}
}

// Ask asks one of Slack's methods as the app in w, and answers the code it
// refused with, empty where it answered out.
func (c *Channels) Ask(ctx context.Context, w Workspace, method string, form url.Values, out any) (string, error) {
	token, err := c.cfg.Token(ctx, w)
	if err != nil {
		return "", err
	}
	var raw json.RawMessage
	if err := ask(ctx, c.cfg.Client, method, form, func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+token)
	}, &raw); err != nil {
		return "", err
	}
	var says struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(raw, &says); err != nil {
		return "", err
	}
	if says.OK {
		return "", json.Unmarshal(raw, out)
	}
	if AppEnded(says.Error) {
		return "", errors.Join(errAppEnded, c.EndedIn(ctx, w))
	}
	// Never empty, which would say that it answered.
	return cmp.Or(says.Error, "nothing"), nil
}

// EndedIn ends the connection of w, which Slack said the app is not in any
// more.
func (c *Channels) EndedIn(ctx context.Context, w Workspace) error {
	return c.cfg.Ended(context.WithoutCancel(ctx), w)
}

// Sweep forgets what Slack answered longer ago than it is taken for, every
// until ctx is done. A failure is handed to warn.
func (c *Channels) Sweep(ctx context.Context, every time.Duration, warn func(error)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if err := c.Forget(ctx, c.cfg.Now().Add(-AnswerKept)); err != nil && ctx.Err() == nil {
			warn(err)
		}
	}
}
