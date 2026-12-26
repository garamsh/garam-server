package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"time"
	"unicode"
	"unicode/utf8"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botwork"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const (
	// maxWorkNames is the most works, and the most removals, one request
	// carries.
	maxWorkNames = 200
	// maxWorkNameRunes is the longest name a PC may send.
	maxWorkNameRunes = 60
	// maxSecondsAgo bounds how long before a request a work may say it
	// began or ended.
	maxSecondsAgo = 365 * 24 * 60 * 60
)

// The refusals of a report say what it must be and quote none of it,
// since what it holds is its owner's alone.
var (
	errWorkNamesBody = errorx.New(errorx.KindInvalidArgument,
		"the body is one object of the members the specification names")
	errWorkNames = errorx.New(errorx.KindInvalidArgument,
		"a report has a revision of 1 or more and at most 200 changes and 200 removals")
	errWorkName = errorx.New(errorx.KindInvalidArgument,
		"a work has a bot, an id of 16 to 64 characters, a name of one line of at most 60, a state and when it began")
)

var workEntryID = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

// WithWorkNames gives the server the store of the names PC bots gave
// their works (ADR-0418 decision 11).
func (s *Server) WithWorkNames(store botwork.Store) *Server {
	s.workNames = store
	return s
}

var errNoWorkNames = errorx.New(errorx.KindUnavailable, "work names are not configured")

// ReportMyWorkNames keeps the names the bots of the caller's PC gave
// their works. A bot that is not the caller's is named in the answer and
// the rest is kept.
func (s *Server) ReportMyWorkNames(w http.ResponseWriter, r *http.Request) {
	current, err := s.personalSession(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.workNames == nil {
		writeError(w, errNoWorkNames)
		return
	}
	now := time.Now().UTC()
	report, err := workNamesReport(r, now)
	if err != nil {
		writeError(w, err)
		return
	}
	report.Session, report.Owner = current.session.ID, current.user.GRN
	revision, refused, err := s.workNames.Report(r.Context(), report, now)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.WorkNamesState{Revision: revision, Refused: []string{}}
	for _, g := range refused {
		out.Refused = append(out.Refused, g.String())
	}
	writeJSON(w, http.StatusOK, out)
}

// workNamesReport reads a report strictly: a member the specification
// does not name is refused, where the API's other routes pass over it,
// so that no word of a chat or output of a step is taken.
func workNamesReport(r *http.Request, now time.Time) (botwork.Report, error) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return botwork.Report{}, errBodyTooLarge
		}
		return botwork.Report{}, errWorkNamesBody
	}
	var body apigen.WorkNamesReport
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	// What the decoder says would quote the body.
	if !utf8.Valid(raw) || d.Decode(&body) != nil {
		return botwork.Report{}, errWorkNamesBody
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return botwork.Report{}, errWorkNamesBody
	}
	out := botwork.Report{Revision: body.Revision, All: body.All != nil && *body.All}
	var changes []apigen.WorkName
	if body.Changes != nil {
		changes = *body.Changes
	}
	if body.Removed != nil {
		out.Removed = *body.Removed
	}
	if body.Revision < 1 || len(changes) > maxWorkNames || len(out.Removed) > maxWorkNames {
		return botwork.Report{}, errWorkNames
	}
	for _, id := range out.Removed {
		if !workEntryID.MatchString(id) {
			return botwork.Report{}, errWorkNames
		}
	}
	// The last word of each id stands.
	at := make(map[string]int, len(changes))
	for _, c := range changes {
		n, err := workName(c, now)
		if err != nil {
			return botwork.Report{}, err
		}
		if i, seen := at[n.ID]; seen {
			out.Changes[i] = n
			continue
		}
		at[n.ID] = len(out.Changes)
		out.Changes = append(out.Changes, n)
	}
	return out, nil
}

// workName reads one work of a report. Its times are counted back from
// garam's clock, so a PC's clock does not reach them.
func workName(c apigen.WorkName, now time.Time) (botwork.Named, error) {
	bot, err := grn.Parse(c.Bot)
	state := botwork.State(c.State)
	switch {
	case err != nil, !workEntryID.MatchString(c.Id), c.StartedSecondsAgo < 0,
		c.EndedSecondsAgo != nil && *c.EndedSecondsAgo < 0,
		utf8.RuneCountInString(c.Name) == 0, utf8.RuneCountInString(c.Name) > maxWorkNameRunes, breaksLine(c.Name),
		state != botwork.Running && state != botwork.Done && state != botwork.Failed && state != botwork.Stopped:
		return botwork.Named{}, errWorkName
	}
	ago := func(seconds int64) time.Time {
		return now.Add(-time.Duration(min(seconds, maxSecondsAgo)) * time.Second)
	}
	n := botwork.Named{
		Bot: bot, ID: c.Id, Name: chat.DrawnName(c.Name), State: state, StartedAt: ago(c.StartedSecondsAgo),
	}
	if state != botwork.Running {
		var since int64
		if c.EndedSecondsAgo != nil {
			since = *c.EndedSecondsAgo
		}
		ended := ago(since)
		n.EndedAt = &ended
	}
	return n, nil
}

// breaksLine reports whether s is of more than one line.
func breaksLine(s string) bool {
	for _, c := range s {
		switch {
		case c == '\n', c == '\v', c == '\f', c == '\r', c == 0x85, unicode.In(c, unicode.Zl, unicode.Zp):
			return true
		}
	}
	return false
}

// ListMyWorkNames answers the names the works of the caller's own bots
// have. It names no organization and asks no policy, so no grant opens
// it.
func (s *Server) ListMyWorkNames(w http.ResponseWriter, r *http.Request, params apigen.ListMyWorkNamesParams) {
	current, err := s.personalSession(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if s.workNames == nil {
		writeError(w, errNoWorkNames)
		return
	}
	var bot *grn.GRN
	if params.Bot != nil {
		g, err := grn.Parse(*params.Bot)
		if err != nil {
			writeError(w, botwork.ErrNoBot)
			return
		}
		bot = &g
	}
	now := time.Now().UTC()
	works, err := s.workNames.Mine(r.Context(), current.user.GRN, bot, now)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.MyWorkNames{Now: now, Works: []apigen.MyWorkName{}}
	for _, n := range works {
		out.Works = append(out.Works, apigen.MyWorkName{
			Bot: n.Bot.String(), Id: n.ID, Name: n.Name, State: apigen.MyWorkNameState(n.State),
			StartedAt: n.StartedAt, EndedAt: n.EndedAt,
		})
	}
	writeJSON(w, http.StatusOK, out)
}
