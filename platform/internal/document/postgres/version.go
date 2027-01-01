package postgres

import (
	"context"
	"errors"
	"math"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The kinds of a version, as its row keeps them.
const (
	kindCreate     = "create"
	kindEdit       = "edit"
	kindProperties = "properties"
	kindSheet      = "sheet"
	kindMove       = "move"
	kindTrash      = "trash"
	kindRestore    = "restore"
	kindFile       = "file"
	kindRun        = "run"
	kindRevert     = "revert"
	kindTakeBack   = "takeBack"
)

// automatic says whether a version of the kind takes later changes in.
func automatic(kind string) bool {
	return kind == kindEdit || kind == kindProperties || kind == kindSheet
}

// unrevised stands for the live revision of a change to no live text.
const unrevised int64 = -1

// write says how a change to a page is kept.
type write struct {
	kind string
	why  document.Cause
	// more are what the other edits written with this one were for.
	more []document.Cause
	// live is the page's Yjs state where the caller has read it, and
	// update what makes the new body out of it. Where they are not set
	// the update is made from the two texts.
	live   *document.LiveState
	update []byte
	// task is what the write does to the page's task where it is a move,
	// and nil where that follows from the values (document.Written).
	task *document.TaskWrite
	// status is that the write names the page's status itself, which is
	// kept then where it gives the task to someone else.
	status bool
	// back gives the page's task back to whom putBack makes its assignee.
	back func(cur document.Node, to string) error
	// quiet tells nobody of the change.
	quiet bool
	// loses is which pages under the page a new sheet may take a value
	// from, nil where it is none.
	loses func(id string) bool
}

// keep writes next, a change to cur by next.Editor, to cur's row, makes
// a new body its Yjs state's by one update, so the people editing it
// receive it (ADR-0338 decision 3), and records the change.
func (s *Store) keep(ctx context.Context, q *queries, org grn.GRN, cur document.Node, next *document.Node, w write) error {
	pid, err := nodeID(cur.ID)
	if err != nil {
		return err
	}
	if w.task == nil {
		if w.task, err = written(ctx, q, org, pid, &cur, next, w.status); err != nil {
			return err
		}
	}
	if err := q.keepsTask(cur, *next); err != nil {
		return err
	}
	rev := unrevised
	if document.Live(cur.Kind) && next.Body != cur.Body {
		if w.live == nil {
			// The state is made here where the page has none, so what the
			// body said before is kept with it.
			st, err := s.live(ctx, q, org, cur)
			if err != nil {
				return err
			}
			w.live = &st
		}
		if w.update == nil {
			if w.update, err = document.TextUpdate(s.engine, cur.Kind, *w.live, next.Body); err != nil {
				return err
			}
		}
	}
	// The page's row takes its new size, a version of that size is kept
	// beside it, and so is the update.
	bytes, err := weight(*next)
	if err != nil {
		return err
	}
	if err := fits(ctx, q, org, 2*bytes+int64(len(w.update))-cur.Size); err != nil {
		return err
	}
	if w.update != nil {
		if rev, err = s.keepLive(ctx, q, org, pid, *w.live, next.Editor, w.update); err != nil {
			return err
		}
	}
	next.Links = document.Links(next.Body)
	row, err := q.updateNode(ctx, org, *next)
	if err != nil {
		return err
	}
	next.ChangedAt, next.Outside = row.ChangedAt.Time, row.Outside
	if next.Size, err = refreshSize(ctx, q, pid); err != nil {
		return err
	}
	if err := s.record(ctx, q, org, &cur, *next, w, rev); err != nil {
		return err
	}
	return recordTask(ctx, q, org, *next, w.task)
}

// recordHeld records a change of kind the transaction already made to
// the row of cur, and reads the page back.
func (s *Store) recordHeld(ctx context.Context, q *queries, org grn.GRN, cur document.Node, kind string) (document.Node, error) {
	pid := mustID(cur.ID)
	if _, err := refreshSize(ctx, q, pid); err != nil {
		return document.Node{}, err
	}
	next, err := readHeld(ctx, q, org, pid)
	if err != nil {
		return document.Node{}, err
	}
	return next, s.record(ctx, q, org, &cur, next, write{kind: kind}, unrevised)
}

// record keeps the page's row as it now stands, next, as its current
// version, with the change that made it from before, nil for a new
// page. Every write goes through it, so none is missing from the
// history.
func (s *Store) record(ctx context.Context, q *queries, org grn.GRN, before *document.Node, next document.Node, w write, rev int64) error {
	if err := s.mentionsNobody(before, next); err != nil {
		return err
	}
	if err := keepVersion(ctx, q, org, before, next, w.kind); err != nil {
		return err
	}
	var was document.Was
	if before != nil {
		var err error
		if was, err = document.WasOf(document.FieldsOf(*before), document.FieldsOf(next)); err != nil {
			return err
		}
	}
	if err := q.insertChange(ctx, org, next, w.why, was, rev); err != nil {
		return err
	}
	for _, why := range w.more {
		if err := q.insertChange(ctx, org, next, why, document.Was{}, rev); err != nil {
			return err
		}
	}
	if err := announcePage(ctx, q, before, next, was); err != nil {
		return err
	}
	if w.quiet {
		return nil
	}
	return tell(ctx, q, org, before, next)
}

// keepVersion keeps the page's row as its current version. An automatic
// one takes the place of the one before it while that is open: under
// document.VersionLasts old, with fewer than document.VersionBlocks
// blocks changed in it, and named by nobody.
func keepVersion(ctx context.Context, q *queries, org grn.GRN, before *document.Node, next document.Node, kind string) error {
	pid := mustID(next.ID)
	of := versionOf{kind: kind, editor: next.Editor}
	// A body no Yjs state keeps the history of is a version for each of
	// its changes.
	of.opens = automatic(kind) && before != nil && (before.Body == next.Body || document.Live(next.Kind))
	if of.opens {
		open, err := q.OpenVersion(ctx, db.OpenVersionParams{
			NodeID: pid, Version: int32(before.Version), LastsSeconds: document.VersionLasts.Seconds(),
		})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return pgxerr.Classify(err, "read the open version", nil, nil)
		default:
			from, err := q.bodyBefore(ctx, org, pid, open)
			if err != nil {
				return err
			}
			if document.BlocksChanged(from, before.Body) >= document.VersionBlocks {
				break
			}
			if err := q.DeleteNodeVersion(ctx, db.DeleteNodeVersionParams{NodeID: pid, Version: int32(before.Version)}); err != nil {
				return pgxerr.Classify(err, "take over the open version", nil, nil)
			}
			of.openedAt = open.OpenedAt
			if open.Kind != kind {
				of.kind = kindEdit
			}
		}
	}
	return q.insertVersion(ctx, org, next, of)
}

