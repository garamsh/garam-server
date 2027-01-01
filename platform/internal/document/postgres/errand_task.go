package postgres

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// pageIDs is those of ids that can name a page.
func pageIDs(ids []string) []pgtype.UUID {
	out := make([]pgtype.UUID, 0, len(ids))
	for _, id := range ids {
		if page, err := nodeID(id); err == nil {
			out = append(out, page)
		}
	}
	return out
}

// taskWordsKey is what a let of a task's own words is kept under, which
// is no page's ID: a task that was a page keeps that page's.
func taskWordsKey(task string) pgtype.UUID {
	return pgtype.UUID{Bytes: uuid.NewSHA1(uuid.NameSpaceOID, []byte("the words of task "+task)), Valid: true}
}

// MayReadForTask implements document.ErrandStore.
func (s *Store) MayReadForTask(ctx context.Context, t document.TaskReading, ids []string, covered func([]string) (map[string]bool, error)) (map[string]bool, error) {
	held, err := errandPages(ctx, s.reads(), t.Org, pageIDs(t.Linked), pageIDs(ids))
	if err != nil {
		return nil, err
	}
	// A page its owner let it read is read whoever reads the task: what
	// is written after is held to those the owner was told of.
	let := errandLets{}
	if t.Errand != "" {
		if let, err = taskLets(ctx, s.reads(), t, t.Owner, t.Errand); err != nil {
			return nil, err
		}
	}
	var may []string
	for id, page := range held {
		if !let.opens[id] && page.Beneath && page.Covers(t.Readers) {
			may = append(may, id)
		}
	}
	slices.Sort(may)
	lets, err := covered(may)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for id := range held {
		if lets[id] || let.opens[id] {
			out[id] = true
		}
	}
	return out, nil
}

// KeepTaskReads implements document.ErrandStore.
func (s *Store) KeepTaskReads(ctx context.Context, t document.TaskReading, ids []string) (bool, error) {
	pages := pageIDs(ids)
	if len(pages) == 0 {
		return false, nil
	}
	var marked bool
	err := s.plain(ctx, "keep what the bot reads", func(q *queries) error {
		if err := q.PutTaskErrandReads(ctx, db.PutTaskErrandReadsParams{
			Task: mustID(t.Task), OrgGrn: t.Org.String(), BotGrn: t.Bot,
			Conversation: int32(t.Conversation), Pages: pages,
		}); err != nil {
			return pgxerr.Classify(err, "keep what the bot reads", nil, nil)
		}
		var err error
		marked, err = q.AnyPageMarked(ctx, db.AnyPageMarkedParams{OrgGrn: t.Org.String(), Ids: pages})
		return pgxerr.Classify(err, "read the pages", nil, nil)
	})
	return marked, err
}

// ReadersAmong implements document.ErrandStore.
func (s *Store) ReadersAmong(ctx context.Context, org grn.GRN, ids []string) ([]document.ErrandReader, error) {
	rows, err := s.reads().ReadersAmong(ctx, db.ReadersAmongParams{OrgGrn: org.String(), Ids: ids})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the task's readers", nil, nil)
	}
	out := make([]document.ErrandReader, len(rows))
	for i, r := range rows {
		out[i] = document.ErrandReader{ID: r.Grn, Owner: r.Owner}
	}
	return out, nil
}

// TaskReads implements document.ErrandStore.
func (s *Store) TaskReads(ctx context.Context, t document.TaskReading) ([]string, error) {
	read, err := taskReads(ctx, s.reads(), t)
	return uuidStrings(read), err
}

func taskReads(ctx context.Context, q *queries, t document.TaskReading) ([]pgtype.UUID, error) {
	task, err := nodeID(t.Task)
	if err != nil {
		return nil, document.ErrErrandPage
	}
	read, err := q.ErrandReads(ctx, db.ErrandReadsParams{NodeID: task, OrgGrn: t.Org.String(), BotGrn: t.Bot, Conversation: int32(t.Conversation)})
	return read, pgxerr.Classify(err, "read what the conversation has read", nil, nil)
}

// inWrite are the queries in the transaction of a write of the base's.
func (s *Store) inWrite(tx any) (*queries, error) {
	t, ok := tx.(pgx.Tx)
	if !ok {
		return nil, errorx.New(errorx.KindInternal, "no transaction to ask in")
	}
	q := newQueries(db.New(t), s.Reads())
	q.t, q.tasks = t, s.tasks
	return q, nil
}

