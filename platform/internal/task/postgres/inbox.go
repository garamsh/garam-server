package postgres

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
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

// Inbox implements task.Repository.
func (s *Store) Inbox(ctx context.Context, org grn.GRN, l task.InboxListing) (task.InboxPage, error) {
	afterAt, afterID, err := at(l.After)
	if err != nil {
		return task.InboxPage{}, err
	}
	var out task.InboxPage
	if org.IsZero() {
		return s.outsideInbox(ctx, l, afterAt, afterID)
	}
	err = s.reading(ctx, org, l.Who, "read the Inbox", func(o ofOrg) error {
		var rows []db.ListInboxLatestRow
		var err error
		if l.Task == "" {
			rows, out.Groups, err = o.inboxTasks(ctx, l, afterAt, afterID)
		} else {
			rows, out.Groups, err = o.inboxOfTask(ctx, l, afterAt, afterID)
		}
		if err != nil {
			return err
		}
		read := taskReads{o: o, viewer: l.Who, tasks: map[uuid.UUID]*task.State{}}
		if err := read.fill(ctx, out.Groups, rows); err != nil {
			return err
		}
		runs, err := o.runs(ctx, l.Who)
		if err != nil {
			return err
		}
		var linked []task.InboxGroup
		if !unstarted(l) && (!o.held.on || o.held.links) {
			if linked, err = linkGroups(ctx, o.q, o.org.String(), runs, l, afterAt); err != nil {
				return err
			}
		}
		out.Groups = mergeGroups(out.Groups, linked, l)
		if out.Waiting, err = read.waiting(ctx); err != nil {
			return err
		}
		unread, err := o.q.CountInboxUnread(ctx, db.CountInboxUnreadParams{Who: l.Who, OrgGrn: o.org.String(), Company: runs,
			Held: o.held.on, Among: o.held.among, Links: o.held.links})
		if err != nil {
			return pgxerr.Classify(err, "count the Inbox", nil, nil)
		}
		out.Unread = int(unread)
		out.Members, err = o.members(ctx, out.Groups)
		return err
	})
	if err != nil {
		return task.InboxPage{}, err
	}
	return out, nil
}

// runs reports whether the rows of the organization's data are shown to
// who.
func (o ofOrg) runs(ctx context.Context, who string) (bool, error) {
	runs, err := o.q.RunsOrg(ctx, db.RunsOrgParams{OrgGrn: o.org.String(), Who: who})
	return runs, pgxerr.Classify(err, "read who runs an organization", nil, nil)
}

// outsideInbox reads the rows of no organization, which only events
// have.
func (s *Store) outsideInbox(ctx context.Context, l task.InboxListing, afterAt pgtype.Timestamptz, _ pgtype.UUID) (task.InboxPage, error) {
	var out task.InboxPage
	// They are the bot's own, which a run somebody else asked in is not
	// given.
	if others(ctx) {
		return out, nil
	}
	err := s.keys.WithPages(ctx, "read the Inbox", func(tx pgx.Tx, _ seal.PageKeys) error {
		q := db.New(tx)
		events, err := linkGroups(ctx, q, "", false, l, afterAt)
		if err != nil {
			return err
		}
		out.Groups = mergeGroups(nil, events, l)
		unread, err := q.CountInboxUnread(ctx, db.CountInboxUnreadParams{Who: l.Who})
		out.Unread = int(unread)
		return pgxerr.Classify(err, "count the Inbox", nil, nil)
	})
	if err != nil {
		return task.InboxPage{}, err
	}
	return out, nil
}

