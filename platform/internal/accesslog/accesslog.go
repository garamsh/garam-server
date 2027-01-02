// Package accesslog is what an organization's access log is made of and
// how its pages are cut: the lines the platform's tables hold, the one
// position they are merged by with the policy service's records, the
// signed token of the next page, and the kind each action's refusal is
// (ADR-0473 decisions 11 to 16).
package accesslog

import (
	"context"
	"strings"
	"time"
)

// The kinds of line, as the contract's AccessLogKind names them.
const (
	KindMembers      = "members"
	KindTeams        = "teams"
	KindProjects     = "projects"
	KindRules        = "rules"
	KindSeats        = "seats"
	KindBots         = "bots"
	KindOpened       = "opened"
	KindSkills       = "skills"
	KindConnectors   = "connectors"
	KindApps         = "apps"
	KindClusters     = "clusters"
	KindProducts     = "products"
	KindOrganization = "organization"
	KindMail         = "mail"
	KindDocuments    = "documents"
	KindTasks        = "tasks"
	KindChat         = "chat"
	KindStaff        = "staff"
)

// MaxFound is the most things `q` finds, of those named now and those a
// row holds a name of together.
const MaxFound = 50

// MaxAutomatic is where the count of the lines nobody of the
// organization caused stops.
const MaxAutomatic = 1000

// KindOfAction is the kind of line a refusal of action is. An action of
// a service whose kinds the log has none of is a line about the
// organization.
func KindOfAction(action string) string {
	service, verb, _ := strings.Cut(action, ":")
	if service != "iam" {
		return KindOrganization
	}
	resource, operation, _ := strings.Cut(verb, ".")
	switch resource {
	case "org":
		if operation == "invite" || strings.HasPrefix(operation, "member-") {
			return KindMembers
		}
		return KindOrganization
	case "group":
		return KindTeams
	case "project":
		return KindProjects
	case "policy", "permit":
		return KindRules
	case "bot", "bot-template", "execution-profile", "presence", "work":
		return KindBots
	case "app", "installation", "instance":
		return KindApps
	case "operator":
		return KindClusters
	case "product":
		return KindProducts
	case "mail", "message":
		return KindMail
	case "document":
		return KindDocuments
	case "task":
		return KindTasks
	case "chat":
		return KindChat
	}
	return KindOrganization
}

// Source is which of the five places a line comes from. Lines of one
// time are ordered by it, a higher one first.
type Source int

// The sources.
const (
	Records  Source = 1 // the policy service's writes and denials
	Openings Source = 2 // registered_bot_access_traces
	Changes  Source = 3 // org_changes
	Calls    Source = 4 // audit_connection_calls
	Staff    Source = 5 // staff_reads
)

// Position is a line's place in the order: (At, Source, ID), newest
// first. ID is the line's identifier within its source.
type Position struct {
	At     time.Time `json:"at"`
	Source Source    `json:"s"`
	ID     string    `json:"i"`
}

// Bound is where one source reads on from: lines at a time before At,
// and lines at At whose identifier is below ID, or every line at At
// where All.
type Bound struct {
	At  time.Time
	ID  string
	All bool
}

// Bound is what source reads to answer the lines after p. A source
// ordered before p's at one time has none left there, and one ordered
// after it has all of them.
func (p Position) Bound(source Source) Bound {
	switch {
	case source == p.Source:
		return Bound{At: p.At, ID: p.ID}
	case source < p.Source:
		return Bound{At: p.At, All: true}
	}
	return Bound{At: p.At}
}

// Merge answers the first max of the lines of lists, each already
// newest first and each of one source, in the log's order.
func Merge[T any](max int, position func(T) Position, lists ...[]T) []T {
	var out []T
	next := make([]int, len(lists))
	for len(out) < max {
		best := -1
		var at Position
		for i, list := range lists {
			if next[i] == len(list) {
				continue
			}
			p := position(list[next[i]])
			if best < 0 || p.At.After(at.At) || p.At.Equal(at.At) && p.Source > at.Source {
				best, at = i, p
			}
		}
		if best < 0 {
			break
		}
		out = append(out, lists[best][next[best]])
		next[best]++
	}
	return out
}

// Values are what a changed thing was before a change or is after it,
// as org_changes holds them. Place is a GRN.
type Values struct {
	Role    string   `json:"role,omitempty"`
	Roles   []string `json:"roles,omitempty"`
	State   string   `json:"state,omitempty"`
	On      *bool    `json:"on,omitempty"`
	Version *int32   `json:"version,omitempty"`
	Name    string   `json:"name,omitempty"`
	Place   string   `json:"place,omitempty"`
	// Value is `allow` or `ask`, of a bot's connector or its email.
	Value string `json:"value,omitempty"`
	// Responsible and Readers are of a bot's email.
	Responsible string   `json:"responsible,omitempty"`
	Readers     []string `json:"readers,omitempty"`
	// The settings an update kept, by the names the API has for them.
	Contact              string `json:"contact,omitempty"`
	Published            *bool  `json:"published,omitempty"`
	Errands              *bool  `json:"errands,omitempty"`
	DocumentsDefaultRole string `json:"documentsDefaultRole,omitempty"`
	BotWorkStopped       *bool  `json:"botWorkStopped,omitempty"`
}

