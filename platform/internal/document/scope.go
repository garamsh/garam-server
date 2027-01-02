package document

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash"
	"slices"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The rules of who a page is open to (garam ADR-0527, ADR-0507), worked
// out from what the store read. Nothing here reads anything itself, so
// a preview and the change it is of answer the same.

// Sentinel errors of a page's scope.
var (
	// ErrFolderHolds is a change, a move, a public link or a restore
	// that would let in somebody a narrowed folder above the page does
	// not, by a caller who does not manage that folder. It does not say
	// which.
	ErrFolderHolds = errorx.NewWithCode(errorx.KindPermissionDenied, "cowork.folder_holds",
		"only who manages the folder this page is in can open it to more people", nil)
	// ErrLinkManager is a public link turned on by somebody who manages
	// the page for having written it alone.
	ErrLinkManager = errorx.NewWithCode(errorx.KindPermissionDenied, "cowork.link_manager",
		"having written a page does not publish it: ask someone who manages it", nil)
	// ErrUnconfirmed is a change that opens a page and names no
	// preview.
	ErrUnconfirmed = errorx.NewWithCode(errorx.KindAlreadyExists, "cowork.unconfirmed",
		"this opens the page to more people: read its preview and confirm it", nil)
	// ErrScopeChanged is a change over a scope that is not the page's
	// any more, or one that would open it otherwise than its preview
	// said.
	ErrScopeChanged = errorx.NewWithCode(errorx.KindAlreadyExists, "cowork.scope_changed",
		"who the page is open to changed since you read it: read it again", nil)
	// ErrPageRule is a scope for a page under one that a rule of the
	// organization's own names.
	ErrPageRule = errorx.NewWithCode(errorx.KindAlreadyExists, "cowork.page_rule",
		"a rule of the organization names a page above this one, so it follows that page", nil)
	// ErrCopy is a copy of a page the caller cannot read, or one that
	// is to stand elsewhere than beside it.
	ErrCopy = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.copy",
		"a page is copied from one you can read, and stands beside it", nil)
)

// ScopeKind is what a page's own scope is. The empty kind is a page
// that follows the one above it.
type ScopeKind string

// The kinds of scope.
const (
	// ScopeListed opens a page to who is on its list and to nobody
	// else.
	ScopeListed ScopeKind = "listed"
	// ScopeEveryone opens it to the organization's members and active
	// bots. Its list says who of them holds another role than everyone.
	ScopeEveryone ScopeKind = "everyone"
)

// The readers that are no one principal.
const (
	// ReaderEveryone is whoever is in the organization.
	ReaderEveryone = "everyone"
	// ReaderAnyone is whoever holds a page's public link.
	ReaderAnyone = "anyone"
)

// ScopeShare is one line of a scope's list.
type ScopeShare struct {
	Recipient string
	Role      ShareRole
	// FromAuthor is manage that came of having written the page, which
	// turns no public link on.
	FromAuthor bool
}

// Scope is who a page is open to, by its own word or by that of a page
// above it.
type Scope struct {
	Kind   ScopeKind
	Shares []ScopeShare
	// Hidden is a list on a page the caller may not read. It is taken
	// to let nobody in, so that no answer tells whom it names.
	Hidden bool
}

// Above is a page above another, and its own scope.
type Above struct {
	Page  string
	Scope Scope
}

// Directory is who is in the organization now: its members who are not
// suspended, its active bots, and who is in each of its teams.
type Directory struct {
	Members []string
	Bots    []string
	Teams   map[string][]string
}

// Deciding answers the scope that holds for a page: its own, or the
// nearest of those above, or everyone. above runs from the nearest up.
func Deciding(own Scope, above []Above) Scope {
	if own.Kind != "" {
		return own
	}
	for _, a := range above {
		if a.Scope.Kind != "" {
			return a.Scope
		}
	}
	return Scope{Kind: ScopeEveryone}
}

