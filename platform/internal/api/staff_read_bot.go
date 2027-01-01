package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/garamsh/garam-server/platform/internal/accesslog"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/staffaccess"
)

// What garam's staff read of the bots that stand in a team or a project:
// what they are set to, when they ran and what they did, with no word of
// a chat and no name of a task (ADR-0479 decision 11).

type staffBotNamed struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

func readStaffBots(s *Server, r *http.Request, may staffReader) (staffAnswer, error) {
	bots, err := s.staffReading.Readings.BotsOf(r.Context(), may.org, may.by.Thing, r.URL.Query().Get("after"), staffPage)
	if err != nil {
		return staffAnswer{}, err
	}
	out := struct {
		Bots []staffBotNamed `json:"bots"`
		Next string          `json:"next,omitempty"`
	}{Bots: make([]staffBotNamed, len(bots))}
	for i, b := range bots {
		out.Bots[i] = staffBotNamed{ID: b.GRN.String(), Name: b.Name}
	}
	if len(bots) == staffPage {
		out.Next = out.Bots[staffPage-1].ID
	}
	return may.list(staffaccess.KindBots, may.by.Thing, len(bots), out), nil
}

// readStaffBot answers what a bot is set to, each part by the name the
// company's file has it under.
func readStaffBot(s *Server, r *http.Request, may staffReader) (staffAnswer, error) {
	bot := staffBot(r, may.org)
	var w orgexport.Collected
	for _, of := range s.staffReading.Bots {
		if err := of.WriteBot(r.Context(), may.org, bot, &w); err != nil {
			return staffAnswer{}, err
		}
	}
	out := struct {
		Settings map[string]json.RawMessage `json:"settings"`
		// Unreadable is how many things in them did not open.
		Unreadable int `json:"unreadable,omitempty"`
	}{Settings: make(map[string]json.RawMessage, len(w.Files)), Unreadable: len(w.Passed)}
	for i := range w.Files {
		out.Settings[strings.TrimSuffix(path.Base(w.Files[i].Name), ".json")] = w.Files[i].Bytes()
	}
	return may.one(staffaccess.KindBot, bot, out), nil
}

type staffRun struct {
	ID      string      `json:"id"`
	Kind    botrun.Kind `json:"kind"`
	Outside bool        `json:"outside"`
	BegunAt time.Time   `json:"begunAt"`
	EndedAt *time.Time  `json:"endedAt,omitempty"`
	Ended   string      `json:"ended,omitempty"`
	Askers  []string    `json:"askers"`
}

func readStaffRuns(s *Server, r *http.Request, may staffReader) (staffAnswer, error) {
	after := r.URL.Query().Get("after")
	p, err := listfilter.ParsePage(nil, &after, staffPage)
	if err != nil {
		return staffAnswer{}, errStaffAfter
	}
	bot, size := staffBot(r, may.org), p.Filter()
	runs, err := s.staffReading.Runs.RunsOf(r.Context(), may.org, bot, size.After, size.Limit)
	if err != nil {
		return staffAnswer{}, err
	}
	runs, next := listfilter.Cut(runs, p, func(r botrun.Ran) listfilter.Cursor { return listfilter.At(r.BegunAt, r.ID) })
	out := struct {
		Runs []staffRun `json:"runs"`
		Next *string    `json:"next,omitempty"`
	}{Runs: make([]staffRun, len(runs)), Next: next}
	for i, r := range runs {
		out.Runs[i] = staffRun{
			ID: r.ID, Kind: r.Kind, Outside: r.Outside, BegunAt: r.BegunAt.UTC(), EndedAt: utc(r.EndedAt), Ended: r.Ended, Askers: append([]string{}, r.Askers...),
		}
	}
	return may.list(staffaccess.KindRuns, bot, len(runs), out), nil
}