// linkGroups reads a page of the links that are no task's and that
// l.Who has rows of, and the latest rows of each, or with l.Link the
// rows of that one, of the organization org, empty for none. Those of
// the organization's data are among them where company is set.
func linkGroups(ctx context.Context, q *db.Queries, org string, company bool, l task.InboxListing, afterAt pgtype.Timestamptz) ([]task.InboxGroup, error) {
	afterKey := ""
	if l.After != nil {
		afterKey = l.After.ID
	}
	if l.Link != "" {
		arg := db.ListInboxOfLinkParams{
			Who: l.Who, OrgGrn: org, Company: company, Link: l.Link, Done: l.Done, Unread: l.Unread, Most: int32(l.Max),
		}
		if l.After != nil {
			id, err := uuid.Parse(l.After.ID)
			if err != nil {
				return nil, listfilter.ErrToken
			}
			arg.AfterAt, arg.AfterID = afterAt, uid(id)
		}
		found, err := q.ListInboxOfLink(ctx, arg)
		if err != nil {
			return nil, pgxerr.Classify(err, "list the Inbox", nil, nil)
		}
		if len(found) == 0 {
			return nil, nil
		}
		g := task.InboxGroup{Link: l.Link, At: found[0].At.Time}
		for _, r := range found {
			g.Rows = append(g.Rows, linkRow(db.ListInboxLinkLatestRow(r)))
		}
		return []task.InboxGroup{g}, nil
	}
	found, err := q.ListInboxLinks(ctx, db.ListInboxLinksParams{
		Who: l.Who, OrgGrn: org, Company: company, Done: l.Done, Unread: l.Unread,
		AfterAt: afterAt, AfterID: pgtype.Text{String: afterKey, Valid: afterAt.Valid}, Most: int32(l.Max),
	})
	if err != nil || len(found) == 0 {
		return nil, pgxerr.Classify(err, "list the Inbox", nil, nil)
	}
	groups := make([]task.InboxGroup, len(found))
	at := map[string]int{}
	links := make([]string, len(found))
	for i, f := range found {
		groups[i] = task.InboxGroup{Link: f.Link, At: f.LastAt.Time}
		at[f.Link], links[i] = i, f.Link
	}
	rows, err := q.ListInboxLinkLatest(ctx, db.ListInboxLinkLatestParams{
		Who: l.Who, OrgGrn: org, Company: company, Links: links, Done: l.Done, Unread: l.Unread, Most: int64(l.PerTask),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "list the Inbox", nil, nil)
	}
	for _, r := range rows {
		g := &groups[at[r.Link]]
		g.Rows = append(g.Rows, linkRow(r))
	}
	return groups, nil
}

func linkRow(r db.ListInboxLinkLatestRow) task.InboxRow {
	out := task.InboxRow{
		ID: uuid.UUID(r.ID.Bytes).String(), At: r.At.Time, OfType: r.OfType, Read: r.ReadAt.Valid, Done: r.DoneAt.Valid,
	}
	switch r.OfType {
	case task.OfDirect:
		out.OfID = uuid.UUID(r.OfID.Bytes).String()
	case task.OfCompany:
		out.OfID = uuid.UUID(r.OfID.Bytes).String()
		out.Company = &task.InboxCompany{What: r.Company.String, By: r.CompanyBy}
	default:
		out.OfID = strconv.FormatInt(r.Event.Int64, 10)
		out.Event = &task.InboxEvent{Number: r.Event.Int64, Kind: r.EventKind.String, Locator: r.Locator.String}
	}
	if r.Later.Valid {
		out.Later = &r.Later.Time
	}
	return out
}

// mergeGroups puts the groups of tasks and of other links in one order,
// the newest first, and keeps as many as the page asks for.
func mergeGroups(tasks, linked []task.InboxGroup, l task.InboxListing) []task.InboxGroup {
	out := append(tasks, linked...)
	slices.SortStableFunc(out, func(a, b task.InboxGroup) int {
		return cmp.Or(b.At.Compare(a.At), cmp.Compare(a.Key(), b.Key()))
	})
	// With one link the one group is paged by its rows, already cut.
	if l.Task == "" && len(out) > l.Max {
		out = out[:l.Max]
	}
	return out
}

// unstarted reports whether l asks for the rows that started no run,
// which tasks alone have.
func unstarted(l task.InboxListing) bool { return l.Started != nil && !*l.Started }

func started(l task.InboxListing) pgtype.Bool {
	return pgtype.Bool{Bool: l.Started != nil && *l.Started, Valid: l.Started != nil}
}

// inboxTasks reads a page of the tasks l.Who has rows of, and the latest
// rows of each.
func (o ofOrg) inboxTasks(ctx context.Context, l task.InboxListing, afterAt pgtype.Timestamptz, afterID pgtype.UUID) ([]db.ListInboxLatestRow, []task.InboxGroup, error) {
	found, err := o.q.ListInboxTasks(ctx, db.ListInboxTasksParams{
		Who: l.Who, OrgGrn: o.org.String(), Done: l.Done, Unread: l.Unread, Started: started(l),
		AfterAt: afterAt, AfterID: afterID, Most: int32(l.Max), Held: o.held.on, Among: o.held.among,
	})
	if err != nil {
		return nil, nil, pgxerr.Classify(err, "list the Inbox", nil, nil)
	}
	groups := make([]task.InboxGroup, len(found))
	of := make([]pgtype.UUID, len(found))
	for i, f := range found {
		groups[i] = task.InboxGroup{TaskID: uuid.UUID(f.TaskID.Bytes).String(), At: f.LastAt.Time}
		of[i] = f.TaskID
	}
	rows, err := o.q.ListInboxLatest(ctx, db.ListInboxLatestParams{
		Who: l.Who, OrgGrn: o.org.String(), Tasks: of, Done: l.Done, Unread: l.Unread, Started: started(l),
		Most: int64(l.PerTask),
	})
	return rows, groups, pgxerr.Classify(err, "list the Inbox", nil, nil)
}