// Holds says whether s lets who in. A team is let in by its own name
// and not by its people's, because whoever joins it later would be too.
func (s Scope) Holds(who string, people Directory) bool {
	switch {
	case s.Kind == ScopeEveryone:
		return who != ReaderAnyone
	case s.Hidden:
		return false
	}
	return s.role(who, people) != ""
}

// role is the strongest role the list gives who, by name or through a
// team, and empty for none.
func (s Scope) role(who string, people Directory) ShareRole {
	var most ShareRole
	for _, share := range s.Shares {
		if share.Recipient != who && !slices.Contains(people.Teams[share.Recipient], who) {
			continue
		}
		if share.Role.rank() > most.rank() {
			most = share.Role
		}
	}
	return most
}

// Manages says whether the list gives person manage, by name or through
// a team. toPublish leaves out manage that came of having written the
// page.
func (s Scope) Manages(person string, people Directory, toPublish bool) bool {
	if s.Hidden {
		return false
	}
	return slices.ContainsFunc(s.Shares, func(share ScopeShare) bool {
		return share.Role == RoleManage && !(toPublish && share.FromAuthor) &&
			(share.Recipient == person || slices.Contains(people.Teams[share.Recipient], person))
	})
}

// With is s with who on its list at least as role. Everyone's bots edit
// already, so one is named there for no role up to that.
func (s Scope) With(who string, role ShareRole) Scope {
	if s.Kind == ScopeEveryone && role.rank() <= RoleEdit.rank() && kindOf(who) == "bot" {
		return s
	}
	out := s
	out.Shares = slices.Clone(s.Shares)
	for i, share := range out.Shares {
		if share.Recipient == who {
			if share.Role.rank() < role.rank() {
				out.Shares[i].Role = role
			}
			return out
		}
	}
	out.Shares = append(out.Shares, ScopeShare{Recipient: who, Role: role})
	return out
}

// Same says whether s and t let in the same principals by the same roles.
func (s Scope) Same(t Scope) bool {
	return s.Kind == t.Kind && slices.Equal(s.lines(), t.lines())
}

func (s Scope) lines() []string {
	out := make([]string, len(s.Shares))
	for i, share := range s.Shares {
		out[i] = share.Recipient + " " + string(share.Role)
	}
	slices.Sort(out)
	return out
}

// Edits says whether the list gives who at least edit.
func (s Scope) Edits(who string, people Directory) bool {
	return s.role(who, people).rank() >= RoleEdit.rank()
}

// principals are whom s lets in, as it names them.
func (s Scope) principals() []string {
	switch {
	case s.Kind == ScopeEveryone:
		return []string{ReaderEveryone}
	case s.Hidden:
		return nil
	}
	out := make([]string, 0, len(s.Shares))
	for _, share := range s.Shares {
		out = append(out, share.Recipient)
	}
	return out
}

// Joining answers whom a change of a page's scope lets in that the
// scope before does not, as the list after names them: what Gate is
// asked of.
//
// Who wrote a page that follows a narrowed folder is among them unless
// the folder names them, though they read the page: on a list of the
// page they would read what others wrote under it too.
func Joining(before, after Scope, people Directory) []string {
	return slices.DeleteFunc(after.principals(), func(who string) bool {
		return before.Holds(who, people)
	})
}

// JoiningByMove answers whom Gate is asked of for a move: everyone the
// new place lets in, and the page's own list, whether or not they could
// read the page where it was.
func JoiningByMove(own, place Scope) []string {
	return slices.Compact(slices.Sorted(slices.Values(
		append(place.principals(), own.principals()...))))
}

