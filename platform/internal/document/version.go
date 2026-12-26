package document

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Every change to a page lands at once, and its versions take a mistake
// back (ADR-0356 decision 13, ADR-0380). A change records who made it,
// what for and what the fields it changed held before, so a page is
// read as it was at any version, and one principal's changes are taken
// back from among the others'.

// The bounds of an automatic version, and of what is named and taken
// back.
const (
	// VersionLasts and VersionBlocks close an automatic version: the
	// time since it opened, or the blocks changed in it.
	VersionLasts  = 5 * time.Minute
	VersionBlocks = 50
	// MaxVersionNameRunes is the longest name of a version.
	MaxVersionNameRunes = 100
	// MaxRevertPages is the most pages one revert takes back.
	MaxRevertPages = TreeNodes
	// HistoryLasts is how long the updates to a page's text are kept one
	// by one: one principal's changes are taken back as far, and a
	// version taken over by later ones is read as far. The kept versions
	// and what each change was have no such end.
	HistoryLasts = historyDays * 24 * time.Hour
	historyDays  = 30
)

// Sentinel errors of versions.
var (
	ErrVersionName = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.version_name",
		fmt.Sprintf("a version's name is at most %d characters on one line", MaxVersionNameRunes),
		map[string]string{"max": strconv.Itoa(MaxVersionNameRunes)})
	ErrRevert = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.revert",
		"a page is taken back to one version or to one moment it already had", nil)
	ErrRevertPages = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.revert_pages",
		fmt.Sprintf("a page is taken back with at most %d pages under it", MaxRevertPages),
		map[string]string{"max": strconv.Itoa(MaxRevertPages)})
	ErrPrincipal = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.principal",
		"the principal whose changes are taken back is the GRN of a person or a bot", nil)
	// ErrHistory is a version from before the changes that are kept one
	// by one: past HistoryLasts, or before each was kept.
	ErrHistory = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.history",
		fmt.Sprintf("this page's changes are not kept one by one that far back, which is %d days at most: name a later version, "+
			"or take the whole page back to a version", historyDays), map[string]string{"days": strconv.Itoa(historyDays)})
	// ErrGrant is a change of several pages whose places or restrictions
	// changed since the caller was asked about them.
	ErrGrant = errorx.NewWithCode(errorx.KindAborted, "cowork.grant",
		"who may change these pages changed meanwhile: try again", nil)
	// ErrNotWritable is a change that would reach a page the caller may
	// not change. It names no page.
	ErrNotWritable = errorx.NewWithCode(errorx.KindPermissionDenied, "cowork.not_writable",
		"this would change a page under it that you may not change", nil)
)

// CauseKind is what a change was for.
type CauseKind string

// The causes of a change; one with none has the empty kind.
const (
	CauseItem     CauseKind = "item"
	CauseRevert   CauseKind = "revert"
	CauseTakeBack CauseKind = "takeBack"
)

// Cause is what a change was for, with the note its writer gave.
type Cause struct {
	Kind CauseKind
	// Page is the item worked on, for CauseItem.
	Page string
	// Version is the version taken back to, or since which a principal's
	// changes were taken back.
	Version int
	// At is the moment taken back to, where no version was named.
	At time.Time
	// Principal is whose changes were taken back.
	Principal string
	Note      string
}

// Said says whether the change's writer said anything of it.
func (c Cause) Said() bool { return c.Kind != "" || c.Note != "" }

// Change is one change to a page as its history keeps it.
type Change struct {
	Version int
	// Revision is the live revision the change's update was kept at, or
	// -1 where it changed no body.
	Revision int64
	By       string
	Why      Cause
	Was      Was
	// Marker stands for the changes made before each was kept.
	Marker bool
	At     time.Time
}

// Was is what the fields a change changed held before it. A null value
// is a field that held nothing.
type Was struct {
	Title      *string                    `json:"title,omitempty"`
	Properties map[string]json.RawMessage `json:"properties,omitempty"`
	Sheet      json.RawMessage            `json:"sheet,omitempty"`
	// OwnSheet is [Node.OwnSheet] beside Sheet, which the sheet alone
	// does not say. A change kept before it was recorded has none, and
	// every sheet kept then was a drawer's.
	OwnSheet *bool `json:"ownSheet,omitempty"`
}