func optionalText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func moment(at time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: at, Valid: !at.IsZero()}
}

// changesOf answers the changes that made the versions after one up to
// another, the first first.
func changesOf(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID, after, through int) ([]document.Change, error) {
	rows, err := q.ListChanges(ctx, db.ListChangesParams{NodeID: pid, AfterVersion: int32(after), Through: int32(through)})
	if err != nil {
		return nil, pgxerr.Classify(err, "read a page's changes", nil, nil)
	}
	out := make([]document.Change, 0, len(rows))
	for _, r := range rows {
		c, err := q.openChange(ctx, org, pid, r)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// announcePage tells the streams open on a page, and on the pages it is
// and was under, that its fields or its place changed.
func announcePage(ctx context.Context, q *queries, before *document.Node, next document.Node, was document.Was) error {
	// A template is in no tree a change of it could be shown in (garam
	// ADR-0436).
	if next.IsTemplate() {
		return nil
	}
	if before != nil && was.Empty() && before.Parent == next.Parent && before.Position == next.Position &&
		(before.TrashedAt == nil) == (next.TrashedAt == nil) && sameFile(before.File, next.File) {
		return nil
	}
	on := []string{next.ID, next.Parent}
	if before != nil && before.Parent != next.Parent {
		on = append(on, before.Parent)
	}
	for _, id := range on {
		if id == "" {
			continue
		}
		if err := announce(ctx, q, liveAnnouncement{Node: id, Page: next.ID, Version: next.Version}); err != nil {
			return err
		}
	}
	return nil
}

func sameFile(a, b *document.FileInfo) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

// tell keeps what the change tells the people it calls on. What is in
// the bots' memory calls on nobody.
func tell(ctx context.Context, q *queries, org grn.GRN, before *document.Node, next document.Node) error {
	tells := document.Tells(before, next)
	if len(tells) == 0 || next.IsTemplate() {
		return nil
	}
	pid := mustID(next.ID)
	memory, err := underMemory(ctx, q, org, pid)
	if err != nil || memory {
		return err
	}
	moved, err := q.moved(ctx, org)
	if err != nil {
		return err
	}
	if moved {
		// A page's properties tell nobody once the tasks are rows of the
		// base (garam ADR-0475 decision 15).
		for _, t := range tells {
			if t.Kind != document.NoticeMentioned {
				continue
			}
			if err := addEvents(ctx, q, org, orgservice.Mentioned, eventLink(org, pid), "", next.Editor, t.Whom); err != nil {
				return err
			}
		}
		return nil
	}
	for _, t := range tells {
		if err := q.PutNotices(ctx, db.PutNoticesParams{
			NodeID: pid, ByGrn: next.Editor, Kind: string(t.Kind), OrgGrn: org.String(), Whom: t.Whom, Owner: t.Owner,
			ErrandID: q.onErrand(),
		}); err != nil {
			return pgxerr.Classify(err, "tell of a change", nil, nil)
		}
	}
	return nil
}

// Versions implements document.NodeStore: newest first, without their
// bodies.
func (s *Store) Versions(ctx context.Context, org grn.GRN, id, reach string) ([]document.NodeVersion, error) {
	if _, err := s.node(ctx, org, id, reach); err != nil {
		return nil, err
	}
	pid := mustID(id)
	q := s.reads()
	rows, err := q.ListNodeVersions(ctx, db.ListNodeVersionsParams{OrgGrn: org.String(), NodeID: pid})
	if err != nil {
		return nil, pgxerr.Classify(err, "list versions", nil, nil)
	}
	out := make([]document.NodeVersion, 0, len(rows))
	for _, r := range rows {
		v, err := q.openVersion(ctx, org, id, db.GetNodeVersionRow(r))
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, creditVersions(ctx, q, org, pid, out)
}

// creditVersions fills in whose changes each version holds and what
// they were for. versions are all of the page's, newest first.
func creditVersions(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID, versions []document.NodeVersion) error {
	authors, err := q.VersionAuthors(ctx, pid)
	if err != nil {
		return pgxerr.Classify(err, "read who changed the versions", nil, nil)
	}
	by := map[int][]string{}
	for _, a := range authors {
		by[int(a.Version)] = append(by[int(a.Version)], a.ByGrn)
	}
	on, err := q.ErrandAuthors(ctx, db.ErrandAuthorsParams{NodeID: pid, Through: math.MaxInt32})
	if err != nil {
		return pgxerr.Classify(err, "read who wrote on an errand", nil, nil)
	}
	ofTasks, err := q.creditTaskErrands(ctx, org, pid, 0, math.MaxInt32)
	if err != nil {
		return err
	}
	said, err := q.SaidChanges(ctx, pid)
	if err != nil {
		return pgxerr.Classify(err, "read what the versions were for", nil, nil)
	}
	next, wrote, tasked := 0, 0, 0
	for i := len(versions) - 1; i >= 0; i-- {
		v := &versions[i]
		for ; wrote < len(on) && int(on[wrote].Version) <= v.Version; wrote++ {
			if v.On, err = creditErrand(v.On, on[wrote]); err != nil {
				return err
			}
		}
		for ; tasked < len(ofTasks) && ofTasks[tasked].version <= v.Version; tasked++ {
			v.On = credit(v.On, ofTasks[tasked].who)
		}
		if who := by[v.Version]; who != nil {
			v.Authors = who
		}
		for ; next < len(said) && int(said[next].Version) <= v.Version; next++ {
			r := said[next]
			c, err := q.openChange(ctx, org, pid, db.ListChangesRow{
				ID: r.ID, KeyVersion: r.KeyVersion, Version: r.Version, ByGrn: r.ByGrn, Cause: r.Cause, CausePage: r.CausePage, CauseVersion: r.CauseVersion,
				CauseAt: r.CauseAt, CausePrincipal: r.CausePrincipal, Note: r.Note, At: r.At,
			})
			if err != nil {
				return err
			}
			v.Causes = append(v.Causes, c)
		}
	}
	return nil
}

// creditErrands puts into v who made a change it holds on an errand,
// from the first of its changes, which made the version from.
func creditErrands(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID, v *document.NodeVersion, from int) error {
	on, err := q.ErrandAuthors(ctx, db.ErrandAuthorsParams{NodeID: pid, AfterVersion: int32(from - 1), Through: int32(v.Version)})
	if err != nil {
		return pgxerr.Classify(err, "read who wrote on an errand", nil, nil)
	}
	for _, a := range on {
		if v.On, err = creditErrand(v.On, a); err != nil {
			return err
		}
	}
	ofTasks, err := q.creditTaskErrands(ctx, org, pid, int32(from-1), int32(v.Version))
	for _, a := range ofTasks {
		v.On = credit(v.On, a.who)
	}
	return err
}

// Version implements document.NodeStore. A number later changes were
// taken over is read as the page stood at it.
func (s *Store) Version(ctx context.Context, org grn.GRN, id, reach string, v int) (document.NodeVersion, error) {
	n, err := s.node(ctx, org, id, reach)
	if err != nil {
		return document.NodeVersion{}, err
	}
	pid := mustID(id)
	q := s.reads()
	row, err := q.GetNodeVersion(ctx, db.GetNodeVersionParams{OrgGrn: org.String(), NodeID: pid, Version: int32(v)})
	if errors.Is(err, pgx.ErrNoRows) {
		got, err := s.versionAt(ctx, q, org, n, v, nil)
		if err != nil {
			return document.NodeVersion{}, err
		}
		return got, creditErrands(ctx, q, org, pid, &got, v)
	}
	if err != nil {
		return document.NodeVersion{}, pgxerr.Classify(err, "read version", document.ErrVersion, nil)
	}
	got, err := q.openVersion(ctx, org, id, row)
	if err != nil {
		return document.NodeVersion{}, err
	}
	rows, err := q.ChangesOfVersion(ctx, db.ChangesOfVersionParams{NodeID: pid, Version: int32(v)})
	if err != nil {
		return document.NodeVersion{}, pgxerr.Classify(err, "read who changed the version", nil, nil)
	}
	if len(rows) > 0 {
		// The changes it holds are those since the version kept before.
		if err := creditErrands(ctx, q, org, pid, &got, int(rows[0].Version)); err != nil {
			return document.NodeVersion{}, err
		}
	}
	var authors []string
	for _, r := range rows {
		c, err := q.openChange(ctx, org, pid, db.ListChangesRow(r))
		if err != nil {
			return document.NodeVersion{}, err
		}
		if !c.Marker && !slices.Contains(authors, c.By) {
			authors = append(authors, c.By)
		}
		if c.Why.Said() {
			got.Causes = append(got.Causes, c)
		}
	}
	if authors != nil {
		got.Authors = authors
	}
	return got, nil
}

// versionAt answers cur as it stood at version v: the version kept
// there, or, where later changes were taken into it, the one kept after
// with those changes taken back out. ErrVersion is a number the page
// never had, or had before each change was kept, and ErrHistory one
// whose text is past document.HistoryLasts. read holds the texts
// already made out of the updates, and takes this one in.
func (s *Store) versionAt(ctx context.Context, q *queries, org grn.GRN, cur document.Node, v int, read texts) (document.NodeVersion, error) {
	if v < 1 || v > cur.Version {
		return document.NodeVersion{}, document.ErrVersion
	}
	pid := mustID(cur.ID)
	row, err := q.VersionFrom(ctx, db.VersionFromParams{NodeID: pid, Version: int32(v)})
	if err != nil {
		return document.NodeVersion{}, pgxerr.Classify(err, "read version", document.ErrVersion, nil)
	}
	kept, err := q.openVersion(ctx, org, cur.ID, db.GetNodeVersionRow(row))
	if err != nil || kept.Version == v {
		return kept, err
	}
	changes, err := changesOf(ctx, q, org, pid, v-1, kept.Version)
	if err != nil {
		return document.NodeVersion{}, err
	}
	made := slices.IndexFunc(changes, func(c document.Change) bool { return c.Version > v })
	if made <= 0 || changes[made-1].Marker {
		return document.NodeVersion{}, document.ErrVersion
	}
	fields := document.FieldsOf(document.Node{Title: kept.Title, Properties: kept.Properties, Sheet: kept.Sheet, OwnSheet: kept.OwnSheet})
	revised := false
	for _, c := range slices.Backward(changes[made:]) {
		if fields, err = fields.Before(c.Was); err != nil {
			return document.NodeVersion{}, err
		}
		revised = revised || c.Revision >= 0
	}
	own := changes[made-1]
	out := document.NodeVersion{
		Version: v, Kind: kindEdit, Title: fields.Title, Parent: kept.Parent, Body: kept.Body, Properties: fields.Properties,
		Sheet: fields.Sheet, FileID: kept.FileID, Editor: own.By, Authors: []string{own.By}, At: own.At,
	}
	out.OwnSheet = fields.OwnSheet
	if !revised {
		return out, nil
	}
	at := textAt{cur.ID, v}
	if body, ok := read[at]; ok {
		out.Body = body
		return out, nil
	}
	st, err := s.liveAt(ctx, q, org, pid, v)
	if err != nil {
		return document.NodeVersion{}, err
	}
	if out.Body, err = document.TextOf(s.engine, st); err != nil {
		return document.NodeVersion{}, err
	}
	if read != nil {
		read[at] = out.Body
	}
	return out, nil
}

// texts are bodies of past versions made out of the updates. What a
// page said at a version does not change, so one read before the page
// was locked holds after.
type texts map[textAt]string

type textAt struct {
	page    string
	version int
}

// liveAt answers the Yjs state a page had at version v.
func (s *Store) liveAt(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID, v int) (document.LiveState, error) {
	at, err := q.RevisionAt(ctx, db.RevisionAtParams{NodeID: pid, Version: int32(v)})
	if err != nil {
		return document.LiveState{}, pgxerr.Classify(err, "read the version's revision", nil, nil)
	}
	return stateAt(ctx, q, org, pid, at)
}

// stateAt answers the Yjs state a page had at a revision, ErrHistory
// where what makes it is no longer kept.
func stateAt(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID, revision int64) (document.LiveState, error) {
	st, err := q.liveCheckpoint(ctx, org, pid, revision)
	if err != nil {
		return document.LiveState{}, err
	}
	rows, err := updatesBetween(ctx, q, org, pid, st.Revision, revision)
	if err != nil {
		return document.LiveState{}, err
	}
	st.Revision, st.Updates = revision, make([][]byte, len(rows))
	for i, u := range rows {
		st.Updates[i] = u.data
	}
	return st, nil
}

// updatesBetween answers every update after one revision up to another,
// ErrHistory where one of them is gone.
func updatesBetween(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID, after, through int64) ([]liveUpdate, error) {
	rows, err := q.liveUpdates(ctx, org, pid, after, through)
	if err != nil {
		return nil, err
	}
	// The revisions are unique and in order, so none is missing where
	// there are as many as they span.
	if int64(len(rows)) != through-after {
		return nil, document.ErrHistory
	}
	return rows, nil
}

// NameVersion implements document.VersionStore.
func (s *Store) NameVersion(ctx context.Context, org grn.GRN, id, reach string, v int, name string) (document.NodeVersion, error) {
	name, err := document.VersionName(name)
	if err != nil {
		return document.NodeVersion{}, err
	}
	err = s.tx(ctx, org, "name version", func(q *queries) error {
		cur, err := lockChangeable(ctx, q, org, id, reach)
		if err != nil {
			return err
		}
		was, err := s.versionAt(ctx, q, org, cur, v, nil)
		if err != nil {
			return err
		}
		if err := s.keepAgain(ctx, q, org, cur, was); err != nil {
			return err
		}
		was.Name = name
		return q.setVersion(ctx, org, cur.ID, was)
	})
	if err != nil {
		return document.NodeVersion{}, err
	}
	return s.Version(ctx, org, id, reach, v)
}

// keepAgain keeps was, a version of cur, as one of its own where later
// changes were taken into it.
func (s *Store) keepAgain(ctx context.Context, q *queries, org grn.GRN, cur document.Node, was document.NodeVersion) error {
	_, err := q.GetNodeVersion(ctx, db.GetNodeVersionParams{OrgGrn: org.String(), NodeID: mustID(cur.ID), Version: int32(was.Version)})
	if !errors.Is(err, pgx.ErrNoRows) {
		return pgxerr.Classify(err, "read version", nil, nil)
	}
	n := versionNode(cur.ID, was)
	bytes, err := weight(n)
	if err != nil {
		return err
	}
	if err := fits(ctx, q, org, bytes); err != nil {
		return err
	}
	return q.insertVersion(ctx, org, n, versionOf{kind: kindEdit, editor: was.Editor, at: was.At})
}

// lockChangeable locks a page the call may change: neither reserved nor
// a bot's home page nor in the trash.
func lockChangeable(ctx context.Context, q *queries, org grn.GRN, id, reach string) (document.Node, error) {
	n, err := lock(ctx, q, org, id, reach)
	if err != nil {
		return document.Node{}, err
	}
	if n.Reserved != "" || n.ID == reach {
		return document.Node{}, document.ErrReserved
	}
	if n.TrashedAt != nil {
		return document.Node{}, document.ErrTrashed
	}
	return n, nil
}

// putBack keeps next, cur with its content taken back, and what follows
// from it: the children's values where the sheet changed, whom its task
// is given back to, and the wakes a meeting owes.
func (s *Store) putBack(ctx context.Context, q *queries, org grn.GRN, cur document.Node, next *document.Node, w write) error {
	w.quiet = true
	next.Version = cur.Version + 1
	if err := s.keep(ctx, q, org, cur, next, w); err != nil {
		return err
	}
	was, err := document.WasOf(document.FieldsOf(cur), document.FieldsOf(*next))
	if err != nil {
		return err
	}
	if was.Sheet != nil {
		if err := s.refit(ctx, q, org, *next, w); err != nil {
			return err
		}
	}
	memory, err := underMemory(ctx, q, org, mustID(cur.ID))
	if err != nil {
		return err
	}
	if to := next.Assignee(); !memory && to != "" && to != cur.Assignee() {
		if err := w.back(cur, to); err != nil {
			return err
		}
	}
	return planWakes(ctx, q, org, *next, memory)
}

// parentOf reads the page cur is under, nil at the top.
func parentOf(ctx context.Context, q *queries, org grn.GRN, cur document.Node) (*document.Node, error) {
	if cur.Parent == "" {
		return nil, nil
	}
	p, err := readHeld(ctx, q, org, mustID(cur.Parent))
	return &p, err
}

// undone is what undoes one principal's changes to a page's text, made
// for the text as it stood at revision.
type undone struct {
	revision int64
	update   []byte
}

// undo makes what undoes, in the page's text as it stands, the updates
// the principal of made after its version. The update is nil where they
// made none.
func (s *Store) undo(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID, of document.TakeBack) (*undone, error) {
	revision, err := q.LiveRevision(ctx, pid)
	if err != nil {
		return nil, pgxerr.Classify(err, "read the live revision", nil, nil)
	}
	out := &undone{revision: revision}
	if revision < 0 {
		// Nobody has changed the body since the page was made.
		return out, nil
	}
	since, err := s.liveAt(ctx, q, org, pid, of.Since)
	if err != nil {
		return nil, err
	}
	rows, err := updatesBetween(ctx, q, org, pid, since.Revision, revision)
	if err != nil {
		return nil, err
	}
	updates, mine := make([][]byte, len(rows)), make([]bool, len(rows))
	for i, u := range rows {
		updates[i], mine[i] = u.data, u.editor == of.Principal
	}
	if !slices.Contains(mine, true) {
		return out, nil
	}
	state, err := document.Fold(s.engine, since)
	if err != nil {
		return nil, err
	}
	if out.update, err = s.engine.TakeBack(state, updates, mine); err != nil {
		return nil, err
	}
	return out, nil
}

// errWritten is a page written while what it takes was made outside its
// lock.
var errWritten = errorx.New(errorx.KindAborted, "the page was written meanwhile")

// takeBackTries is how often what undoes the changes is made with the
// page unlocked, before it is made under the lock.
const takeBackTries = 3

// TakeBack implements document.VersionStore. What undoes the changes is
// made before the page is locked, over as many updates as there are,
// and made again where the page was written since.
func (s *Store) TakeBack(ctx context.Context, org grn.GRN, editor, id, reach string, of document.TakeBack) (version int, kept []string, err error) {
	if of, err = of.Check(); err != nil {
		return 0, nil, err
	}
	q := s.reads()
	cur, err := s.node(ctx, org, id, reach)
	if err != nil {
		return 0, nil, err
	}
	for range takeBackTries {
		made, err := s.undo(ctx, q, org, mustID(cur.ID), of)
		if err != nil {
			// It is made, and what fails answered, under the lock, after
			// the refusals that come first.
			made = nil
		}
		if version, kept, err = s.takeBack(ctx, org, editor, id, reach, of, made); !errors.Is(err, errWritten) {
			return version, kept, err
		}
	}
	return s.takeBack(ctx, org, editor, id, reach, of, nil)
}

// takeBack takes changes back in one transaction. made undoes them in
// the page's text, and is made there where it is nil.
func (s *Store) takeBack(ctx context.Context, org grn.GRN, editor, id, reach string, of document.TakeBack, made *undone) (version int, kept []string, err error) {
	err = s.tx(ctx, org, "take changes back", func(q *queries) error {
		version, kept = 0, nil
		// Before the page: a change of what decides who may write the
		// pages under it waits for this one.
		if err := q.LockMoves(ctx, org.String()); err != nil {
			return pgxerr.Classify(err, "lock moves", nil, nil)
		}
		cur, err := lockChangeable(ctx, q, org, id, reach)
		if err != nil {
			return err
		}
		if of.Since > cur.Version {
			return document.ErrVersion
		}
		pid := mustID(cur.ID)
		unkept, err := q.UnkeptVersions(ctx, db.UnkeptVersionsParams{NodeID: pid, Version: int32(of.Since)})
		if err != nil {
			return pgxerr.Classify(err, "read a page's changes", nil, nil)
		}
		if unkept {
			return document.ErrHistory
		}
		changes, err := changesOf(ctx, q, org, pid, of.Since, cur.Version)
		if err != nil {
			return err
		}
		if len(changes) > 0 && time.Since(changes[0].At) > document.HistoryLasts {
			return document.ErrHistory
		}
		slices.Reverse(changes)
		in, err := parentOf(ctx, q, org, cur)
		if err != nil {
			return err
		}
		fields, left, err := document.TakeBackFields(document.FieldsOf(cur), changes, of.Principal, in)
		if err != nil {
			return err
		}
		next := cur
		next.Title, next.Properties, next.Sheet, next.Editor = fields.Title, fields.Properties, fields.Sheet, editor
		next.OwnSheet = fields.OwnSheet
		if err := checkRoom(ctx, q, org, next.Properties); errors.Is(err, document.ErrRoom) {
			// The room it named before is gone since: what it names now
			// stays.
			next.Properties = withValue(next.Properties, string(cowork.PropertyRoom), cur.Properties)
			left = append(left, "property:"+string(cowork.PropertyRoom))
			slices.Sort(left)
		} else if err != nil {
			return err
		}
		held, err := keepAssignable(ctx, q, org, cur, next.Properties)
		if err != nil {
			return err
		}
		next.Properties = document.KeepServer(cur.Properties, held)
		w := write{kind: kindTakeBack, why: document.Cause{
			Kind: document.CauseTakeBack, Version: of.Since, Principal: of.Principal, Note: of.Note,
		}}
		if err := s.takeBackBody(ctx, q, org, &next, of, made, &w); err != nil {
			return err
		}
		kept = left
		same, err := sameContent(cur, next)
		if err != nil || same {
			return err
		}
		may, err := granted(ctx, q, org, id, reach, false, of.Grant)
		if err != nil {
			return err
		}
		w.loses = func(id string) bool { return may(id) == nil }
		unasked := map[string]string{}
		w.back = func(cur document.Node, to string) error {
			return giveBack(ctx, q, org, editor, cur, to, of.Grant, unasked)
		}
		version = cur.Version + 1
		if err := s.putBack(ctx, q, org, cur, &next, w); err != nil {
			return err
		}
		return allAsked(unasked)
	})
	return version, kept, err
}

// withValue answers p holding for id what from holds for it.
func withValue(p document.Properties, id string, from document.Properties) document.Properties {
	out := document.Properties{}
	for k, raw := range p {
		if k != id {
			out[k] = raw
		}
	}
	if raw, ok := from[id]; ok {
		out[id] = raw
	}
	return out
}

func sameContent(a, b document.Node) (bool, error) {
	was, err := document.WasOf(document.FieldsOf(a), document.FieldsOf(b))
	return a.Body == b.Body && sameFile(a.File, b.File) && was.Empty(), err
}

// takeBackBody undoes what the principal of wrote in next's body, and
// sets w to keep that. errWritten is a body written since made was.
func (s *Store) takeBackBody(ctx context.Context, q *queries, org grn.GRN, next *document.Node, of document.TakeBack, made *undone, w *write) error {
	pid := mustID(next.ID)
	revision, err := q.LiveRevision(ctx, pid)
	if err != nil {
		return pgxerr.Classify(err, "read the live revision", nil, nil)
	}
	switch {
	case made == nil:
		if made, err = s.undo(ctx, q, org, pid, of); err != nil {
			return err
		}
	case made.revision != revision:
		return errWritten
	}
	if made.update == nil {
		return nil
	}
	now, err := s.live(ctx, q, org, *next)
	if err != nil {
		return err
	}
	update, body, err := document.TakeBackBody(s.engine, next.Kind, made.update, now)
	if err != nil || update == nil {
		return err
	}
	next.Body, w.live, w.update = body, &now, update
	return nil
}
