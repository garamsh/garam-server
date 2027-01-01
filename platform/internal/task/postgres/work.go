package postgres

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/task/postgres/db"
	"github.com/garamsh/garam/lib/grn"
)

// worked is where one piece of a bot's work stands in a list.
type worked struct {
	task.Place
	bot     string
	version int32
}

// work answers the work of bots, the latest first. Who a task's assignee
// is and where it stands are in its sealed head, so each head is opened.
func (o ofOrg) work(ctx context.Context, bots []string, doneSince time.Time) ([]worked, error) {
	rows, err := o.q.HeadsOfBots(ctx, db.HeadsOfBotsParams{OrgGrn: o.org.String(), Bots: bots, DoneSince: stamp(doneSince),
		Held: o.held.on, Among: o.held.tasks})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the tasks of bots", nil, nil)
	}
	var out []worked
	for _, r := range rows {
		id := uuid.UUID(r.ID.Bytes)
		var said headSaid
		if err := o.on(id).key.open(ctx, task.ColumnHead, id, r.KeyVersion, r.Head, &said); err != nil {
			return nil, err
		}
		head, at := said.head(), r.MovedAt.Time
		if r.DoneAt.Valid {
			at = r.DoneAt.Time
		}
		if slices.Contains(bots, head.Assignee) && (r.DoneAt.Valid || head.WaitsForPerson()) {
			out = append(out, worked{task.Place{At: at, ID: id.String()}, head.Assignee, r.KeyVersion})
		}
	}
	slices.SortFunc(out, func(a, b worked) int { return a.Compare(b.Place) })
	return out, nil
}

// Work implements task.Repository.
func (s *Store) Work(ctx context.Context, org grn.GRN, l task.WorkListing) (task.WorkListed, error) {
	var out task.WorkListed
	err := s.reading(ctx, org, l.Who, "read the work of bots", func(o ofOrg) error {
		all, err := o.work(ctx, l.Bots, l.DoneSince)
		if err != nil {
			return err
		}
		if l.After != "" {
			after, err := o.workPlace(ctx, l)
			if err != nil {
				return err
			}
			all = slices.DeleteFunc(all, func(w worked) bool { return w.Compare(after) <= 0 })
		}
		page := all[:min(len(all), l.Max)]
		if len(page) < len(all) {
			if out.Next, err = o.workToken(ctx, l, page[len(page)-1]); err != nil {
				return err
			}
		}
		named, err := o.named(ctx, l.Named, page)
		if err != nil {
			return err
		}
		for _, w := range page {
			out.Work = append(out.Work, task.Worked{Bot: w.bot, At: w.At, Task: named[w.ID]})
		}
		return nil
	})
	if err != nil {
		return task.WorkListed{}, err
	}
	return out, nil
}

// named reads the tasks of page that all of who are in, by their IDs.
func (o ofOrg) named(ctx context.Context, who []string, page []worked) (map[string]*task.State, error) {
	if len(who) == 0 {
		return nil, nil
	}
	ids := make([]uuid.UUID, len(page))
	for i, w := range page {
		ids[i] = uuid.MustParse(w.ID)
	}
	tasks, err := o.tasks(ctx, who[0], ids)
	out := make(map[string]*task.State, len(tasks))
	for _, t := range tasks {
		if !slices.ContainsFunc(who, func(one string) bool { return !slices.Contains(t.People, one) }) {
			out[t.ID] = &t
		}
	}
	return out, err
}

// workToken is the token of the page of l after the one that ends at w. It
// is sealed, since w may be a task its reader is told nothing of, and
// opens for the same list alone.
func (o ofOrg) workToken(ctx context.Context, l task.WorkListing, w worked) (string, error) {
	return o.on(uuid.Nil).key.sealToken(ctx, workPageOf(l), w.version, []byte(w.At.UTC().Format(time.RFC3339Nano)+" "+w.ID))
}

// workPageOf is the column a token of l is sealed as.
func workPageOf(l task.WorkListing) string { return task.ColumnWorkPage + " " + l.Of() }

func (o ofOrg) workPlace(ctx context.Context, l task.WorkListing) (task.Place, error) {
	held, err := o.on(uuid.Nil).key.openToken(ctx, workPageOf(l), l.After)
	if err != nil {
		return task.Place{}, err
	}
	at, id, _ := strings.Cut(string(held), " ")
	when, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return task.Place{}, listfilter.ErrToken
	}
	return task.Place{At: when, ID: id}, nil
}

// Finished implements task.Repository.
func (s *Store) Finished(ctx context.Context, org grn.GRN, who string, bots []string, since time.Time) (map[string]int, error) {
	out := map[string]int{}
	err := s.reading(ctx, org, who, "count the tasks of bots", func(o ofOrg) error {
		all, err := o.work(ctx, bots, since)
		for _, w := range all {
			out[w.bot]++
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