var null = json.RawMessage("null")

// Empty says whether the change changed no field.
func (w Was) Empty() bool { return w.Title == nil && len(w.Properties) == 0 && w.Sheet == nil }

// WasOf answers what the change from before to after changed the fields
// from.
func WasOf(before, after Fields) (Was, error) {
	var w Was
	if before.Title != after.Title {
		w.Title = &before.Title
	}
	for id := range union(before.Properties, after.Properties) {
		if sameJSON(before.Properties[id], after.Properties[id]) {
			continue
		}
		if w.Properties == nil {
			w.Properties = map[string]json.RawMessage{}
		}
		if raw, ok := before.Properties[id]; ok {
			w.Properties[id] = raw
		} else {
			w.Properties[id] = null
		}
	}
	if !sameJSON(before.Sheet, after.Sheet) || before.OwnSheet != after.OwnSheet {
		raw, err := json.Marshal(before.Sheet)
		if err != nil {
			return Was{}, errorx.Wrap(err, "keep the sheet", errorx.KindInternal)
		}
		w.Sheet, w.OwnSheet = raw, &before.OwnSheet
	}
	return w, nil
}

func union(a, b Properties) map[string]bool {
	out := make(map[string]bool, len(a)+len(b))
	for id := range a {
		out[id] = true
	}
	for id := range b {
		out[id] = true
	}
	return out
}

// Fields are what a page holds beside its body.
type Fields struct {
	Title      string
	Properties Properties
	Sheet      *cowork.Sheet
	OwnSheet   bool
}

// FieldsOf are the fields of n.
func FieldsOf(n Node) Fields {
	return Fields{Title: n.Title, Properties: n.Properties, Sheet: n.Sheet, OwnSheet: n.OwnSheet}
}

// Before answers the fields as they were before the change that keeps
// w.
func (f Fields) Before(w Was) (Fields, error) {
	if w.Title != nil {
		f.Title = *w.Title
	}
	if len(w.Properties) > 0 {
		props := Properties{}
		for id, raw := range f.Properties {
			props[id] = raw
		}
		for id, raw := range w.Properties {
			if string(raw) == string(null) {
				delete(props, id)
			} else {
				props[id] = raw
			}
		}
		f.Properties = props
	}
	if w.Sheet != nil {
		var sheet *cowork.Sheet
		if err := json.Unmarshal(w.Sheet, &sheet); err != nil {
			return Fields{}, errorx.Wrap(err, "read a sheet's change", errorx.KindInternal)
		}
		f.Sheet, f.OwnSheet = sheet, w.OwnSheet != nil && *w.OwnSheet
	}
	return f, nil
}

// field names one thing a take-back decides on: the title, a value, or
// an entry of the sheet.
type field struct {
	of string
	id string
}

// The kinds of field, as an answer names them.
const (
	fieldTitle    = "title"
	fieldProperty = "property"
	fieldEntry    = "sheet"
	fieldView     = "view"
	// fieldOwn is an entry of the properties the page keeps to itself.
	fieldOwn = "ownProperty"
	// fieldTemplate is the body a new child starts with, which a sheet
	// holds beside its entries.
	fieldTemplate = "template"
	// fieldDrawer is the sheet's drawer mark, beside its entries too.
	fieldDrawer = "drawer"
)

func (f field) String() string {
	switch f.of {
	case fieldTitle:
		return fieldTitle
	case fieldTemplate, fieldDrawer:
		return fieldEntry + ":" + f.of
	}
	return f.of + ":" + f.id
}

func (f field) inSheet() bool { return f.of != fieldTitle && f.of != fieldProperty }

// held is what a field holds: its value as JSON, null where it holds
// none, and where it stands among its kind.
type held struct {
	raw json.RawMessage
	at  int
}

