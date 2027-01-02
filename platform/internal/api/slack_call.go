package api

import (
	"bytes"
	"context"
	"maps"
	"net/http"
	"slices"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/slackapp"
	"github.com/garamsh/garam-server/platform/internal/slackapp/call"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// SlackCalls are the calls of bots from Slack, as somebody reads them
// (ADR-0478 decisions 12 and 13).
type SlackCalls interface {
	Listed(ctx context.Context, org, bot grn.GRN, l call.Listing) ([]call.Call, int, error)
	ChannelsOf(ctx context.Context, org grn.GRN, runs []string) (map[string]uuid.UUID, error)
}

// WithSlackCalls lists the calls of calls to who may read them. Without it
// no list has one.
func (s *Server) WithSlackCalls(calls SlackCalls) *Server {
	s.slackCalls = calls
	return s
}

// slackListing is who a list of a bot's calls is for, and false where it has
// none. A run that is no call's, and a place that does not say by forgets
// that it deletes what it was told (garam ADR-0485 decision 12), are answered
// a list without them.
func slackListing(r *http.Request, owner *user.User) (call.Listing, bool) {
	if at := forRun(r); at != nil {
		return call.Listing{Run: at.run.ID}, at.run.Kind == botrun.KindSlack
	}
	if owner == nil || !owner.InPerson() || r.URL.Query().Get("forgets") != "true" {
		return call.Listing{}, false
	}
	return call.Listing{Reader: owner.GRN}, true
}

// slackInboxIn reads the calls among the rows of c's Inbox, where c is a bot
// and owner who reads it in person, nil for anyone else.
func (s *Server) slackInboxIn(r *http.Request, c *caller, orgName string, owner *user.User, a inboxAsk, after *task.Place) (inboxPart, error) {
	l, told := slackListing(r, owner)
	if s.slackCalls == nil || !told {
		return inboxPart{}, nil
	}
	l.Done, l.Unread, l.Started, l.Link, l.Max, l.PerLink = a.done, a.unread, a.started, a.link, a.size+1, inboxPerLink+1
	if after != nil {
		id, err := uuid.Parse(after.ID)
		if err != nil {
			return inboxPart{}, listfilter.ErrToken
		}
		l.After, l.AfterRow = after.At, id
	}
	calls, unread, err := s.slackCalls.Listed(r.Context(), c.org, c.user.GRN, l)
	if err != nil {
		return inboxPart{}, err
	}
	whole, err := s.slackWhole(r, c, l, calls)
	if err != nil {
		return inboxPart{}, err
	}
	part := inboxPart{unread: unread}
	of := map[string]int{}
	for _, called := range calls {
		link := called.Link
		if a.link != "" {
			link = called.Row.String()
		}
		i, had := of[link]
		if !had {
			i = len(part.entries)
			of[link] = i
			part.entries = append(part.entries, inboxEntry{
				place: task.Place{At: called.At, ID: called.Row.String()}, link: called.Link,
			})
		}
		if e := &part.entries[i]; len(e.rows) == inboxPerLink {
			e.more = true
		} else {
			e.rows = append(e.rows, inboxDrawn{InboxRow: whole.row(c.org.Identifier, orgName, called), unstarted: !called.Started})
		}
	}
	return part, nil
}

// slackOfRuns says of runs of calls that a made where each was called.
func (s *Server) slackOfRuns(r *http.Request, a runsAsked, runs []string) (map[string]*apigen.SlackCall, error) {
	if len(runs) == 0 || s.slackCalls == nil || s.slackChannels == nil {
		return nil, nil
	}
	channels, err := s.slackCalls.ChannelsOf(r.Context(), a.c.org, runs)
	if err != nil {
		return nil, err
	}
	ids := slices.DeleteFunc(slices.Collect(maps.Values(channels)), func(id uuid.UUID) bool { return id == uuid.Nil })
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	var v slackViewing
	if v.labels, err = s.slackChannels.LabelsFor(r.Context(), a.c.org, a.viewer.Who, slices.Compact(ids)); err != nil {
		return nil, err
	}
	out := make(map[string]*apigen.SlackCall, len(channels))
	for run, id := range channels {
		out[run] = &apigen.SlackCall{Channel: v.channel(id)}
	}
	return out, nil
}

// slackViewing is what one reader is told of the calls they are told whole.
type slackViewing struct {
	inboxViewing
	labels map[uuid.UUID]slackapp.Label
	// texts are what was typed, by the call and the place among its
	// messages.
	texts map[uuid.UUID][]string
	told  map[uuid.UUID]bool
}

func (s *Server) slackWhole(r *http.Request, c *caller, l call.Listing, calls []call.Call) (slackViewing, error) {
	out := slackViewing{texts: map[uuid.UUID][]string{}, told: map[uuid.UUID]bool{}}
	var people []string
	var channels []uuid.UUID
	var reader grn.GRN
	for _, called := range calls {
		if !l.Whole(called) {
			continue
		}
		// A run has one call, and who made it is who it reads for.
		reader = called.Caller
		out.told[called.ID] = true
		people = append(people, called.Caller.String())
		for _, m := range called.Messages {
			people = append(people, m.Who.String())
		}
		if called.Channel != uuid.Nil {
			channels = append(channels, called.Channel)
		}
	}
	if len(out.told) == 0 {
		return out, nil
	}
	v, err := s.taskViewing(r, c, people)
	if err != nil {
		return out, err
	}
	members, err := s.tasks.ActiveOf(r.Context(), c.org, people)
	if err != nil {
		return out, err
	}
	out.inboxViewing = inboxViewing{taskViewing: v, org: c.org.Identifier, members: members}
	if s.slackChannels == nil {
		return out, nil
	}
	if out.labels, err = s.slackChannels.LabelsFor(r.Context(), c.org, reader, channels); err != nil {
		return out, err
	}
	out.texts = s.readableCalls(r.Context(), reader, calls, out.told)
	return out, nil
}

// readableCalls answers what was typed in the calls that are told, as reader
// may read it.
func (s *Server) readableCalls(ctx context.Context, reader grn.GRN, calls []call.Call, told map[uuid.UUID]bool) map[uuid.UUID][]string {
	out := map[uuid.UUID][]string{}
	in := map[slackapp.Workspace][]call.Call{}
	for _, c := range calls {
		if told[c.ID] && len(c.Messages) > 0 {
			in[c.Workspace] = append(in[c.Workspace], c)
		}
	}
	for w, said := range in {
		var texts []string
		for _, c := range said {
			for _, m := range c.Messages {
				texts = append(texts, m.Text)
			}
		}
		texts = s.slackChannels.Readable(ctx, w, texts, []grn.GRN{reader})
		for _, c := range said {
			out[c.ID], texts = texts[:len(c.Messages)], texts[len(c.Messages):]
		}
	}
	return out
}

// row is the row of a call. To who is not told it whole it says that there
// was one, and when.
func (v slackViewing) row(org, orgName string, c call.Call) apigen.InboxRow {
	out := apigen.InboxRow{
		Id: c.Row.String(), Org: &org, OrgName: &orgName, At: c.At, Kind: apigen.InboxSlack, Link: c.Link,
		Of:   apigen.InboxSubject{Type: apigen.InboxOfSlackCall, Id: c.ID.String()},
		Turn: apigen.InboxTurnNone, Reply: apigen.InboxReplyNone, Preview: apigen.LinkPreviewHidden,
		Read: c.Read, Done: c.Done, Later: c.Later,
	}
	if !v.told[c.ID] {
		return out
	}
	said := apigen.SlackCall{Channel: v.channel(c.Channel)}
	out.Preview, out.Title, out.From = apigen.LinkPreviewRead, said.Channel.Name, v.sender(c.Caller.String())
	out.Slack = &said
	if c.NotGiven > 0 {
		said.NotGiven = &c.NotGiven
	}
	texts := v.texts[c.ID]
	if len(texts) == 0 {
		return out
	}
	messages := make([]apigen.SlackMessage, len(texts))
	for i, m := range c.Messages {
		from := v.person(m.Who.String())
		messages[i] = apigen.SlackMessage{Asks: m.Asks, At: m.At, From: &from, Text: texts[i]}
		if m.LeftOut {
			messages[i].LeftOut = &m.LeftOut
		}
		if m.Asks {
			out.Line = optional(inboxLine(texts[i]))
		}
	}
	said.Messages = &messages
	return out
}

func (v slackViewing) channel(id uuid.UUID) apigen.SlackChannelLabel {
	l, there := v.labels[id]
	return apigen.SlackChannelLabel{Private: l.Private || !there, Name: optional(l.Name)}
}
