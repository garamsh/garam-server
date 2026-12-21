package document

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The built-in properties of a page are what an item is (ADR-0356
// decision 2): who does it, who answers for it, where it stands, when
// it is due, when it is held and who attends. They are the only ones
// the agenda lists and the wakes read. A bot's runs on a page assigned
// to it are kept beside the page (ADR-0294).

// RunOutcome is how a bot's run on a page ended.
type RunOutcome string

// The outcomes of a run.
const (
	RunDone   RunOutcome = "done"
	RunFailed RunOutcome = "failed"
)

// The limits of a run and the agenda.
const (
	// MaxRuns is how many runs a page keeps; an older one is dropped.
	MaxRuns      = 50
	MaxNoteRunes = 1000
	// MyItems is the most entries one agenda list answers.
	MyItems = 50
)

// Sentinel errors of the agenda and the runs.
var (
	ErrRoom = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.room",
		"a page's room is a chat room page of the same Cowork, outside the trash", nil)
	ErrNotAssignee = errorx.NewWithCode(errorx.KindPermissionDenied, "cowork.not_assignee",
		"only the bot a page is assigned to records a run on it", nil)
	ErrRun = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.run",
		fmt.Sprintf("a run is done or failed, with a note of at most %d characters", MaxNoteRunes), nil)
	ErrAgendaSpan = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.span",
		"a span starts before it ends", nil)
	ErrAgendaToken = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.token",
		"the token is not one this list answered", nil)
)

// Run is one run of a bot on the page assigned to it.
type Run struct {
	Bot     string
	At      time.Time
	Outcome RunOutcome
	Note    string
}

// IsPerson says whether who is a member rather than a bot.
func IsPerson(who string) bool {
	g, err := grn.Parse(who)
	return err == nil && g.Service == "iam" && g.ServiceType == "user"
}

// Check refuses a run that is not a bot's, done or failed.
func (r Run) Check() error {
	if r.Outcome != RunDone && r.Outcome != RunFailed || utf8.RuneCountInString(r.Note) > MaxNoteRunes || !text(r.Note) {
		return ErrRun
	}
	return nil
}

var builtins = cowork.Definitions(nil)

// Built reads a page's built-in values.
func (n Node) Built() cowork.Values { return n.Properties.Values(builtins) }

// Assignee is whom the page is assigned to, ” where no one.
func (n Node) Assignee() string { return n.Built()[cowork.PropertyAssignee].String() }

// Status is where the page stands, ” where it says nothing.
func (n Node) Status() string { return n.Built()[cowork.PropertyStatus].String() }

// ApplyRun checks bot's run r on cur: the page is assigned to the bot.
func ApplyRun(cur Node, bot string, r Run) (Run, error) {
	if cur.TrashedAt != nil || cur.Reserved != "" {
		return Run{}, ErrReserved
	}
	if cur.Assignee() == "" || cur.Assignee() != bot || IsPerson(bot) {
		return Run{}, ErrNotAssignee
	}
	r.Bot = bot
	r.At = r.At.UTC()
	if err := r.Check(); err != nil {
		return Run{}, err
	}
	return r, nil
}

// AgendaRole is how a page names the caller.
type AgendaRole string

// The ways a page names someone.
const (
	AgendaAssignee    AgendaRole = "assignee"
	AgendaAccountable AgendaRole = "accountable"
	AgendaAttendee    AgendaRole = "attendee"
)

// AgendaEntry is a page that names the caller, and by which roles.
type AgendaEntry struct {
	Node  Node
	Roles []AgendaRole
}

// rolesOf are the roles by which the built-in values name me.
func rolesOf(v cowork.Values, me string) []AgendaRole {
	var out []AgendaRole
	if v[cowork.PropertyAssignee].String() == me {
		out = append(out, AgendaAssignee)
	}
	if v[cowork.PropertyAccountable].String() == me {
		out = append(out, AgendaAccountable)
	}
	if slices.Contains(v[cowork.PropertyAttendees].People(), me) {
		out = append(out, AgendaAttendee)
	}
	return out
}

// Assigned answers, of the pages opened, those not done that name me as
// assignee or as accountable, the earliest due first and the undated
// last (ADR-0363 decision 6).
func Assigned(pages []Node, me string) []AgendaEntry {
	var out []AgendaEntry
	for _, n := range pages {
		v := n.Built()
		if v[cowork.PropertyStatus].String() == string(cowork.StatusDone) {
			continue
		}
		var roles []AgendaRole
		for _, r := range rolesOf(v, me) {
			if r != AgendaAttendee {
				roles = append(roles, r)
			}
		}
		if len(roles) > 0 {
			out = append(out, AgendaEntry{Node: n, Roles: roles})
		}
	}
	slices.SortFunc(out, func(a, b AgendaEntry) int {
		da, db := dueOf(a.Node), dueOf(b.Node)
		switch {
		case da.IsZero() != db.IsZero():
			if da.IsZero() {
				return 1
			}
			return -1
		case !da.Equal(db):
			return da.Compare(db)
		}
		return cmp.Or(b.Node.ChangedAt.Compare(a.Node.ChangedAt), cmp.Compare(a.Node.ID, b.Node.ID))
	})
	return out
}

func dueOf(n Node) time.Time { return n.Built()[cowork.PropertyDue].Date().Start }

// Scheduled answers, of the pages opened, those whose `when` meets the
// span and that name me as attendee or as assignee, the earliest first.
func Scheduled(pages []Node, me string, from, to time.Time) ([]AgendaEntry, error) {
	if to.Before(from) {
		return nil, ErrAgendaSpan
	}
	var out []AgendaEntry
	for _, n := range pages {
		v := n.Built()
		when := v[cowork.PropertyWhen]
		if when.Empty() {
			continue
		}
		var roles []AgendaRole
		for _, r := range rolesOf(v, me) {
			if r != AgendaAccountable {
				roles = append(roles, r)
			}
		}
		if len(roles) == 0 {
			continue
		}
		start, end := when.Date().Start, when.Date().End
		if end.IsZero() {
			end = start
		}
		if !start.After(to) && !end.Before(from) {
			out = append(out, AgendaEntry{Node: n, Roles: roles})
		}
	}
	slices.SortFunc(out, func(a, b AgendaEntry) int {
		sa, sb := a.Node.Built()[cowork.PropertyWhen].Date().Start, b.Node.Built()[cowork.PropertyWhen].Date().Start
		return cmp.Or(sa.Compare(sb), cmp.Compare(a.Node.ID, b.Node.ID))
	})
	return out, nil
}

// AgendaPage cuts a page of at most size entries, from the offset the
// token names, and answers the token of the next page, ” after the
// last.
func AgendaPage(entries []AgendaEntry, size int, token string) ([]AgendaEntry, string, error) {
	if size <= 0 || size > MyItems {
		size = MyItems
	}
	at := 0
	if token != "" {
		n, err := strconv.Atoi(token)
		if err != nil || n < 0 || n > len(entries) {
			return nil, "", ErrAgendaToken
		}
		at = n
	}
	end := min(at+size, len(entries))
	next := ""
	if end < len(entries) {
		next = strconv.Itoa(end)
	}
	return entries[at:end], next, nil
}