// all answers what every field holds.
func (f Fields) all() map[field]held {
	encode := func(v any) json.RawMessage {
		raw, err := json.Marshal(v)
		if err != nil {
			return null
		}
		return raw
	}
	out := map[field]held{{of: fieldTitle}: {raw: encode(f.Title)}}
	for id, raw := range f.Properties {
		out[field{fieldProperty, id}] = held{raw: raw}
	}
	sheet := Node{Sheet: f.Sheet}.SheetOf()
	for i, d := range sheet.Properties {
		out[field{fieldEntry, string(d.ID)}] = held{raw: encode(d), at: i}
	}
	for i, d := range sheet.Own {
		out[field{fieldOwn, string(d.ID)}] = held{raw: encode(d), at: i}
	}
	for i, v := range sheet.Views {
		out[field{fieldView, v.ID}] = held{raw: encode(v), at: i}
	}
	if sheet.Template != "" {
		out[field{of: fieldTemplate}] = held{raw: encode(sheet.Template)}
	}
	if sheet.Marked() {
		out[field{of: fieldDrawer}] = held{raw: encode(true)}
	}
	return out
}

func marks(s *cowork.Sheet) bool { return s != nil && s.Marked() }

// drawer says whether the page is a drawer where a node type is read
// off the sheet (ADR-0410).
func (f Fields) drawer() bool { return f.Sheet != nil && !f.OwnSheet }

// TakeBackFields answers now with the fields principal changed last put
// back to what they held before that principal's first change in
// changes, the newest first, and the fields someone else changed after,
// which stay. in is the page above, nil at the top. The sheet is put
// back first, so that a value is read by the properties it leaves. A
// property of the page's own that would go while a value of it stays
// is kept.
func TakeBackFields(now Fields, changes []Change, principal string, in *Node) (Fields, []string, error) {
	last := map[field]string{}
	back := map[field]held{}
	after := now
	// Who last changed whether the page is a drawer or its mark, and
	// whether it was one before principal's first such change, where they
	// made one.
	kindBy, changed, wasDrawer := "", false, false
	for _, c := range changes {
		before, err := after.Before(c.Was)
		if err != nil {
			return Fields{}, nil, err
		}
		if before.drawer() != after.drawer() || marks(before.Sheet) != marks(after.Sheet) {
			if kindBy == "" {
				kindBy = c.By
			}
			if c.By == principal {
				changed, wasDrawer = true, before.drawer()
			}
		}
		was, is := before.all(), after.all()
		for f := range is {
			if _, ok := was[f]; !ok {
				was[f] = held{raw: null, at: -1}
			}
		}
		for f, h := range was {
			if sameJSON(h.raw, is[f].raw) {
				continue
			}
			if last[f] == "" {
				last[f] = c.By
			}
			if c.By == principal {
				back[f] = h
			}
		}
		after = before
	}
	kept := []string{}
	var sheet, values []field
	out := now
	is := now.all()
	for _, f := range slices.SortedFunc(keys(back), func(a, b field) int { return strings.Compare(a.String(), b.String()) }) {
		h := back[f]
		current := is[f].raw
		if current == nil {
			current = null
		}
		switch {
		case last[f] != principal:
			kept = append(kept, f.String())
		case sameJSON(h.raw, current):
		case f.inSheet():
			sheet = append(sheet, f)
		default:
			values = append(values, f)
		}
	}
	sheet = slices.DeleteFunc(sheet, func(f field) bool {
		if f.of != fieldOwn || string(back[f].raw) != string(null) {
			return false
		}
		value := field{fieldProperty, f.id}
		left := is[value].raw
		if slices.Contains(values, value) {
			left = back[value].raw
		}
		if left == nil || string(left) == string(null) {
			return false
		}
		kept = append(kept, f.String())
		return true
	})
	if len(sheet) > 0 {
		next, err := out.putSheet(sheet, back)
		if err != nil {
			// What others put in the sheet since rests on what would go, as a
			// view on a property: the sheet stays as it is.
			for _, f := range sheet {
				kept = append(kept, f.String())
			}
		} else {
			out = next
		}
	}
	// The mark is one of the sheet's entries and is not all that makes a
	// drawer, so what the page is goes back by its own last change.
	switch {
	case out.Sheet == nil:
		out.OwnSheet = false
	case changed && kindBy == principal && wasDrawer:
		out.OwnSheet = false
	case changed && kindBy == principal:
		// A sheet that still gives the pages under it something is a
		// drawer's.
		out.OwnSheet = cowork.MadeForOwn(true, nil, *out.Sheet)
		if !out.OwnSheet {
			kept = append(kept, field{of: fieldDrawer}.String())
		}
	default:
		out.OwnSheet = cowork.MadeForOwn(now.OwnSheet, now.Sheet, *out.Sheet)
	}
	// Someone else decided what the page is after principal did.
	if changed && kindBy != principal && out.drawer() != wasDrawer {
		kept = append(kept, field{of: fieldDrawer}.String())
	}
	putValues := func(f Fields) (Fields, []string) {
		var refused []string
		defs := Defined(in, f.Sheet)
		for _, at := range values {
			next, ok := f.put(at, back[at], defs)
			if !ok {
				refused = append(refused, at.String())
				continue
			}
			f = next
		}
		return f, refused
	}
	before := out
	out, refused := putValues(out)
	// A to-do or a schedule is not made a drawer (ADR-0410).
	marking := marks(out.Sheet) && !marks(now.Sheet)
	if (marking || out.drawer() && !now.drawer()) &&
		(tasked(out.Properties) || !now.drawer() && tasked(now.Properties)) {
		unmarked := *out.Sheet
		if marking {
			unmarked.SetMark(nil)
		}
		switch {
		case now.drawer():
			out.Sheet = &unmarked
		case cowork.MadeForOwn(true, nil, unmarked):
			out.Sheet, out.OwnSheet = &unmarked, true
		default:
			// What would come back makes a drawer without the mark too: the
			// sheet stays as it is, and the values are read by it.
			for _, f := range sheet {
				kept = append(kept, f.String())
			}
			before.Sheet, before.OwnSheet = now.Sheet, now.OwnSheet
			out, refused = putValues(before)
		}
		kept = append(kept, field{of: fieldDrawer}.String())
	}
	kept = append(kept, refused...)
	slices.Sort(kept)
	return out, slices.Compact(kept), nil
}