// CheckTaskReads implements document.ErrandStore.
func (s *Store) CheckTaskReads(ctx context.Context, tx any, t document.TaskReading, owner, errand string, asked document.ErrandAsked) ([]document.ErrandPage, error) {
	q, err := s.inWrite(tx)
	if err != nil {
		return nil, err
	}
	read, err := taskReads(ctx, q, t)
	if err != nil || len(read) == 0 {
		return nil, err
	}
	if err := settled(ctx, q, t.Org, read, asked); err != nil {
		return nil, err
	}
	held, err := errandPages(ctx, q, t.Org, pageIDs(t.Linked), read)
	if err != nil {
		return nil, err
	}
	let, err := taskLets(ctx, q, t, owner, errand)
	if err != nil {
		return nil, err
	}
	var out []document.ErrandPage
	for _, id := range read {
		page := uuidString(id)
		if _, was := asked.Lets[page]; !was {
			return nil, document.ErrErrandReadMore
		}
		if past := document.ErrandMisses(page, held, t.Readers, asked, let.to[page]); len(past) > 0 {
			out = append(out, document.ErrandPage{Page: page, Readers: past})
		}
	}
	return out, nil
}

// taskLets is what the owner of an errand of a task let it have, in the
// conversation of t: a page it was let read is so in every one.
func taskLets(ctx context.Context, q *queries, t document.TaskReading, owner, errand string) (errandLets, error) {
	rows, err := q.TaskErrandLets(ctx, db.TaskErrandLetsParams{
		OrgGrn: t.Org.String(), OwnerGrn: owner, ErrandID: mustID(errand), Conversation: int32(t.Conversation),
	})
	if err != nil {
		return errandLets{}, pgxerr.Classify(err, "read what the owner let the bot have", nil, nil)
	}
	out := errandLets{to: map[string]map[string]bool{}, opens: map[string]bool{}}
	for _, r := range rows {
		page := uuidString(r.PageID)
		if out.to[page] == nil {
			out.to[page] = map[string]bool{}
		}
		for _, who := range r.Readers {
			out.to[page][who] = true
		}
		out.opens[page] = out.opens[page] || r.Opens
	}
	return out, nil
}

// LetTaskPages implements document.ErrandStore.
func (s *Store) LetTaskPages(ctx context.Context, tx any, t document.TaskReading, owner, errand, question string, opens bool, pages []document.ErrandPage) error {
	q, err := s.inWrite(tx)
	if err != nil {
		return err
	}
	for _, p := range pages {
		page, err := nodeID(p.Page)
		if err != nil {
			return document.ErrUnknownNode
		}
		if p.Task {
			page = taskWordsKey(p.Page)
		}
		if err := q.LetTaskErrandPage(ctx, db.LetTaskErrandPageParams{
			OrgGrn: t.Org.String(), OwnerGrn: owner, ErrandID: mustID(errand), QuestionID: mustID(question), PageID: page,
			Conversation: int32(t.Conversation), Opens: opens, Readers: append([]string{}, p.Readers...),
		}); err != nil {
			return pgxerr.Classify(err, "let the bot have a page", nil, nil)
		}
	}
	return nil
}

// CountTaskReaders implements document.ErrandStore.
func (s *Store) CountTaskReaders(ctx context.Context, t document.TaskReading, page string, asked document.ErrandAsked) (document.ErrandPage, bool, error) {
	about := document.ErrandPage{Page: page}
	id, err := nodeID(page)
	if err != nil {
		return about, false, nil
	}
	q := s.reads()
	switch err := settled(ctx, q, t.Org, []pgtype.UUID{id}, asked); {
	case errors.Is(err, document.ErrErrandReadMore):
		asked = document.ErrandAsked{}
	case err != nil:
		return about, false, err
	}
	held, err := errandPages(ctx, q, t.Org, pageIDs(t.Linked), []pgtype.UUID{id})
	if err != nil {
		return about, false, err
	}
	about.Page = uuidString(id)
	if _, there := held[about.Page]; !there {
		return about, false, nil
	}
	about.Readers = document.ErrandMisses(about.Page, held, t.Readers, asked, nil)
	return about, true, nil
}