// Gate answers the listed pages that caller would have to manage, and
// does not, for joining to be let in to a page under above, which runs
// from the nearest up. The pages are gone through to the first that
// holds each of joining. Empty is a change that may be made. It is
// ErrFolderHolds otherwise, and which pages they are is not for the
// caller.
func Gate(caller string, joining []string, above []Above, people Directory) []string {
	var refused []string
	for _, who := range joining {
		for _, a := range above {
			if a.Scope.Kind == "" {
				continue
			}
			if a.Scope.Holds(who, people) {
				break
			}
			if a.Scope.Kind == ScopeListed &&
				!a.Scope.Manages(caller, people, who == ReaderAnyone) &&
				!slices.Contains(refused, a.Page) {
				refused = append(refused, a.Page)
			}
		}
	}
	return refused
}

// Followed is the page whose scope changes, or one under it that
// follows it. Before and After are who reads it besides the scope: who
// wrote it, while it follows, and whom a share of that page alone
// names.
type Followed struct {
	Page   string
	Before []string
	After  []string
}

// Opening is what a change of scope does to who reads which page.
type Opening struct {
	// People and Bots could then read a page they cannot now, each
	// once.
	People []string
	Bots   []string
	// Pages are those somebody could then read who cannot now.
	Pages []string
	// Taken are those somebody reads now and could not then.
	Taken []string
}

// Opens says whether the change is to be confirmed.
func (o Opening) Opens() bool {
	return len(o.Pages) > 0
}

// OpeningOf works out what changes for pages when before gives way to
// after. Given the pages the caller may read, it tells of no other.
func OpeningOf(before, after Scope, pages []Followed, people Directory) Opening {
	var opening Opening
	was, is := before.readers(people), after.readers(people)
	everybody := slices.Concat(people.Members, people.Bots)
	gains := map[string]bool{}
	for _, page := range pages {
		opens, takes := false, false
		for _, who := range everybody {
			read := was[who] || slices.Contains(page.Before, who)
			reads := is[who] || slices.Contains(page.After, who)
			if reads && !read {
				opens, gains[who] = true, true
			}
			takes = takes || read && !reads
		}
		if opens {
			opening.Pages = append(opening.Pages, page.Page)
		}
		if takes {
			opening.Taken = append(opening.Taken, page.Page)
		}
	}
	for _, who := range people.Members {
		if gains[who] {
			opening.People = append(opening.People, who)
		}
	}
	for _, who := range people.Bots {
		if gains[who] {
			opening.Bots = append(opening.Bots, who)
		}
	}
	return opening
}

// readers are the people and bots s lets in.
func (s Scope) readers(people Directory) map[string]bool {
	out := map[string]bool{}
	for _, who := range slices.Concat(people.Members, people.Bots) {
		if s.Holds(who, people) {
			out[who] = true
		}
	}
	return out
}

// Label is what a button says of the scope that holds for a page.
type Label struct {
	// Kind is LabelOne, LabelListed or LabelEveryone.
	Kind LabelKind
	// Counted says whether People and Bots are told: they are not for
	// everyone, nor where the caller may not read the page whose list
	// it is.
	Counted bool
	People  int
	Bots    int
	// Team is the one team on the list, where everyone else on it is in
	// that team.
	Team string
}

// LabelKind is the kind a label names.
type LabelKind string

// The kinds of label.
const (
	LabelOne      LabelKind = "one"
	LabelListed   LabelKind = "listed"
	LabelEveryone LabelKind = "everyone"
)

// LabelOf answers the label of s. besides is who reads the page though
// the scope does not say so, as who wrote it does.
func LabelOf(s Scope, besides []string, people Directory) Label {
	switch {
	case s.Kind == ScopeEveryone:
		return Label{Kind: LabelEveryone}
	case s.Hidden:
		return Label{Kind: LabelListed}
	}
	readers := s.readers(people)
	for _, who := range besides {
		readers[who] = true
	}
	label := Label{Kind: LabelListed, Counted: true}
	for _, who := range people.Members {
		if readers[who] {
			label.People++
		}
	}
	for _, who := range people.Bots {
		if readers[who] {
			label.Bots++
		}
	}
	named := slices.Compact(slices.Sorted(slices.Values(append(s.principals(), besides...))))
	if len(named) == 1 && kindOf(named[0]) == "user" {
		label.Kind = LabelOne
	}
	teams := slices.DeleteFunc(s.principals(), func(who string) bool { return kindOf(who) != "group" })
	if len(teams) != 1 {
		return label
	}
	for who := range readers {
		if !slices.Contains(people.Teams[teams[0]], who) {
			return label
		}
	}
	label.Team = teams[0]
	return label
}