func keys(m map[field]held) func(yield func(field) bool) {
	return func(yield func(field) bool) {
		for f := range m {
			if !yield(f) {
				return
			}
		}
	}
}

// put sets the title or a value, and refuses a value the page's
// properties no longer read.
func (f Fields) put(at field, h held, defs cowork.Defined) (Fields, bool) {
	if at.of == fieldTitle {
		var title string
		if json.Unmarshal(h.raw, &title) != nil {
			return f, false
		}
		f.Title = title
		return f, true
	}
	props := Properties{}
	for id, raw := range f.Properties {
		if id != at.id {
			props[id] = raw
		}
	}
	if string(h.raw) != string(null) {
		one := Properties{at.id: h.raw}
		if len(defs.Fit(one.Values(defs))) == 0 {
			return f, false
		}
		props[at.id] = h.raw
	}
	f.Properties = props
	return f, true
}

// putSheet sets the entries fields of the sheet to what back holds of
// them.
func (f Fields) putSheet(fields []field, back map[field]held) (Fields, error) {
	sheet := Node{Sheet: f.Sheet}.SheetOf()
	sheet.Properties = slices.Clone(sheet.Properties)
	sheet.Views = slices.Clone(sheet.Views)
	sheet.Own = slices.Clone(sheet.Own)
	for _, at := range fields {
		h := back[at]
		var err error
		switch at.of {
		case fieldEntry:
			sheet.Properties, err = putEntry(sheet.Properties, h, func(d cowork.Definition) bool { return string(d.ID) == at.id })
		case fieldOwn:
			sheet.Own, err = putEntry(sheet.Own, h, func(d cowork.Definition) bool { return string(d.ID) == at.id })
		case fieldView:
			sheet.Views, err = putEntry(sheet.Views, h, func(v cowork.View) bool { return v.ID == at.id })
		case fieldTemplate:
			sheet.Template = ""
			if string(h.raw) != string(null) {
				err = json.Unmarshal(h.raw, &sheet.Template)
			}
		case fieldDrawer:
			var mark *bool
			if string(h.raw) != string(null) {
				err = json.Unmarshal(h.raw, &mark)
			}
			sheet.SetMark(mark)
		}
		if err != nil {
			return f, errorx.Wrap(err, "take a sheet's entry back", errorx.KindInternal)
		}
	}
	if err := sheet.Check(f.Sheet); err != nil {
		return f, err
	}
	f.Sheet = &sheet
	return f, nil
}