// Change is one row of org_changes.
type Change struct {
	ID        int64
	At        time.Time
	ActorKind string
	Actor     string
	Owner     string
	AskedBy   []string
	// Session is the sign-in a person acted by, empty where none was
	// recorded.
	Session     string
	Operation   string
	Event       string
	Kind        string
	Item        string
	ItemName    string
	Member      string
	Changed     []string
	Before      *Values
	After       *Values
	TurnStart   string
	TurnOutside bool
	// UndoneBy is the row that undid this one, and ChangedBy the newest
	// later one that changed the same; 0 for none.
	UndoneBy, ChangedBy int64
}

// Opening is a bot's chat or mailbox opened by its owner or by a
// personal bot of theirs.
type Opening struct {
	ID         string
	Bot        string
	BotName    string
	Owner      string
	ByBot      bool
	Mailbox    bool
	OpenedAt   time.Time
	RecordedAt time.Time
}

// Call is a call of a connection that garam made or refused, with no
// argument and no answer.
type Call struct {
	ID         string
	At         time.Time
	Bot        string
	Askers     []string
	Connection string
	Tool       string
	Reads      bool
	// AllowedBy is who pressed, empty where nobody was asked.
	AllowedBy string
	// State is how it ended, or how it stands.
	State  string
	Denied bool
}

// StaffRead is one answer garam's staff were given under a grant
// (ADR-0479 decision 12).
type StaffRead struct {
	ID int64
	At time.Time
	// Name is the one the member of staff went by then.
	Name string
	// Item is what was answered, or what a list was of.
	Item string
	// Listed is how many things a list named, nil of no list.
	Listed *int64
}

// Conditions are what the platform's tables are asked by. An empty
// list of GRNs keeps every line.
type Conditions struct {
	Org string
	// Kinds are the kinds of change asked; no change is where empty.
	Kinds []string
	// From is zero where the lines go back as far as they are kept.
	From, To time.Time
	Who      []string
	// WhoKind is "", "person" or "bot".
	WhoKind string
	// Search is what `q` found, nil where no search was made.
	Search    *Search
	Automatic bool
	// Result is "", "allowed" or "denied", of the calls alone: a change
	// or an opening asked of with "denied" is not asked of at all.
	Result string
}

// Search is what `q` finds lines by: the things so named now, and the
// things a row holds such a name of.
type Search struct {
	Found []string
	Held  []string
	Text  string
	// Connections are the names of the connections among Found.
	Connections []string
}

// Store reads the platform's tables.
type Store interface {
	// Changes answers at most limit changes under c after bound, newest
	// first.
	Changes(ctx context.Context, c Conditions, bound Bound, limit int) ([]Change, error)
	// Get answers the changes of org with the identifiers.
	Get(ctx context.Context, org string, ids []int64) ([]Change, error)
	// Tied answers the changes on the other side of an undoing of those
	// with the identifiers ids, undoneBy being what their rows name.
	Tied(ctx context.Context, org string, ids, undoneBy []int64) ([]Change, error)
	// Pending is which of the invitations ids nobody took.
	Pending(ctx context.Context, org string, ids []string) ([]string, error)
	// UndoneByRequest is the request that undid the change id, empty
	// where none did.
	UndoneByRequest(ctx context.Context, org string, id int64) (string, error)
	// CountAutomatic counts the changes under c that nobody of the
	// organization caused, to MaxAutomatic.
	CountAutomatic(ctx context.Context, c Conditions) (int, error)
	// HeldNames answers at most limit items, with their kind of line, of
	// the changes of org that hold a name containing text.
	HeldNames(ctx context.Context, org, text string, limit int) ([]Held, error)
	// Openings answers at most limit openings under c after bound,
	// newest first.
	Openings(ctx context.Context, c Conditions, bound Bound, limit int) ([]Opening, error)
	// OpeningsFull reports whether the access record of a bot c reaches
	// is full.
	OpeningsFull(ctx context.Context, c Conditions) (bool, error)
	// Calls answers at most limit calls of connections under c after
	// bound, newest first.
	Calls(ctx context.Context, c Conditions, bound Bound, limit int) ([]Call, error)
	// StaffReads answers at most limit answers garam's staff were given
	// under c after bound, newest first.
	StaffReads(ctx context.Context, c Conditions, bound Bound, limit int) ([]StaffRead, error)
}

// Held is a thing a change holds a name of.
type Held struct {
	Kind string
	Item string
}