// kindOf is the kind of principal a GRN names, empty for none.
func kindOf(who string) string {
	g, err := grn.Parse(who)
	if err != nil {
		return ""
	}
	return g.ServiceType
}

// ScopeChange is a change of a page's scope or place, as its stamp
// names it.
type ScopeChange struct {
	Caller string
	Page   string
	// From is the page whose scope holds before the change, and To the
	// page a move goes under. Both are empty for the top.
	From   string
	To     string
	Before Scope
	After  Scope
}

// Stamp names a change and what it opens, under a key of the server. A
// preview answers it and the change that confirms it works it out
// again, so either moving makes the two differ. A folder the caller may
// not read is in it as one that is not read and by nothing more.
func Stamp(key []byte, change ScopeChange, opening Opening) string {
	sum := hmac.New(sha256.New, key)
	from := change.From
	if change.Before.Hidden {
		from = ""
	}
	writeAll(sum, change.Caller, change.Page, from, change.To)
	writeScope(sum, change.Before)
	writeScope(sum, change.After)
	for _, list := range [][]string{opening.People, opening.Bots, opening.Pages} {
		writeAll(sum, slices.Sorted(slices.Values(list))...)
	}
	return hex.EncodeToString(sum.Sum(nil))
}

func writeScope(sum hash.Hash, s Scope) {
	if s.Hidden {
		writeAll(sum, "hidden")
		return
	}
	lines := make([]string, 0, len(s.Shares))
	for _, share := range s.Shares {
		lines = append(lines, fmt.Sprintf("%s %s %t", share.Recipient, share.Role, share.FromAuthor))
	}
	slices.Sort(lines)
	writeAll(sum, append([]string{string(s.Kind)}, lines...)...)
}

// writeAll writes how many fields there are and each behind its length,
// so no two lists of them read the same.
func writeAll(sum hash.Hash, fields ...string) {
	var length [8]byte
	binary.BigEndian.PutUint64(length[:], uint64(len(fields)))
	sum.Write(length[:])
	for _, field := range fields {
		binary.BigEndian.PutUint64(length[:], uint64(len(field)))
		sum.Write(length[:])
		sum.Write([]byte(field))
	}
}

// Intersect is the list that lets in whom both list and the one above
// it do, each by the lesser role: what the list of a narrowed page
// under another becomes when the nearest scope alone decides (ADR-0507
// decision 20). A team stays where the list above names it. Where it
// does not, or gives one of its people less than they have by both,
// they are named.
func Intersect(list, above Scope, people Directory) []ScopeShare {
	lesser := func(who string) ShareRole {
		a, b := list.role(who, people), above.role(who, people)
		if a.rank() < b.rank() {
			return a
		}
		return b
	}
	var out Scope
	var singles []string
	for _, share := range list.Shares {
		if kindOf(share.Recipient) != "group" {
			singles = append(singles, share.Recipient)
			continue
		}
		singles = append(singles, people.Teams[share.Recipient]...)
		if role := lesser(share.Recipient); role != "" {
			out.Shares = append(out.Shares, ScopeShare{Recipient: share.Recipient, Role: role})
		}
	}
	teams := Scope{Shares: slices.Clone(out.Shares)}
	slices.Sort(singles)
	for _, who := range slices.Compact(singles) {
		if role := lesser(who); role.rank() > teams.role(who, people).rank() {
			out.Shares = append(out.Shares, ScopeShare{Recipient: who, Role: role})
		}
	}
	return out.Shares
}