// inboxOfTask reads a page of the rows of l.Task.
func (o ofOrg) inboxOfTask(ctx context.Context, l task.InboxListing, afterAt pgtype.Timestamptz, afterID pgtype.UUID) ([]db.ListInboxLatestRow, []task.InboxGroup, error) {
	id, err := uuid.Parse(l.Task)
	if err != nil {
		return nil, nil, nil
	}
	found, err := o.q.ListInboxOfTask(ctx, db.ListInboxOfTaskParams{
		Who: l.Who, OrgGrn: o.org.String(), TaskID: uid(id), Done: l.Done, Unread: l.Unread, Started: started(l),
		AfterAt: afterAt, AfterID: afterID, Most: int32(l.Max), Held: o.held.on, Among: o.held.among,
	})
	if err != nil || len(found) == 0 {
		return nil, nil, pgxerr.Classify(err, "list the Inbox", nil, nil)
	}
	rows := make([]db.ListInboxLatestRow, len(found))
	for i, f := range found {
		rows[i] = db.ListInboxLatestRow(f)
	}
	return rows, []task.InboxGroup{{TaskID: id.String(), At: rows[0].At.Time}}, nil
}

// taskReads reads each task of a list once, for one viewer.
type taskReads struct {
	o      ofOrg
	viewer string
	// tasks holds nil for one the viewer is not in.
	tasks map[uuid.UUID]*task.State
}

// load reads those of ids that are not read yet, as the viewer reads
// them: the right to what a row links is asked as the row is shown.
func (r taskReads) load(ctx context.Context, ids []uuid.UUID) error {
	var rest []uuid.UUID
	for _, id := range ids {
		if _, there := r.tasks[id]; !there {
			r.tasks[id] = nil
			rest = append(rest, id)
		}
	}
	read, err := r.o.tasks(ctx, r.viewer, rest)
	if err != nil {
		return err
	}
	for i := range read {
		r.tasks[uuid.MustParse(read[i].ID)] = &read[i]
	}
	return nil
}

// fill puts rows into their groups, with what each is of.
func (r taskReads) fill(ctx context.Context, groups []task.InboxGroup, rows []db.ListInboxLatestRow) error {
	of := make([]uuid.UUID, len(groups))
	for i, g := range groups {
		id, err := uuid.Parse(g.TaskID)
		if err != nil {
			return pgxerr.Classify(err, "read a row of the Inbox", nil, nil)
		}
		of[i] = id
	}
	if err := r.load(ctx, of); err != nil {
		return err
	}
	var read []db.ListInboxLatestRow
	for _, row := range rows {
		if r.tasks[row.TaskID.Bytes] != nil {
			read = append(read, row)
		}
	}
	moves, err := r.o.movesOf(ctx, read)
	if err != nil {
		return err
	}
	comments, err := r.o.commentsOf(ctx, read)
	if err != nil {
		return err
	}
	for i := range groups {
		g := &groups[i]
		g.Task = r.tasks[of[i]]
		for _, row := range rows {
			if row.TaskID.Bytes != of[i] {
				continue
			}
			out := task.InboxRow{
				ID: uuid.UUID(row.ID.Bytes).String(), At: row.At.Time, OfType: row.OfType,
				OfID: uuid.UUID(row.OfID.Bytes).String(), Read: row.ReadAt.Valid, Done: row.DoneAt.Valid,
				Unstarted: !row.Started,
			}
			if row.Later.Valid {
				out.Later = &row.Later.Time
			}
			if m, ok := moves[of[i]][out.OfID]; ok && row.OfType == task.OfMove {
				out.Move = &m
			}
			if c, ok := comments[of[i]][out.OfID]; ok && row.OfType == task.OfComment {
				out.Comment = &c
			}
			g.Rows = append(g.Rows, out)
		}
	}
	return nil
}

// named answers the tasks and the IDs of what rows of the kind ofType
// are of.
func named(rows []db.ListInboxLatestRow, ofType string) (tasks, ids []pgtype.UUID) {
	for _, r := range rows {
		if r.OfType != ofType {
			continue
		}
		if !slices.Contains(tasks, r.TaskID) {
			tasks = append(tasks, r.TaskID)
		}
		ids = append(ids, r.OfID)
	}
	return tasks, ids
}

