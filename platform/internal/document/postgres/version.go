package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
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
	// quiet tells nobody of the change.
	quiet bool
	// loses is which pages under the page a new sheet may take a value
	// from, nil where it is none.
	loses func(id string) bool
}

// keep writes next, a change to cur by next.Editor, to cur's row, makes
// a new body its Yjs state's by one update, so the people editing it
// receive it (ADR-0338 decision 3), and records the change.
func (s *Store) keep(ctx context.Context, q *db.Queries, org grn.GRN, cur document.Node, next *document.Node, w write) error {
	pid, err := nodeID(cur.ID)
	if err != nil {
		return err
	}
	cols, err := encodeColumns(next.Properties, next.Sheet)
	if err != nil {
		return err
	}
	rev := unrevised
	if document.Live(cur.Kind) && next.Body != cur.Body {
		if w.live == nil {
			// The state is made here where the page has none, so what the
			// body said before is kept with it.
			st, err := s.live(ctx, q, cur)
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
	grow := int64(2*(len(next.Title)+len(next.Body)+cols.size())+len(w.update)) - cur.Size
	if err := fits(ctx, q, org, grow); err != nil {
		return err
	}
	if w.update != nil {
		if rev, err = s.keepLive(ctx, q, pid, *w.live, next.Editor, w.update); err != nil {
			return err
		}
	}
	next.Links = document.Links(next.Body)
	at, err := q.UpdateNode(ctx, db.UpdateNodeParams{
		OrgGrn: org.String(), ID: pid, Title: next.Title, Body: next.Body, Properties: cols.props, Sheet: cols.sheet,
		Links: next.Links, EditorGrn: next.Editor, Version: int32(next.Version),
	})
	if err != nil {
		return pgxerr.Classify(err, "change page", document.ErrUnknownNode, nil)
	}
	next.ChangedAt = at.Time
	if next.Size, err = refreshSize(ctx, q, pid); err != nil {
		return err
	}
	return s.record(ctx, q, org, &cur, *next, w, rev)
}

// recordHeld records a change of kind the transaction already made to
// the row of cur, and reads the page back.
func (s *Store) recordHeld(ctx context.Context, q *db.Queries, org grn.GRN, cur document.Node, kind string) (document.Node, error) {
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
func (s *Store) record(ctx context.Context, q *db.Queries, org grn.GRN, before *document.Node, next document.Node, w write, rev int64) error {
	pid := mustID(next.ID)
	if err := keepVersion(ctx, q, pid, before, next, w.kind); err != nil {
		return err
	}
	var was document.Was
	if before != nil {
		var err error
		if was, err = document.WasOf(document.FieldsOf(*before), document.FieldsOf(next)); err != nil {
			return err
		}
	}
	if err := insertChange(ctx, q, pid, next, w.why, was, rev); err != nil {
		return err
	}
	for _, why := range w.more {
		if err := insertChange(ctx, q, pid, next, why, document.Was{}, rev); err != nil {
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
func keepVersion(ctx context.Context, q *db.Queries, pid pgtype.UUID, before *document.Node, next document.Node, kind string) error {
	arg := db.InsertNodeVersionParams{NodeID: pid, Kind: kind, EditorGrn: next.Editor}
	// A body no Yjs state keeps the history of is a version for each of
	// its changes.
	arg.Opens = automatic(kind) && before != nil && (before.Body == next.Body || document.Live(next.Kind))
	if arg.Opens {
		open, err := q.OpenVersion(ctx, db.OpenVersionParams{
			NodeID: pid, Version: int32(before.Version), LastsSeconds: document.VersionLasts.Seconds(),
		})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return pgxerr.Classify(err, "read the open version", nil, nil)
		case document.BlocksChanged(open.BodyBefore, before.Body) < document.VersionBlocks:
			if err := q.DeleteNodeVersion(ctx, db.DeleteNodeVersionParams{NodeID: pid, Version: int32(before.Version)}); err != nil {
				return pgxerr.Classify(err, "take over the open version", nil, nil)
			}
			arg.OpenedAt = open.OpenedAt
			if open.Kind != kind {
				arg.Kind = kindEdit
			}
		}
	}
	return pgxerr.Classify(q.InsertNodeVersion(ctx, arg), "keep the version", nil, nil)
}

func optionalText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func moment(at time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: at, Valid: !at.IsZero()}
}

// insertChange keeps one change that made next's version. Its note and
// what its fields held are the page's content.
func insertChange(ctx context.Context, q *db.Queries, pid pgtype.UUID, next document.Node, why document.Cause, was document.Was, rev int64) error {
	arg := db.InsertChangeParams{
		ID: pgtype.UUID{Bytes: uuid.New(), Valid: true}, NodeID: pid, Version: int32(next.Version), ByGrn: next.Editor,
		Revision: pgtype.Int8{Int64: rev, Valid: rev >= 0}, Cause: optionalText(string(why.Kind)),
		CauseVersion: pgtype.Int4{Int32: int32(why.Version), Valid: why.Version > 0}, CauseAt: moment(why.At),
		CausePrincipal: optionalText(why.Principal),
	}
	if why.Page != "" {
		page, err := nodeID(why.Page)
		if err != nil {
			return err
		}
		arg.CausePage = page
	}
	if why.Note != "" {
		arg.Note = []byte(why.Note)
	}
	if !was.Empty() {
		b, err := encode(was)
		if err != nil {
			return err
		}
		arg.Was = b
	}
	return pgxerr.Classify(q.InsertChange(ctx, arg), "keep the change", nil, nil)
}

func changeFromRow(r db.ListChangesRow) (document.Change, error) {
	c := document.Change{
		Version: int(r.Version), Revision: unrevised, By: r.ByGrn, Marker: r.Marker, At: r.At.Time,
		Why: document.Cause{
			Kind: document.CauseKind(r.Cause.String), Page: uuidString(r.CausePage), Version: int(r.CauseVersion.Int32),
			At: r.CauseAt.Time, Principal: r.CausePrincipal.String, Note: string(r.Note),
		},
	}
	if r.Revision.Valid {
		c.Revision = r.Revision.Int64
	}
	if len(r.Was) > 0 {
		if err := json.Unmarshal(r.Was, &c.Was); err != nil {
			return document.Change{}, errorx.Wrap(err, "read a page's change", errorx.KindInternal)
		}
	}
	return c, nil
}

// changesOf answers the changes that made the versions after one up to
// another, the first first.
func changesOf(ctx context.Context, q *db.Queries, pid pgtype.UUID, after, through int) ([]document.Change, error) {
	rows, err := q.ListChanges(ctx, db.ListChangesParams{NodeID: pid, AfterVersion: int32(after), Through: int32(through)})
	if err != nil {
		return nil, pgxerr.Classify(err, "read a page's changes", nil, nil)
	}
	out := make([]document.Change, 0, len(rows))
	for _, r := range rows {
		c, err := changeFromRow(r)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// announcePage tells the streams open on a page, and on the pages it is
// and was under, that its fields or its place changed.
func announcePage(ctx context.Context, q *db.Queries, before *document.Node, next document.Node, was document.Was) error {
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
func tell(ctx context.Context, q *db.Queries, org grn.GRN, before *document.Node, next document.Node) error {
	tells := document.Tells(before, next)
	if len(tells) == 0 {
		return nil
	}
	pid := mustID(next.ID)
	memory, err := underMemory(ctx, q, org, pid)
	if err != nil || memory {
		return err
	}
	for _, t := range tells {
		if err := q.PutNotices(ctx, db.PutNoticesParams{
			NodeID: pid, ByGrn: next.Editor, Kind: string(t.Kind), OrgGrn: org.String(), Whom: t.Whom, Owner: t.Owner,
		}); err != nil {
			return pgxerr.Classify(err, "tell of a change", nil, nil)
		}
	}
	return nil
}

// Notices implements document.VersionStore.
func (s *Store) Notices(ctx context.Context, user grn.GRN, after document.Cursor, max int) ([]document.Notice, error) {
	rows, err := s.q.ListNotices(ctx, db.ListNoticesParams{
		UserGrn: user.String(), BeforeID: after.ID, Before: pgtype.Timestamptz{Time: after.At, Valid: true}, Max: int32(max),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "list notices", nil, nil)
	}
	out := make([]document.Notice, 0, len(rows))
	for _, r := range rows {
		org, err := grn.Parse(r.OrgGrn)
		if err != nil {
			return nil, errorx.Wrap(err, "stored notice", errorx.KindInternal)
		}
		out = append(out, document.Notice{
			ID: uuidString(r.ID), Page: uuidString(r.NodeID), Title: r.Title, Org: org, OrgName: r.OrgName,
			By: r.ByGrn, ByName: r.ByName, Kind: document.NoticeKind(r.Kind), At: r.At.Time,
		})
	}
	return out, nil
}

// versionFromRow reads a version off a row of the version queries,
// which share one shape.
func versionFromRow(r db.GetNodeVersionRow) (document.NodeVersion, error) {
	props, err := decodeProperties(r.Properties)
	if err != nil {
		return document.NodeVersion{}, err
	}
	sheet, err := decodeSheet(r.Sheet)
	if err != nil {
		return document.NodeVersion{}, err
	}
	return document.NodeVersion{
		Version: int(r.Version), Kind: r.Kind, Title: r.Title, Parent: uuidString(r.ParentID), Body: r.Body,
		Properties: props, Sheet: sheet, Editor: r.EditorGrn, Name: string(r.Name), Authors: []string{r.EditorGrn}, At: r.At.Time,
	}, nil
}

// Versions implements document.NodeStore: newest first, without their
// bodies.
func (s *Store) Versions(ctx context.Context, org grn.GRN, id, reach string) ([]document.NodeVersion, error) {
	if _, err := s.node(ctx, org, id, reach); err != nil {
		return nil, err
	}
	pid := mustID(id)
	rows, err := s.q.ListNodeVersions(ctx, db.ListNodeVersionsParams{OrgGrn: org.String(), NodeID: pid})
	if err != nil {
		return nil, pgxerr.Classify(err, "list versions", nil, nil)
	}
	out := make([]document.NodeVersion, 0, len(rows))
	for _, r := range rows {
		v, err := versionFromRow(db.GetNodeVersionRow(r))
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, s.creditVersions(ctx, pid, out)
}

// creditVersions fills in whose changes each version holds and what
// they were for. versions are all of the page's, newest first.
func (s *Store) creditVersions(ctx context.Context, pid pgtype.UUID, versions []document.NodeVersion) error {
	authors, err := s.q.VersionAuthors(ctx, pid)
	if err != nil {
		return pgxerr.Classify(err, "read who changed the versions", nil, nil)
	}
	by := map[int][]string{}
	for _, a := range authors {
		by[int(a.Version)] = append(by[int(a.Version)], a.ByGrn)
	}
	said, err := s.q.SaidChanges(ctx, pid)
	if err != nil {
		return pgxerr.Classify(err, "read what the versions were for", nil, nil)
	}
	next := 0
	for i := len(versions) - 1; i >= 0; i-- {
		v := &versions[i]
		if who := by[v.Version]; who != nil {
			v.Authors = who
		}
		for ; next < len(said) && int(said[next].Version) <= v.Version; next++ {
			r := said[next]
			c, err := changeFromRow(db.ListChangesRow{
				Version: r.Version, ByGrn: r.ByGrn, Cause: r.Cause, CausePage: r.CausePage, CauseVersion: r.CauseVersion,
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

// Version implements document.NodeStore. A number later changes were
// taken over is read as the page stood at it.
func (s *Store) Version(ctx context.Context, org grn.GRN, id, reach string, v int) (document.NodeVersion, error) {
	n, err := s.node(ctx, org, id, reach)
	if err != nil {
		return document.NodeVersion{}, err
	}
	pid := mustID(id)
	row, err := s.q.GetNodeVersion(ctx, db.GetNodeVersionParams{OrgGrn: org.String(), NodeID: pid, Version: int32(v)})
	if errors.Is(err, pgx.ErrNoRows) {
		return s.versionAt(ctx, s.q, n, v, nil)
	}
	if err != nil {
		return document.NodeVersion{}, pgxerr.Classify(err, "read version", document.ErrVersion, nil)
	}
	got, err := versionFromRow(row)
	if err != nil {
		return document.NodeVersion{}, err
	}
	rows, err := s.q.ChangesOfVersion(ctx, db.ChangesOfVersionParams{NodeID: pid, Version: int32(v)})
	if err != nil {
		return document.NodeVersion{}, pgxerr.Classify(err, "read who changed the version", nil, nil)
	}
	var authors []string
	for _, r := range rows {
		c, err := changeFromRow(db.ListChangesRow(r))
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
func (s *Store) versionAt(ctx context.Context, q *db.Queries, cur document.Node, v int, read texts) (document.NodeVersion, error) {
	if v < 1 || v > cur.Version {
		return document.NodeVersion{}, document.ErrVersion
	}
	pid := mustID(cur.ID)
	row, err := q.VersionFrom(ctx, db.VersionFromParams{NodeID: pid, Version: int32(v)})
	if err != nil {
		return document.NodeVersion{}, pgxerr.Classify(err, "read version", document.ErrVersion, nil)
	}
	kept, err := versionFromRow(db.GetNodeVersionRow(row))
	if err != nil || kept.Version == v {
		return kept, err
	}
	changes, err := changesOf(ctx, q, pid, v-1, kept.Version)
	if err != nil {
		return document.NodeVersion{}, err
	}
	made := slices.IndexFunc(changes, func(c document.Change) bool { return c.Version > v })
	if made <= 0 || changes[made-1].Marker {
		return document.NodeVersion{}, document.ErrVersion
	}
	fields := document.Fields{Title: kept.Title, Properties: kept.Properties, Sheet: kept.Sheet}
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
		Sheet: fields.Sheet, Editor: own.By, Authors: []string{own.By}, At: own.At,
	}
	if !revised {
		return out, nil
	}
	at := textAt{cur.ID, v}
	if body, ok := read[at]; ok {
		out.Body = body
		return out, nil
	}
	st, err := s.liveAt(ctx, q, pid, v)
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
func (s *Store) liveAt(ctx context.Context, q *db.Queries, pid pgtype.UUID, v int) (document.LiveState, error) {
	at, err := q.RevisionAt(ctx, db.RevisionAtParams{NodeID: pid, Version: int32(v)})
	if err != nil {
		return document.LiveState{}, pgxerr.Classify(err, "read the version's revision", nil, nil)
	}
	return stateAt(ctx, q, pid, at)
}

// stateAt answers the Yjs state a page had at a revision, ErrHistory
// where what makes it is no longer kept.
func stateAt(ctx context.Context, q *db.Queries, pid pgtype.UUID, revision int64) (document.LiveState, error) {
	from, err := q.LiveCheckpoint(ctx, db.LiveCheckpointParams{NodeID: pid, Revision: revision})
	if err != nil {
		return document.LiveState{}, pgxerr.Classify(err, "read the version's state", document.ErrHistory, nil)
	}
	rows, err := updatesBetween(ctx, q, pid, from.Revision, revision)
	if err != nil {
		return document.LiveState{}, err
	}
	st := document.LiveState{State: from.State, Revision: revision, Updates: make([][]byte, len(rows))}
	for i, u := range rows {
		st.Updates[i] = u.Data
	}
	return st, nil
}

// updatesBetween answers every update after one revision up to another,
// ErrHistory where one of them is gone.
func updatesBetween(ctx context.Context, q *db.Queries, pid pgtype.UUID, after, through int64) ([]db.LiveUpdatesRow, error) {
	rows, err := q.LiveUpdates(ctx, db.LiveUpdatesParams{NodeID: pid, After: after, Through: through})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the live updates", nil, nil)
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
	err = s.tx(ctx, org, "name version", func(q *db.Queries) error {
		cur, err := lockChangeable(ctx, q, org, id, reach)
		if err != nil {
			return err
		}
		pid := mustID(cur.ID)
		_, err = q.GetNodeVersion(ctx, db.GetNodeVersionParams{OrgGrn: org.String(), NodeID: pid, Version: int32(v)})
		if errors.Is(err, pgx.ErrNoRows) {
			if err := s.keepAgain(ctx, q, org, cur, v); err != nil {
				return err
			}
		} else if err != nil {
			return pgxerr.Classify(err, "read version", nil, nil)
		}
		arg := db.PutVersionNameParams{NodeID: pid, Version: int32(v)}
		if name != "" {
			arg.Name = []byte(name)
		}
		return pgxerr.Classify(q.PutVersionName(ctx, arg), "name version", nil, nil)
	})
	if err != nil {
		return document.NodeVersion{}, err
	}
	return s.Version(ctx, org, id, reach, v)
}

// keepAgain keeps the version v of cur that later changes were taken
// into as one of its own.
func (s *Store) keepAgain(ctx context.Context, q *db.Queries, org grn.GRN, cur document.Node, v int) error {
	was, err := s.versionAt(ctx, q, cur, v, nil)
	if err != nil {
		return err
	}
	cols, err := encodeColumns(was.Properties, was.Sheet)
	if err != nil {
		return err
	}
	if err := fits(ctx, q, org, int64(len(was.Title)+len(was.Body)+cols.size())); err != nil {
		return err
	}
	parent, err := parentID(was.Parent, document.ErrUnknownParent)
	if err != nil {
		return err
	}
	return pgxerr.Classify(q.InsertPastVersion(ctx, db.InsertPastVersionParams{
		NodeID: mustID(cur.ID), Version: int32(v), Title: was.Title, ParentID: parent, Body: was.Body,
		Properties: cols.props, Sheet: cols.sheet, EditorGrn: was.Editor, At: moment(was.At),
	}), "keep the version", nil, nil)
}

// lockChangeable locks a page the call may change: neither reserved nor
// a bot's home page nor in the trash.
func lockChangeable(ctx context.Context, q *db.Queries, org grn.GRN, id, reach string) (document.Node, error) {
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
// from it: the children's values where the sheet changed, and the wakes
// a meeting owes.
func (s *Store) putBack(ctx context.Context, q *db.Queries, org grn.GRN, cur document.Node, next *document.Node, w write) error {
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
	return planWakes(ctx, q, *next, memory)
}

// parentOf reads the page cur is under, nil at the top.
func parentOf(ctx context.Context, q *db.Queries, org grn.GRN, cur document.Node) (*document.Node, error) {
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
func (s *Store) undo(ctx context.Context, q *db.Queries, pid pgtype.UUID, of document.TakeBack) (*undone, error) {
	revision, err := q.LiveRevision(ctx, pid)
	if err != nil {
		return nil, pgxerr.Classify(err, "read the live revision", nil, nil)
	}
	out := &undone{revision: revision}
	if revision < 0 {
		// Nobody has changed the body since the page was made.
		return out, nil
	}
	since, err := s.liveAt(ctx, q, pid, of.Since)
	if err != nil {
		return nil, err
	}
	rows, err := updatesBetween(ctx, q, pid, since.Revision, revision)
	if err != nil {
		return nil, err
	}
	updates, mine := make([][]byte, len(rows)), make([]bool, len(rows))
	for i, u := range rows {
		updates[i], mine[i] = u.Data, u.EditorGrn == of.Principal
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
	cur, err := s.node(ctx, org, id, reach)
	if err != nil {
		return 0, nil, err
	}
	for range takeBackTries {
		made, err := s.undo(ctx, s.q, mustID(cur.ID), of)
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
	err = s.tx(ctx, org, "take changes back", func(q *db.Queries) error {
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
		changes, err := changesOf(ctx, q, pid, of.Since, cur.Version)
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
		fields, left, err := document.TakeBackFields(document.FieldsOf(cur), changes, of.Principal, document.Defined(in))
		if err != nil {
			return err
		}
		next := cur
		next.Title, next.Properties, next.Sheet, next.Editor = fields.Title, fields.Properties, fields.Sheet, editor
		if err := checkRoom(ctx, q, org, next.Properties); errors.Is(err, document.ErrRoom) {
			// The room it named before is gone since: what it names now
			// stays.
			next.Properties = withValue(next.Properties, string(cowork.PropertyRoom), cur.Properties)
			left = append(left, "property:"+string(cowork.PropertyRoom))
			slices.Sort(left)
		} else if err != nil {
			return err
		}
		w := write{kind: kindTakeBack, why: document.Cause{
			Kind: document.CauseTakeBack, Version: of.Since, Principal: of.Principal, Note: of.Note,
		}}
		if err := s.takeBackBody(ctx, q, &next, of, made, &w); err != nil {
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
		version = cur.Version + 1
		return s.putBack(ctx, q, org, cur, &next, w)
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
	return a.Body == b.Body && was.Empty(), err
}

// takeBackBody undoes what the principal of wrote in next's body, and
// sets w to keep that. errWritten is a body written since made was.
func (s *Store) takeBackBody(ctx context.Context, q *db.Queries, next *document.Node, of document.TakeBack, made *undone, w *write) error {
	pid := mustID(next.ID)
	revision, err := q.LiveRevision(ctx, pid)
	if err != nil {
		return pgxerr.Classify(err, "read the live revision", nil, nil)
	}
	switch {
	case made == nil:
		if made, err = s.undo(ctx, q, pid, of); err != nil {
			return err
		}
	case made.revision != revision:
		return errWritten
	}
	if made.update == nil {
		return nil
	}
	now, err := s.live(ctx, q, *next)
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
