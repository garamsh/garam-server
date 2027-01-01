package postgres

import (
	"context"
	"errors"
	"maps"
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
)

// ofOrg is one reading of an organization's tasks, all of it at one
// instant and holding no row.
type ofOrg struct {
	q    *db.Queries
	keys seal.PageKeys
	org  grn.GRN
}

func (o ofOrg) on(id uuid.UUID) onTask {
	return onTask{q: o.q, key: taskKey{keys: o.keys, owner: seal.Owner{GRN: o.org.String()}, org: o.org, task: id}}
}

// reading runs fn for viewer. Nothing is read, and fn not run, where
// they are no longer a member or an active bot of the organization.
func (s *Store) reading(ctx context.Context, org grn.GRN, viewer, what string, fn func(ofOrg) error) error {
	return s.keys.WithPages(ctx, what, func(tx pgx.Tx, keys seal.PageKeys) error {
		if _, err := tx.Exec(ctx, "SET TRANSACTION ISOLATION LEVEL REPEATABLE READ, READ ONLY"); err != nil {
			return pgxerr.Classify(err, what, nil, nil)
		}
		o := ofOrg{q: db.New(tx), keys: keys, org: org}
		switch err := o.on(uuid.Nil).active(ctx, viewer); {
		case errors.Is(err, task.ErrNotFound):
			return nil
		case err != nil:
			return err
		}
		return fn(o)
	})
}

// tasks reads the tasks of ids, in their order, leaving out those that
// are not there and those one of viewers is not in. It makes as many
// statements for one as for a hundred.
func (o ofOrg) tasks(ctx context.Context, viewers []string, ids []uuid.UUID) ([]task.State, error) {
	found, err := o.in(ctx, viewers, ids)
	if err != nil || len(found) == 0 {
		return []task.State{}, err
	}
	if err := o.words(ctx, found); err != nil {
		return nil, err
	}
	if err := o.around(ctx, found); err != nil {
		return nil, err
	}
	out := make([]task.State, 0, len(found))
	for _, id := range ids {
		if s := found[id]; s != nil {
			out = append(out, *s)
		}
	}
	return out, nil
}

// in answers the tasks of ids that all of viewers are in, with who is.
func (o ofOrg) in(ctx context.Context, viewers []string, ids []uuid.UUID) (map[uuid.UUID]*task.State, error) {
	rows, err := o.q.PeopleOf(ctx, db.PeopleOfParams{OrgGrn: o.org.String(), Ids: uids(ids)})
	if err != nil {
		return nil, pgxerr.Classify(err, "read who is in tasks", nil, nil)
	}
	out := map[uuid.UUID]*task.State{}
	for _, r := range rows {
		s := out[r.TaskID.Bytes]
		if s == nil {
			s = &task.State{Record: task.Record{Org: o.org, ID: uuid.UUID(r.TaskID.Bytes).String()}}
			out[r.TaskID.Bytes] = s
		}
		if err := addPerson(s, db.TaskPeopleRow{WhoGrn: r.WhoGrn, Reader: r.Reader, OwnerGrn: r.OwnerGrn}); err != nil {
			return nil, err
		}
	}
	maps.DeleteFunc(out, func(_ uuid.UUID, s *task.State) bool {
		return slices.ContainsFunc(viewers, func(who string) bool { return !slices.Contains(s.People, who) })
	})
	return out, nil
}

// words reads what each of tasks itself says.
func (o ofOrg) words(ctx context.Context, tasks map[uuid.UUID]*task.State) error {
	rows, err := o.q.TasksOf(ctx, db.TasksOfParams{OrgGrn: o.org.String(), Ids: uids(slices.Collect(maps.Keys(tasks)))})
	if err != nil {
		return pgxerr.Classify(err, "read tasks", nil, nil)
	}
	for _, r := range rows {
		s := tasks[r.ID.Bytes]
		s.Version, s.MadeAt, s.MovedAt, s.Outside = r.Version, r.MadeAt.Time, r.MovedAt.Time, r.Outside
		if r.DoneAt.Valid {
			s.DoneAt = &r.DoneAt.Time
		}
		if err := o.on(r.ID.Bytes).words(ctx, s, db.LockTaskRow{KeyVersion: r.KeyVersion, Head: r.Head, Text: r.Text}); err != nil {
			return err
		}
	}
	return nil
}