// movesOf answers the moves rows are of, by their tasks and IDs.
func (o ofOrg) movesOf(ctx context.Context, rows []db.ListInboxLatestRow) (map[uuid.UUID]map[string]task.Moved, error) {
	out := map[uuid.UUID]map[string]task.Moved{}
	tasks, ids := named(rows, task.OfMove)
	if len(ids) == 0 {
		return out, nil
	}
	found, err := o.q.GetMoves(ctx, db.GetMovesParams{OrgGrn: o.org.String(), Tasks: tasks, Ids: ids})
	if err != nil {
		return nil, pgxerr.Classify(err, "read a task's moves", nil, nil)
	}
	for _, r := range found {
		id := uuid.UUID(r.TaskID.Bytes)
		m, err := o.on(id).moved(ctx, db.ListMovesRow{ID: r.ID, ByGrn: r.ByGrn, At: r.At, Said: r.Said, KeyVersion: r.KeyVersion})
		if err != nil {
			return nil, err
		}
		if out[id] == nil {
			out[id] = map[string]task.Moved{}
		}
		out[id][m.ID] = m
	}
	return out, nil
}

// commentsOf answers the comments rows are of, those that are still
// there, by their tasks and IDs.
func (o ofOrg) commentsOf(ctx context.Context, rows []db.ListInboxLatestRow) (map[uuid.UUID]map[string]task.Comment, error) {
	out := map[uuid.UUID]map[string]task.Comment{}
	tasks, ids := named(rows, task.OfComment)
	if len(ids) == 0 {
		return out, nil
	}
	found, err := o.q.GetComments(ctx, db.GetCommentsParams{OrgGrn: o.org.String(), Tasks: tasks, Ids: ids})
	if err != nil {
		return nil, pgxerr.Classify(err, "read a comment", nil, nil)
	}
	for _, r := range found {
		id := uuid.UUID(r.TaskID.Bytes)
		c, err := o.on(id).comment(ctx, db.GetCommentRow{
			ID: r.ID, ByGrn: r.ByGrn, At: r.At, EditedAt: r.EditedAt, Said: r.Said, KeyVersion: r.KeyVersion, Seq: r.Seq, Outside: r.Outside,
		})
		if err != nil {
			return nil, err
		}
		if out[id] == nil {
			out[id] = map[string]task.Comment{}
		}
		out[id][c.ID] = c
	}
	return out, nil
}

// members are those the rows name as having done something who are
// still of the organization.
func (o ofOrg) members(ctx context.Context, groups []task.InboxGroup) ([]string, error) {
	var whom []string
	for _, g := range groups {
		for _, r := range g.Rows {
			switch {
			case r.Move != nil:
				whom = append(whom, r.Move.By)
				// How a question ended names who answered it too.
				if q := g.Task.Sent(*r.Move); q != nil && q.Answer != nil {
					whom = append(whom, q.Answer.By)
				}
			case r.Comment != nil:
				whom = append(whom, r.Comment.By)
			case r.Company != nil && r.Company.By != "":
				whom = append(whom, r.Company.By)
			}
		}
	}
	if len(whom) == 0 {
		return nil, nil
	}
	slices.Sort(whom)
	out, err := o.q.ActiveParties(ctx, db.ActivePartiesParams{OrgGrn: o.org.String(), Whom: slices.Compact(whom)})
	return out, pgxerr.Classify(err, "read who is of an organization", nil, nil)
}

// ActiveOf implements task.Repository.
func (s *Store) ActiveOf(ctx context.Context, org grn.GRN, whom []string) ([]string, error) {
	var out []string
	err := s.keys.WithPages(ctx, "read who is of an organization", func(tx pgx.Tx, _ seal.PageKeys) error {
		found, err := db.New(tx).ActiveParties(ctx, db.ActivePartiesParams{OrgGrn: org.String(), Whom: whom})
		out = found
		return pgxerr.Classify(err, "read who is of an organization", nil, nil)
	})
	return out, err
}