// putEntry replaces the entry is finds by the one h holds, puts it
// where it stood where there is none, and takes it out where h holds
// nothing.
func putEntry[T any](entries []T, h held, is func(T) bool) ([]T, error) {
	i := slices.IndexFunc(entries, is)
	if string(h.raw) == string(null) {
		if i >= 0 {
			entries = slices.Delete(entries, i, i+1)
		}
		return entries, nil
	}
	var e T
	if err := json.Unmarshal(h.raw, &e); err != nil {
		return nil, err
	}
	if i >= 0 {
		entries[i] = e
		return entries, nil
	}
	return slices.Insert(entries, min(h.at, len(entries)), e), nil
}

// TakeBackBody answers undo, an update Engine.TakeBack made of a page's
// updates, and the body it leaves in the page whose state is now. The
// update is nil where it changes nothing.
func TakeBackBody(e Engine, kind NodeKind, undo []byte, now LiveState) ([]byte, string, error) {
	d, err := open(e, now)
	if err != nil {
		return nil, "", err
	}
	defer d.Close()
	was, err := d.Text()
	if err != nil {
		return nil, "", err
	}
	if err := d.Apply(undo); err != nil {
		return nil, "", err
	}
	if pending, err := d.Pending(); err != nil {
		return nil, "", err
	} else if pending {
		return nil, "", errorx.New(errorx.KindInternal, "taking changes back builds on edits the page does not hold")
	}
	body, err := d.Text()
	if err != nil {
		return nil, "", err
	}
	if body == was {
		return nil, was, nil
	}
	return undo, body, BodyOf(kind, body)
}

// VersionName checks a name for a version; an empty one takes it off.
func VersionName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > MaxVersionNameRunes || !text(s) || strings.ContainsAny(s, "\t\r\n") {
		return "", ErrVersionName
	}
	return s, nil
}

// Grant is the pages a call that reaches past the page it names may
// change: Pages, which the policy service was asked about, and Stamp,
// what decided their access as it stood then (Writes). A page it does
// not hold refuses the call. Tasks is, by page, whom the call gives its
// task back to, with whom the page is shared for that.
type Grant struct {
	Pages map[string]bool
	Stamp string
	Tasks map[string]GivenBack
}

// GivenBack is a task a revert or a take-back gives back to To.
type GivenBack struct {
	To string
	Given
}

// UnaskedError refuses a revert or a take-back that gives tasks back to
// people its grant does not answer for: To is whom, by page.
type UnaskedError struct{ To map[string]string }

func (*UnaskedError) Error() string { return ErrGrant.Error() }

// Unwrap makes it an ErrGrant.
func (*UnaskedError) Unwrap() error { return ErrGrant }

// Writes are the pages a revert or a take-back of a page may change,
// itself among them, and what decides who may as it stands: the
// restrictions, shares and places of those pages and of the ones above.
type Writes struct {
	Pages []string
	Stamp string
}

// Revert is where a page goes back to: Version, or the moment At where
// Version is 0; with Under, the pages under it too.
type Revert struct {
	Version int
	At      time.Time
	Under   bool
	Note    string
	Grant   Grant
}

// Check answers the revert with its note trimmed, or refuses it.
func (r Revert) Check() (Revert, error) {
	if r.Version < 0 || (r.Version == 0) == r.At.IsZero() {
		return Revert{}, ErrRevert
	}
	var err error
	r.Note, err = Note(r.Note)
	return r, err
}

// RevertOutcome is what a revert did to a page.
type RevertOutcome string

// The outcomes of a revert.
const (
	RevertChanged  RevertOutcome = "changed"
	RevertTrashed  RevertOutcome = "trashed"
	RevertRestored RevertOutcome = "restored"
)

// Reverted is a page a revert changed, with its version where its
// content went back.
type Reverted struct {
	Page    string
	Outcome RevertOutcome
	Version int
}

// TakeBack names whose changes to a page are taken back: Principal's,
// made after the version Since.
type TakeBack struct {
	Principal string
	Since     int
	Note      string
	Grant     Grant
}

// Check answers the take-back with its note trimmed, or refuses it.
func (t TakeBack) Check() (TakeBack, error) {
	if t.Since < 1 {
		return TakeBack{}, ErrVersion
	}
	if _, err := grn.Parse(t.Principal); err != nil {
		return TakeBack{}, ErrPrincipal
	}
	var err error
	t.Note, err = Note(t.Note)
	return t, err
}

