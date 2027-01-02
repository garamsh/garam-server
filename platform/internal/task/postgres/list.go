package postgres

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/task/postgres/db"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// ofOrg is one reading of an organization's tasks, all of it at one
// instant and holding no row.
type ofOrg struct {
	q    *db.Queries
	keys seal.PageKeys
	org  grn.GRN
	held held
}

func (t onTask) of() ofOrg { return ofOrg{q: t.q, keys: t.key.keys, org: t.key.org} }

func (o ofOrg) on(id uuid.UUID) onTask {
	return onTask{q: o.q, key: taskKey{keys: o.keys, owner: seal.Owner{GRN: o.org.String()}, org: o.org, task: id}}
}

// reading runs fn for viewer. Nothing is read, and fn not run, where
// they are no longer a member or an active bot of the organization.
func (s *Store) reading(ctx context.Context, org grn.GRN, viewer, what string, fn func(ofOrg) error) error {
	return s.keys.SnapshotPages(ctx, what, func(tx pgx.Tx, keys seal.PageKeys) error {
		o := ofOrg{q: db.New(tx), keys: keys, org: org}
		switch err := o.on(uuid.Nil).active(ctx, viewer); {
		case errors.Is(err, task.ErrNotFound):
			return nil
		case err != nil:
			return err
		}
		held, err := o.holding(ctx)
		if err != nil {
			return err
		}
		o.held = held
		return fn(o)
	})
}

