package api

import (
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// The rows of the Inbox that are calls a bot asks of its connections
// (ADR-0477 decision 8). They are of no task, and are listed among the
// rows of tasks by when each came.

// botCalls are rows of the calls of one bot, the newest first: all of
// them that the page counts as one link, or with `link` one row.
type botCalls struct {
	bot  grn.GRN
	rows []connection.Asking
	more bool
}

// listedCalls are the rows of calls c's reader has, as a asks for them.
func (s *Server) listedCalls(r *http.Request, c *caller, a inboxAsk, after *task.Place) ([]botCalls, error) {
	// A bot's own rows say that it was answered. What is asked is read by
	// a person by hand, as getConnectionCall has it.
	own := c.user.GRN.ServiceType == "bot"
	if s.connectionAsks == nil || !own && !s.callsShown(r, c.user) {
		return nil, nil
	}
	l := connection.InboxListing{Done: a.done, Unread: a.unread, Started: a.started, Max: a.size + 1, PerBot: inboxPerLink + 1}
	if a.link != "" {
		g, err := grn.Parse(a.link)
		if err != nil || g != grn.New(c.org.Identifier, "bot", g.Identifier) {
			return nil, nil
		}
		l.Bot = g
	}
	if after != nil {
		id, err := uuid.Parse(after.ID)
		if err != nil {
			return nil, listfilter.ErrToken
		}
		l.After, l.AfterRow = after.At, id
	}
	rows, err := s.connectionAsks.Inbox(r.Context(), c.org, c.user.GRN, l)
	if err != nil {
		return nil, err
	}
	var bots []grn.GRN
	of := map[grn.GRN][]connection.InboxRow{}
	var out []botCalls
	for _, row := range rows {
		if !l.Bot.IsZero() {
			out = append(out, botCalls{bot: row.Bot, rows: []connection.Asking{{InboxRow: row}}})
			continue
		}
		if of[row.Bot] == nil {
			bots = append(bots, row.Bot)
		}
		of[row.Bot] = append(of[row.Bot], row)
	}
	for _, bot := range bots {
		g := botCalls{bot: bot, more: len(of[bot]) > inboxPerLink}
		for _, row := range of[bot][:min(len(of[bot]), inboxPerLink)] {
			g.rows = append(g.rows, connection.Asking{InboxRow: row})
		}
		out = append(out, g)
	}
	// A bot is told nothing of what was asked by its rows.
	if own {
		return out, nil
	}
	for i := range out {
		read := make([]connection.InboxRow, len(out[i].rows))
		for j, a := range out[i].rows {
			read[j] = a.InboxRow
		}
		if out[i].rows, err = s.connectionAsks.Asking(r.Context(), c.org, c.user.GRN, read); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// callsShown reports whether u's request is shown the calls asked of
// bots. Any other reader's lists are without them.
func (s *Server) callsShown(r *http.Request, u *user.User) bool {
	if !u.InPerson() {
		return false
	}
	_, err := s.byHand(r, errCallByPerson)
	return err == nil
}

// yourCalls counts the calls that wait for c's reader, neither put away
// nor put off: each open call is a line of its own (garam ADR-0499).
func (s *Server) yourCalls(r *http.Request, c *caller) (int, error) {
	if s.connectionAsks == nil || !s.callsShown(r, c.user) {
		return 0, nil
	}
	open, err := s.connectionAsks.Yours(r.Context(), c.org, c.user.GRN)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, row := range open {
		if !row.Done && (row.Later == nil || !row.Later.After(time.Now())) {
			count++
		}
	}
	return count, nil
}

// callWaits refuses putting away a row among ids whose call still waits
// for who's press.
func (s *Server) callWaits(r *http.Request, of grn.GRN, person grn.GRN, ids []string) error {
	if s.connectionAsks == nil {
		return nil
	}
	orgs := []grn.GRN{of}
	if of.IsZero() {
		var err error
		if orgs, err = s.tasks.InboxOrgs(r.Context(), person.String(), ids); err != nil {
			return err
		}
	}
	for _, o := range orgs {
		open, err := s.connectionAsks.Yours(r.Context(), o, person)
		if err != nil {
			return err
		}
		for _, row := range open {
			if slices.Contains(ids, row.ID.String()) {
				return task.ErrYourTurn
			}
		}
	}
	return nil
}

// isBot reports whether the reader is a bot, reading its own Inbox.
func (v inboxViewing) isBot() bool {
	g, err := grn.Parse(v.who)
	return err == nil && g.ServiceType == "bot"
}

// calls is the entry of one bot's rows of calls, placed by the newest.
func (v inboxViewing) calls(g botCalls) (inboxEntry, error) {
	first := g.rows[0]
	entry := inboxEntry{place: task.Place{At: first.At, ID: first.ID.String()}, link: g.bot.String(), more: g.more}
	for _, asking := range g.rows {
		row, err := v.call(asking)
		if err != nil {
			return entry, err
		}
		drawn := inboxDrawn{InboxRow: row, untold: true}
		if v.isBot() && asking.Notice == "" {
			// The row holds no word of anybody: what it bears is the mark
			// of the run that asked.
			drawn.unstarted, drawn.untold, drawn.outside = !asking.Started, false, asking.AskedOutside
			drawn.Kind, drawn.From = apigen.InboxEvent, v.sender(asking.Bot.String())
		}
		entry.rows = append(entry.rows, drawn)
	}
	return entry, nil
}

// notice is the row of what is told of a connection. It opens the bot.
func (v inboxViewing) notice(row connection.InboxRow) apigen.InboxRow {
	notice := apigen.InboxSubjectConnectionNotice(row.Notice)
	return apigen.InboxRow{
		Id: row.ID.String(), Org: &v.org, OrgName: &v.orgName, At: row.At, Kind: apigen.InboxEvent,
		Link: row.Bot.String(),
		Of: apigen.InboxSubject{Type: apigen.InboxOfConnectionNotice, Id: row.Call.String(),
			ConnectionNotice: &notice},
		From: v.sender(row.Bot.String()), Line: optional(row.Connection),
		Turn: apigen.InboxTurnNone, Reply: apigen.InboxReplyNone, Preview: apigen.LinkPreviewRead,
		Read: row.Read, Done: row.Done, Later: row.Later,
	}
}

// call is the row of a call. One its reader may no longer read says what
// came and when.
func (v inboxViewing) call(asking connection.Asking) (apigen.InboxRow, error) {
	if asking.Notice != "" {
		return v.notice(asking.InboxRow), nil
	}
	id := asking.Call.String()
	out := apigen.InboxRow{
		Id: asking.ID.String(), Org: &v.org, OrgName: &v.orgName, At: asking.At, Kind: apigen.InboxRequest,
		Link: connection.CallLink(asking.Bot, asking.Call), Of: apigen.InboxSubject{Type: apigen.InboxOfCall, Id: id},
		Turn: apigen.InboxTurnNone, Reply: apigen.InboxReplyNone, Preview: apigen.LinkPreviewHidden,
		Read: asking.Read, Done: asking.Done, Later: asking.Later,
	}
	if c := asking.Shown; c != nil {
		out.Preview, out.Title = apigen.LinkPreviewRead, &c.Service
		name := c.Connection + "__" + c.Tool
		out.Line = optional(inboxLine(name))
		out.From = v.sender(asking.Bot.String())
		switch {
		case len(c.Presses) > 0:
			drawn, err := connectionCallToAPI(apigen.Org(v.org), *c)
			if err != nil {
				return out, err
			}
			out.Ask = &apigen.InboxAsk{Call: &drawn, Text: inboxLine(c.Service + ": " + name),
				Buttons: []apigen.TaskButton{}}
			if !asking.Done {
				out.Turn = apigen.InboxTurnYours
			}
		case !c.EndedAt.IsZero():
			out.Outcome = &apigen.InboxOutcome{At: c.EndedAt,
				TakenBack: c.State == connection.CallCanceled || c.State == connection.CallLapsed}
			if c.AnsweredBy.String() == v.who {
				out.Outcome.By = v.sender(v.who)
			}
		}
	}
	return out, nil
}