// staffRecord is one thing a bot did: a change it made, or a call of a
// connection. What it was done to is named by its ID.
type staffRecord struct {
	At    time.Time `json:"at"`
	Event string    `json:"event"`
	Item  string    `json:"item,omitempty"`
	// Member, Changed, Before and After are a change's.
	Member  string            `json:"member,omitempty"`
	Changed []string          `json:"changed,omitempty"`
	Before  *accesslog.Values `json:"before,omitempty"`
	After   *accesslog.Values `json:"after,omitempty"`
	// Connection, Tool, State and AllowedBy are a call's.
	Connection string   `json:"connection,omitempty"`
	Tool       string   `json:"tool,omitempty"`
	State      string   `json:"state,omitempty"`
	AllowedBy  string   `json:"allowedBy,omitempty"`
	Askers     []string `json:"askers"`

	position accesslog.Position
	// own is that the bot itself did it: the log finds by a bot what it
	// asked another for too.
	own bool
}

// nameless are values without the name of anything.
func nameless(v *accesslog.Values) *accesslog.Values {
	if v == nil {
		return nil
	}
	out := *v
	out.Name = ""
	return &out
}

func readStaffRecords(s *Server, r *http.Request, may staffReader) (staffAnswer, error) {
	from := func(accesslog.Source) accesslog.Bound { return accesslog.Bound{At: time.Now()} }
	if after := r.URL.Query().Get("after"); after != "" {
		var p accesslog.Position
		raw, err := base64.RawURLEncoding.DecodeString(after)
		if err != nil || json.Unmarshal(raw, &p) != nil || p.At.IsZero() {
			return staffAnswer{}, errStaffAfter
		}
		from = p.Bound
	}
	bot := staffBot(r, may.org)
	c := accesslog.Conditions{Org: may.org.String(), Kinds: changeKinds, To: time.Now(), Who: []string{bot.String()}, WhoKind: "bot"}
	changes, err := s.staffReading.Records.Changes(r.Context(), c, from(accesslog.Changes), staffPage)
	if err != nil {
		return staffAnswer{}, err
	}
	calls, err := s.staffReading.Records.Calls(r.Context(), c, from(accesslog.Calls), staffPage)
	if err != nil {
		return staffAnswer{}, err
	}
	changed, called := make([]staffRecord, 0, len(changes)), make([]staffRecord, 0, len(calls))
	for _, ch := range changes {
		changed = append(changed, staffRecord{
			At: ch.At.UTC(), Event: ch.Event, Item: ch.Item, Member: ch.Member, Changed: ch.Changed, Before: nameless(ch.Before), After: nameless(ch.After),
			Askers: append([]string{}, ch.AskedBy...), position: accesslog.Position{At: ch.At, Source: accesslog.Changes, ID: strconv.FormatInt(ch.ID, 10)}, own: ch.Actor == bot.String(),
		})
	}
	for _, call := range calls {
		called = append(called, staffRecord{
			At: call.At.UTC(), Event: "connection.call", Connection: call.Connection, Tool: call.Tool, State: call.State, AllowedBy: call.AllowedBy,
			Askers: append([]string{}, call.Askers...), position: accesslog.Position{At: call.At, Source: accesslog.Calls, ID: call.ID}, own: call.Bot == bot.String(),
		})
	}
	records := accesslog.Merge(staffPage, func(r staffRecord) accesslog.Position { return r.position }, called, changed)
	out := struct {
		Records []staffRecord `json:"records"`
		Next    string        `json:"next,omitempty"`
	}{Records: []staffRecord{}}
	for _, r := range records {
		if r.own {
			out.Records = append(out.Records, r)
		}
	}
	if len(records) == staffPage {
		raw, err := json.Marshal(records[staffPage-1].position)
		if err != nil {
			return staffAnswer{}, err
		}
		out.Next = base64.RawURLEncoding.EncodeToString(raw)
	}
	return may.list(staffaccess.KindRecords, bot, len(out.Records), out), nil
}