// around reads what stands beside each of tasks: its last move, its
// questions, its links and how many comments it has.
func (o ofOrg) around(ctx context.Context, tasks map[uuid.UUID]*task.State) error {
	org, ids := o.org.String(), uids(slices.Collect(maps.Keys(tasks)))
	moves, err := o.q.LastMovesOf(ctx, db.LastMovesOfParams{OrgGrn: org, Ids: ids})
	if err != nil {
		return pgxerr.Classify(err, "read the last moves of tasks", nil, nil)
	}
	for _, r := range moves {
		last, err := o.on(r.TaskID.Bytes).moved(ctx, db.ListMovesRow{ID: r.ID, ByGrn: r.ByGrn, At: r.At, Said: r.Said, KeyVersion: r.KeyVersion})
		if err != nil {
			return err
		}
		tasks[r.TaskID.Bytes].Last = last
	}
	questions, err := o.q.QuestionsOf(ctx, db.QuestionsOfParams{OrgGrn: org, Ids: ids})
	if err != nil {
		return pgxerr.Classify(err, "read the questions of tasks", nil, nil)
	}
	for _, r := range questions {
		asked, err := o.on(r.TaskID.Bytes).asked(ctx, db.ListQuestionsRow{
			ID: r.ID, ByGrn: r.ByGrn, At: r.At, WithdrawnAt: r.WithdrawnAt, Said: r.Said, KeyVersion: r.KeyVersion,
			AnswerBy: r.AnswerBy, AnswerAt: r.AnswerAt, AnswerSaid: r.AnswerSaid, AnswerKeyVersion: r.AnswerKeyVersion,
			Outside: r.Outside, AnswerOutside: r.AnswerOutside,
		})
		if err != nil {
			return err
		}
		tasks[r.TaskID.Bytes].Questions = append(tasks[r.TaskID.Bytes].Questions, asked)
	}
	links, err := o.q.LinksOf(ctx, db.LinksOfParams{OrgGrn: org, Ids: ids})
	if err != nil {
		return pgxerr.Classify(err, "read the links of tasks", nil, nil)
	}
	for _, r := range links {
		tasks[r.TaskID.Bytes].Links = append(tasks[r.TaskID.Bytes].Links, task.Link{Service: r.Service, Target: r.Target, Locator: r.Locator})
	}
	comments, err := o.q.CommentsOf(ctx, db.CommentsOfParams{OrgGrn: org, Ids: ids})
	if err != nil {
		return pgxerr.Classify(err, "count the comments of tasks", nil, nil)
	}
	for _, r := range comments {
		tasks[r.TaskID.Bytes].Comments = int(r.Comments)
	}
	return nil
}

func uids(ids []uuid.UUID) []pgtype.UUID {
	out := make([]pgtype.UUID, len(ids))
	for i, id := range ids {
		out[i] = uid(id)
	}
	return out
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
		out, err = o.tasks(ctx, []string{viewer}, asked)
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
		})
		if err != nil {
			return pgxerr.Classify(err, "read the tasks that link a thing", nil, nil)
		}
		out, err = o.tasks(ctx, []string{viewer}, ids(rows))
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
		if out.Tasks, err = o.tasks(ctx, []string{l.Who}, page); err != nil {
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
		AfterAt: afterAt, AfterID: afterID, Most: int32(l.Max),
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
	rows, err := o.q.ListOpenHeads(ctx, db.ListOpenHeadsParams{OrgGrn: o.org.String(), Who: l.Who, Reader: l.Reader})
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
	places := make([]task.Place, len(rows))
	for i, r := range rows {
		asked := slices.ContainsFunc(askers, func(a db.OpenAskersRow) bool {
			return a.TaskID == r.ID && heads[i].Answers(l.Who, a.ByGrn)
		})
		counts.Count(heads[i], l.Who, asked)
		places[i] = heads[i].OpenPlace(l.Who, r.MovedAt.Time, uuid.UUID(r.ID.Bytes).String())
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