// InboxOrgs implements task.Repository.
func (s *Store) InboxOrgs(ctx context.Context, who string, ids []string) ([]grn.GRN, error) {
	var out []grn.GRN
	err := s.keys.WithPages(ctx, "read rows of the Inbox", func(tx pgx.Tx, _ seal.PageKeys) error {
		found, err := db.New(tx).InboxOrgs(ctx, db.InboxOrgsParams{Who: who, Ids: rowIDs(ids)})
		if err != nil {
			return pgxerr.Classify(err, "read rows of the Inbox", nil, nil)
		}
		for _, f := range found {
			of, err := grn.Parse(f)
			if err != nil {
				return pgxerr.Classify(err, "read rows of the Inbox", nil, nil)
			}
			out = append(out, of)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// rowIDs are those of ids that may name a row.
func rowIDs(ids []string) []pgtype.UUID {
	var out []pgtype.UUID
	for _, id := range ids {
		if parsed, err := uuid.Parse(id); err == nil {
			out = append(out, uid(parsed))
		}
	}
	return out
}

// Mark implements task.Repository.
func (s *Store) Mark(ctx context.Context, org grn.GRN, who string, ids []string, m task.InboxMarks) error {
	var only string
	if !org.IsZero() {
		only = org.String()
	}
	return s.keys.WithPages(ctx, "mark the Inbox", func(tx pgx.Tx, keys seal.PageKeys) error {
		q := db.New(tx)
		rows, err := q.LockInboxRows(ctx, db.LockInboxRowsParams{Who: who, Ids: rowIDs(ids), OrgGrn: only})
		if err != nil {
			return pgxerr.Classify(err, "read rows of the Inbox", nil, nil)
		}
		byOrg := map[string][]db.ListInboxLatestRow{}
		for _, r := range rows {
			byOrg[r.OrgGrn] = append(byOrg[r.OrgGrn], db.ListInboxLatestRow{ID: r.ID, TaskID: r.TaskID, OfType: r.OfType, OfID: r.OfID})
		}
		var found []pgtype.UUID
		for _, name := range slices.Sorted(maps.Keys(byOrg)) {
			// A row of no organization is an event's, which asks nothing.
			if name == "" {
				if others(ctx) {
					continue
				}
				for _, r := range byOrg[name] {
					found = append(found, r.ID)
				}
				continue
			}
			of, err := grn.Parse(name)
			if err != nil {
				return pgxerr.Classify(err, "read rows of the Inbox", nil, nil)
			}
			o := ofOrg{q: q, keys: keys, org: of}
			// Rows of an organization one is no longer active in are not
			// listed to them, and are passed over as another's are.
			switch err := o.on(uuid.Nil).active(ctx, who); {
			case errors.Is(err, task.ErrNotFound):
				continue
			case err != nil:
				return err
			}
			runs, err := o.runs(ctx, who)
			if err != nil {
				return err
			}
			if o.held, err = o.holding(ctx); err != nil {
				return err
			}
			// Nor is a row a run is not given.
			byOrg[name] = slices.DeleteFunc(byOrg[name], func(r db.ListInboxLatestRow) bool {
				return o.held.on && r.TaskID.Valid && !slices.Contains(o.held.among, r.TaskID) ||
					o.held.on && !r.TaskID.Valid && !o.held.links
			})
			// Nor is a row of its data, to who does not run it.
			byOrg[name] = slices.DeleteFunc(byOrg[name], func(r db.ListInboxLatestRow) bool {
				return r.OfType == task.OfCompany && !runs
			})
			if m.Done != nil && *m.Done && !slices.Contains(m.Unread, of) {
				open, err := o.asksStill(ctx, who, byOrg[name])
				if err != nil {
					return err
				}
				if open {
					return task.ErrYourTurn
				}
			}
			for _, r := range byOrg[name] {
				found = append(found, r.ID)
			}
		}
		later := pgtype.Timestamptz{}
		if m.Later != nil {
			later = stamp(m.Later.In(time.UTC))
		}
		return pgxerr.Classify(q.MarkInboxRows(ctx, db.MarkInboxRowsParams{
			Read: flag(m.Read), Done: flag(m.Done), PutOff: m.PutOff, Later: later, Ids: found,
		}), "mark the Inbox", nil, nil)
	})
}

// asksStill reports whether a row of a move among rows has a question
// that is still open for who. A task they are not in asks them nothing.
func (o ofOrg) asksStill(ctx context.Context, who string, rows []db.ListInboxLatestRow) (bool, error) {
	tasks, _ := named(rows, task.OfMove)
	read := taskReads{o: o, viewer: who, tasks: map[uuid.UUID]*task.State{}}
	of := make([]uuid.UUID, len(tasks))
	for i, t := range tasks {
		of[i] = t.Bytes
	}
	if err := read.load(ctx, of); err != nil {
		return false, err
	}
	moves, err := o.movesOf(ctx, rows)
	if err != nil {
		return false, err
	}
	for id, sent := range moves {
		t := read.tasks[id]
		if t == nil {
			continue
		}
		for _, m := range sent {
			if q := t.Sent(m); q != nil && q.Open() && t.Head.Answers(who, q.By) {
				return true, nil
			}
		}
	}
	return false, nil
}

func flag(v *bool) pgtype.Bool {
	if v == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *v, Valid: true}
}