// VersionStore keeps what takes a page's changes back.
type VersionStore interface {
	EditStore
	// Writes answers the pages a revert of id, with those under it where
	// under is set, or a take-back in it may change.
	Writes(ctx context.Context, org grn.GRN, id, reach string, under bool) (Writes, error)
	// Revert takes a page, or it and the pages under it, back, and
	// answers each page it changed, this one first. ErrGrant is a Grant
	// made before who may change them changed.
	Revert(ctx context.Context, org grn.GRN, editor, id, reach string, to Revert) ([]Reverted, error)
	// TakeBack takes back one principal's changes to a page, and answers
	// the version that made, 0 where there was nothing to take back, and
	// the fields it left because someone else changed them after.
	TakeBack(ctx context.Context, org grn.GRN, editor, id, reach string, of TakeBack) (version int, kept []string, err error)
	// NameVersion names a version of a page; an empty name takes it off.
	NameVersion(ctx context.Context, org grn.GRN, id, reach string, version int, name string) (NodeVersion, error)
	NoticeStore
}

// NoticeKind is what a change to a page tells a person.
type NoticeKind string

// The kinds of notice.
const (
	// NoticeMentioned is a page that newly mentions them.
	NoticeMentioned NoticeKind = "mentioned"
	// NoticeReplied is a comment in a conversation they wrote in (garam
	// ADR-0379). Comments alone tell it.
	NoticeReplied NoticeKind = "replied"
	// NoticeAssigned is a page whose values newly name them.
	NoticeAssigned NoticeKind = "assigned"
	// NoticeReview is an item in review that waits on them, that they
	// answer for, or that their bot put there.
	NoticeReview NoticeKind = "review"
	// NoticeDone is an item done that they asked for or answer for.
	NoticeDone NoticeKind = "done"
)

// Notice is what someone else's change tells a person or a bot: one for
// each page and person, the latest, and one for each comment and whoever
// it tells. On a page of an organization Org is set; on the copy of a
// personal page Share is the reader's share of it, or, for its owner,
// Page is its ID on their PC.
type Notice struct {
	ID, Page, Title string
	Org             grn.GRN
	OrgName         string
	Share           string
	// Comment is the comment it is of, and Thread the conversation that
	// is in, both '' for a change to the page.
	Comment, Thread string
	By, ByName      string
	// ByLook is that of a bot on an errand, none on any other.
	ByLook botlook.Look
	Kind   NoticeKind
	At     time.Time
	Read   bool
}

// Telling is whom a change tells one thing.
type Telling struct {
	Kind NoticeKind
	Whom []string
	// Owner says that the person whose bot made the change is told too.
	Owner bool
}

// Tells answers whom the change from before to after tells what, before
// being nil for a new page: whom it newly mentions and names, and, where
// the page is a task (garam ADR-0377), whoever a review newly waits on
// and whoever asked for one that is done, each beside whoever answers
// for it. An item put in review also tells the owner of the bot that put
// it there. The editor is never told, and of two things told to one
// person the later stands.
func Tells(before *Node, after Node) []Telling {
	var was Node
	if before != nil {
		was = *before
	}
	from, to := TaskOf(was), TaskOf(after)
	entered := func(s cowork.Status) bool { return StatusOf(to) == s && (before == nil || StatusOf(from) != s) }
	out := []Telling{}
	tell := func(kind NoticeKind, owner bool, whom ...string) {
		if whom = newly(nil, whom, after.Editor); owner || len(whom) > 0 {
			out = append(out, Telling{Kind: kind, Whom: append([]string{}, whom...), Owner: owner})
		}
	}
	tell(NoticeMentioned, false, newly(Mentions(was.Body), Mentions(after.Body), after.Editor)...)
	tell(NoticeAssigned, false, newly(CalledOn(was), CalledOn(after), after.Editor)...)
	switch review := entered(cowork.StatusReview); {
	case review || StatusOf(to) == cowork.StatusReview && from.Next != to.Next:
		tell(NoticeReview, review, to.Next, to.Accountable)
	case entered(cowork.StatusDone):
		tell(NoticeDone, false, to.RequestedBy, to.Accountable)
	}
	return out
}