// tasks reads the tasks of ids, in their order, leaving out those that
// are not there and those viewer is not in. It asks as many queries for
// many tasks as for one.
func (o ofOrg) tasks(ctx context.Context, viewer string, ids []uuid.UUID) ([]task.State, error) {
	out := make([]task.State, 0, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	parts, err := o.parts(ctx, ids)
	if err != nil {
		return nil, err
	}
	of := make([]pgtype.UUID, len(ids))
	for i, id := range ids {
		of[i] = uid(id)
	}
	found, err := o.q.GetTasks(ctx, db.GetTasksParams{OrgGrn: o.org.String(), Ids: of})
	if err != nil {
		return nil, pgxerr.Classify(err, "read a task", nil, nil)
	}
	rows := make(map[uuid.UUID]db.LockTaskRow, len(found))
	for _, r := range found {
		rows[r.ID.Bytes] = db.LockTaskRow{
			Version: r.Version, MadeAt: r.MadeAt, MovedAt: r.MovedAt, DoneAt: r.DoneAt,
			Head: r.Head, Text: r.Text, KeyVersion: r.KeyVersion, Outside: r.Outside,
			MadeIn: r.MadeIn,
		}
	}
	for _, id := range ids {
		row, there := rows[id]
		if !there || !o.held.gives(id) {
			continue
		}
		state, err := o.on(id).assemble(ctx, row, parts[id], viewer)
		if errors.Is(err, task.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, state)
	}
	return out, nil
}

// MadeIn implements task.Repository.
func (s *Store) MadeIn(ctx context.Context, org grn.GRN, viewer, page string, after *task.Place, max int) ([]task.State, error) {
	afterAt, afterID, err := at(after)
	if err != nil {
		return nil, err
	}
	var out []task.State
	err = s.reading(ctx, org, viewer, "read the tasks made in a page", func(o ofOrg) error {
		rows, err := o.q.ListMadeIn(ctx, db.ListMadeInParams{
			OrgGrn: org.String(), MadeIn: pageID(page), AfterAt: afterAt, AfterID: afterID, Most: int32(max),
		})
		if err != nil {
			return pgxerr.Classify(err, "read the tasks made in a page", nil, nil)
		}
		// The page's readers see the line, whoever is in the task.
		out, err = o.tasks(ctx, "", ids(rows))
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Those implements task.Repository.
func (s *Store) Those(ctx context.Context, org grn.GRN, viewer string, ids []string) ([]task.State, error) {
	var asked []uuid.UUID
	for _, id := range ids {
		if parsed, err := uuid.Parse(id); err == nil && !slices.Contains(asked, parsed) {
			asked = append(asked, parsed)
		}
	}
	var out []task.State
	err := s.reading(ctx, org, viewer, "read tasks", func(o ofOrg) error {
		var err error
		out, err = o.tasks(ctx, viewer, asked)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// at is the time and the ID a place keeps to, none where it is nil.
func at(after *task.Place) (pgtype.Timestamptz, pgtype.UUID, error) {
	if after == nil {
		return pgtype.Timestamptz{}, pgtype.UUID{}, nil
	}
	id, err := uuid.Parse(after.ID)
	if err != nil {
		return pgtype.Timestamptz{}, pgtype.UUID{}, listfilter.ErrToken
	}
	return stamp(after.At), uid(id), nil
}

// stamp is t, or nothing where it is the zero time.
func stamp(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: !t.IsZero()}
}

func ids(rows []pgtype.UUID) []uuid.UUID {
	out := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		out[i] = r.Bytes
	}
	return out
}

// Linking implements task.Repository.
func (s *Store) Linking(ctx context.Context, org grn.GRN, viewer, target string, after *task.Place, max int) ([]task.State, error) {
	afterAt, afterID, err := at(after)
	if err != nil {
		return nil, err
	}
	var out []task.State
	err = s.reading(ctx, org, viewer, "read the tasks that link a thing", func(o ofOrg) error {
		rows, err := o.q.ListLinking(ctx, db.ListLinkingParams{
			OrgGrn: org.String(), Target: target, Who: viewer, AfterAt: afterAt, AfterID: afterID, Most: int32(max),
			Held: o.held.on, Among: o.held.tasks,
		})
		if err != nil {
			return pgxerr.Classify(err, "read the tasks that link a thing", nil, nil)
		}
		out, err = o.tasks(ctx, viewer, ids(rows))
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// List implements task.Repository.
func (s *Store) List(ctx context.Context, org grn.GRN, l task.Listing) (task.Listed, error) {
	afterAt, afterID, err := at(l.After)
	if err != nil {
		return task.Listed{}, err
	}
	var out task.Listed
	err = s.reading(ctx, org, l.Who, "list tasks", func(o ofOrg) error {
		var page []uuid.UUID
		var sorted map[string]task.Place
		var err error
		if l.Done {
			page, out.Counts.Done, err = o.done(ctx, l, afterAt, afterID)
		} else {
			page, sorted, out.Counts, err = o.open(ctx, l)
		}
		if err != nil {
			return err
		}
		if out.Tasks, err = o.tasks(ctx, l.Who, page); err != nil {
			return err
		}
		// A done task stands by when it was done, which its row says.
		if l.Done {
			sorted = make(map[string]task.Place, len(out.Tasks))
			for _, t := range out.Tasks {
				sorted[t.ID] = task.Place{At: *t.DoneAt, ID: t.ID}
			}
		}
		out.Places = sorted
		return nil
	})
	if err != nil {
		return task.Listed{}, err
	}
	return out, nil
}

func (o ofOrg) countDone(ctx context.Context, l task.Listing) (int, error) {
	n, err := o.q.CountDone(ctx, db.CountDoneParams{
		OrgGrn: o.org.String(), Who: l.Who, Reader: l.Reader, FromAt: stamp(l.From), ToAt: stamp(l.To), Most: task.MaxDone,
		Held: o.held.on, Among: o.held.tasks,
	})
	return int(n), pgxerr.Classify(err, "count done tasks", nil, nil)
}

// done answers the IDs of a page of done tasks, and how many the whole
// list holds. Plaintext says when each was done, so none is opened to
// put them in order.
func (o ofOrg) done(ctx context.Context, l task.Listing, afterAt pgtype.Timestamptz, afterID pgtype.UUID) ([]uuid.UUID, int, error) {
	count, err := o.countDone(ctx, l)
	if err != nil {
		return nil, 0, err
	}
	rows, err := o.q.ListDone(ctx, db.ListDoneParams{
		OrgGrn: o.org.String(), Who: l.Who, Reader: l.Reader, FromAt: stamp(l.From), ToAt: stamp(l.To),
		AfterAt: afterAt, AfterID: afterID, Most: int32(l.Max), Held: o.held.on, Among: o.held.tasks,
	})
	if err != nil {
		return nil, 0, pgxerr.Classify(err, "list done tasks", nil, nil)
	}
	return ids(rows), count, nil
}

// open answers the IDs of a page of open tasks, and the counts of the
// whole list. Where a task stands is in its sealed head, so every open
// head is opened.
func (o ofOrg) open(ctx context.Context, l task.Listing) ([]uuid.UUID, map[string]task.Place, task.Counts, error) {
	var counts task.Counts
	rows, err := o.q.ListOpenHeads(ctx, db.ListOpenHeadsParams{OrgGrn: o.org.String(), Who: l.Who, Reader: l.Reader,
		Held: o.held.on, Among: o.held.tasks})
	if err != nil {
		return nil, nil, counts, pgxerr.Classify(err, "list open tasks", nil, nil)
	}
	heads := make([]task.Head, len(rows))
	all := make([]pgtype.UUID, len(rows))
	for i, r := range rows {
		var said headSaid
		if err := o.on(r.ID.Bytes).key.open(ctx, task.ColumnHead, r.ID.Bytes, r.KeyVersion, r.Head, &said); err != nil {
			return nil, nil, counts, err
		}
		heads[i], all[i] = said.head(), r.ID
	}
	askers, err := o.q.OpenAskers(ctx, db.OpenAskersParams{OrgGrn: o.org.String(), Ids: all})
	if err != nil {
		return nil, nil, counts, pgxerr.Classify(err, "read open questions", nil, nil)
	}
	errands, err := o.errands(ctx, all)
	if err != nil {
		return nil, nil, counts, err
	}
	places := make([]task.Place, len(rows))
	for i, r := range rows {
		asked := slices.ContainsFunc(askers, func(a db.OpenAskersRow) bool {
			return a.TaskID == r.ID && heads[i].Answers(l.Who, a.ByGrn)
		})
		var state rules.ErrandState
		if e := errands[r.ID.Bytes]; e != nil {
			state = e.State
		}
		counts.Count(heads[i], state, l.Who, asked)
		places[i] = heads[i].OpenPlace(l.Who, state, r.MovedAt.Time, uuid.UUID(r.ID.Bytes).String())
	}
	if counts.Done, err = o.countDone(ctx, task.Listing{Who: l.Who, Reader: l.Reader}); err != nil {
		return nil, nil, counts, err
	}
	slices.SortFunc(places, task.Place.Compare)
	if l.After != nil {
		places = slices.DeleteFunc(places, func(p task.Place) bool { return p.Compare(*l.After) <= 0 })
	}
	page := make([]uuid.UUID, 0, min(len(places), l.Max))
	sorted := make(map[string]task.Place, cap(page))
	for _, p := range places[:min(len(places), l.Max)] {
		page = append(page, uuid.MustParse(p.ID))
		sorted[p.ID] = p
	}
	return page, sorted, counts, nil
}
