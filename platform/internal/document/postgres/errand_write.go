package postgres

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// Under implements document.ErrandStore.
func (s *Store) Under(w document.ErrandWrite) document.NodeStore {
	under := *s
	under.under = &w
	return &under
}

// errandAuthor is the errand a row was written on, nil where it names
// none.
func errandAuthor(bot, name, owner, ownerName string) *document.ErrandAuthor {
	if owner == "" {
		return nil
	}
	return &document.ErrandAuthor{Bot: bot, BotName: name, Owner: owner, OwnerName: ownerName}
}

// errandWriter is who writes in the run w.
func errandWriter(ctx context.Context, q *queries, w document.ErrandWord) (*document.ErrandAuthor, error) {
	row, err := q.GetErrand(ctx, db.GetErrandParams{OwnerGrn: w.Owner, ID: mustID(w.ID)})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the errand", document.ErrUnknownErrand, nil)
	}
	owner, err := q.ParticipantName(ctx, w.Owner)
	if err != nil {
		return nil, pgxerr.Classify(err, "read the owner's name", nil, nil)
	}
	return errandAuthor(w.Bot, row.BotName, w.Owner, owner.Name), nil
}

// creditErrand adds the bot of a to those that wrote a version on an
// errand, once for a name and an owner.
func creditErrand(on []document.ErrandAuthor, a db.ErrandAuthorsRow) []document.ErrandAuthor {
	who := document.ErrandAuthor{Bot: a.BotGrn, BotName: a.BotName, Owner: a.OwnerGrn, OwnerName: a.OwnerName}
	if slices.Contains(on, who) {
		return on
	}
	return append(on, who)
}

// holdErrandWrite holds what a write in a run stands on until the
// transaction ends, and refuses it where that does not hold: who the
// organization's pages are shared with, then the task's page, then the
// errand. Whatever ends the errand takes them in that order.
func holdErrandWrite(ctx context.Context, q *queries, org grn.GRN, w document.ErrandWrite) error {
	if err := q.LockMoves(ctx, org.String()); err != nil {
		return pgxerr.Classify(err, "lock moves", nil, nil)
	}
	key := db.GetErrandParams{OwnerGrn: w.Word.Owner, ID: mustID(w.Word.ID)}
	row, err := q.GetErrand(ctx, key)
	if err != nil {
		return pgxerr.Classify(err, "read the errand", document.ErrUnknownErrand, nil)
	}
	task, err := lockTask(ctx, q, org, uuidString(row.NodeID))
	if err != nil {
		return err
	}
	if row, err = q.HoldErrand(ctx, db.HoldErrandParams(key)); err != nil {
		return pgxerr.Classify(err, "read the errand", document.ErrUnknownErrand, nil)
	}
	e, err := errandFrom(row)
	if err != nil {
		return err
	}
	switch {
	case e.State == cowork.ErrandOver:
		return document.ErrErrandOver
	case e.State != cowork.ErrandWorking || e.Runs != w.Word.Run || e.Bot != w.Word.Bot || e.Org != org ||
		uuidString(row.SessionID) != w.Word.Session || row.RunKey.String != w.Word.Key || !row.Conversation.Valid:
		return document.ErrErrandState
	case document.TaskOf(task).Assignee != e.Owner:
		return document.ErrErrandOver
	}
	if err := errandsOn(ctx, q, org); err != nil {
		return err
	}
	target, err := nodeID(w.Target)
	if err != nil {
		return document.ErrErrandPage
	}
	held, err := errandPages(ctx, q, org, row.NodeID, []pgtype.UUID{row.NodeID, target})
	if err != nil {
		return err
	}
	if to, there := held[w.Target]; !there || !to.Beneath || !to.Covers(held[e.Page]) {
		return document.ErrErrandPage
	}
	covered, err := conversationCovered(ctx, q, org, conversation{task: row.NodeID, bot: e.Bot, number: row.Conversation.Int32}, target, w.Asked)
	if err == nil && !covered {
		err = document.ErrErrandReaders
	}
	return err
}

// errandPages answers what gives each of the pages ids its readers. One
// that is not there, or is in the trash, is not among them.
func errandPages(ctx context.Context, q *queries, org grn.GRN, task pgtype.UUID, ids []pgtype.UUID) (map[string]document.PageReaders, error) {
	pages, err := q.ErrandPages(ctx, db.ErrandPagesParams{OrgGrn: org.String(), Ids: ids, Task: task})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the errand's pages", nil, nil)
	}
	lists, err := q.ErrandLists(ctx, db.ErrandListsParams{OrgGrn: org.String(), Ids: ids})
	if err != nil {
		return nil, pgxerr.Classify(err, "read whom the pages are shared with", nil, nil)
	}
	bots, err := q.ErrandBots(ctx, db.ErrandBotsParams{OrgGrn: org.String(), Ids: ids})
	if err != nil {
		return nil, pgxerr.Classify(err, "read which bots the pages are shared with", nil, nil)
	}
	out := make(map[string]document.PageReaders, len(pages))
	for _, p := range pages {
		out[uuidString(p.Page)] = document.PageReaders{Beneath: p.Beneath, Public: p.Public, Bots: map[string]bool{}, Lists: map[string]document.PageList{}}
	}
	for _, b := range bots {
		if page, there := out[uuidString(b.Page)]; there {
			page.Bots[b.Bot] = true
		}
	}
	for _, r := range lists {
		page, there := out[uuidString(r.Page)]
		if !there {
			continue
		}
		list := page.Lists[uuidString(r.List)]
		switch {
		case r.Through && list.Within == nil:
			list.Within = map[string]bool{r.Who: true}
		case r.Through:
			list.Within[r.Who] = true
		case r.Who != "":
			list.Named = append(list.Named, r.Who)
		}
		page.Lists[uuidString(r.List)] = list
	}
	return out, nil
}

// conversation is one conversation of a task and a bot.
type conversation struct {
	task   pgtype.UUID
	bot    string
	number int32
}

// conversationCovered reports whether every reader of the page to may
// read all that c has read, as asked has it of the policy service too.
func conversationCovered(ctx context.Context, q *queries, org grn.GRN, c conversation, to pgtype.UUID, asked map[string]bool) (bool, error) {
	read, err := q.ErrandReads(ctx, db.ErrandReadsParams{NodeID: c.task, BotGrn: c.bot, Conversation: c.number})
	if err != nil {
		return false, pgxerr.Classify(err, "read what the conversation has read", nil, nil)
	}
	held, err := errandPages(ctx, q, org, c.task, append(slices.Clone(read), to))
	if err != nil {
		return false, err
	}
	readers, there := held[uuidString(to)]
	if !there {
		return false, nil
	}
	for _, id := range read {
		if id == to {
			continue
		}
		page, there := held[uuidString(id)]
		if !there || !page.Covers(readers) {
			return false, nil
		}
		covered, was := asked[uuidString(id)]
		if !was {
			return false, document.ErrErrandReadMore
		}
		if !covered {
			return false, nil
		}
	}
	return true, nil
}

// askReaders has the errand of a write that was refused for its readers
// wait on its owner.
func (s *Store) askReaders(ctx context.Context, org grn.GRN) error {
	word := s.under.Word
	e, err := s.Errand(ctx, word.Owner, word.ID)
	if err != nil {
		return err
	}
	return s.plain(ctx, "ask the bot's owner", func(q *queries) error {
		cur, err := lockTask(ctx, q, org, e.Page)
		if err != nil {
			return err
		}
		n, err := q.AskErrand(ctx, db.AskErrandParams{OwnerGrn: word.Owner, ID: mustID(word.ID), Run: int32(word.Run)})
		if err != nil || n == 0 {
			return pgxerr.Classify(err, "ask the bot's owner", nil, nil)
		}
		return errandChanged(ctx, q, cur)
	})
}

// ReadOnErrand implements document.ErrandStore.
func (s *Store) ReadOnErrand(ctx context.Context, w document.ErrandWord, ids []string, covered func([]string) (map[string]bool, error)) (map[string]bool, error) {
	e, err := s.Errand(ctx, w.Owner, w.ID)
	if err != nil {
		return nil, err
	}
	task := mustID(e.Page)
	pages := []pgtype.UUID{task}
	for _, id := range ids {
		if page, err := nodeID(id); err == nil {
			pages = append(pages, page)
		}
	}
	q := s.reads()
	held, err := errandPages(ctx, q, e.Org, task, pages)
	if err != nil {
		return nil, err
	}
	readers, there := held[e.Page]
	if !there {
		return nil, document.ErrErrandPage
	}
	var may []string
	for id, page := range held {
		if page.Beneath && page.Covers(readers) {
			may = append(may, id)
		}
	}
	lets, err := covered(may)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	var kept []pgtype.UUID
	for _, id := range pages {
		if at := uuidString(id); lets[at] && !out[at] && slices.Contains(ids, at) {
			out[at], kept = true, append(kept, id)
		}
	}
	if len(kept) == 0 {
		return out, nil
	}
	runs, err := q.PutErrandReads(ctx, db.PutErrandReadsParams{OwnerGrn: w.Owner, ID: mustID(w.ID), Run: int32(w.Run), Pages: kept})
	if err != nil {
		return nil, pgxerr.Classify(err, "keep what the bot reads", nil, nil)
	}
	if runs == 0 {
		return nil, document.ErrErrandState
	}
	return out, nil
}

// ErrandRead implements document.ErrandStore.
func (s *Store) ErrandRead(ctx context.Context, task, bot string) ([]string, error) {
	id, err := nodeID(task)
	if err != nil {
		return nil, document.ErrUnknownNode
	}
	q := s.reads()
	last, err := q.LastErrandConversation(ctx, db.LastErrandConversationParams{NodeID: id, BotGrn: bot})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the conversation", nil, nil)
	}
	read, err := q.ErrandReads(ctx, db.ErrandReadsParams{NodeID: id, BotGrn: bot, Conversation: last})
	if err != nil {
		return nil, pgxerr.Classify(err, "read what the conversation has read", nil, nil)
	}
	return uuidStrings(read), nil
}

// OrgReaders implements document.ErrandStore.
func (s *Store) OrgReaders(ctx context.Context, org grn.GRN, max int) ([]string, error) {
	who, err := s.reads().OrgReaders(ctx, db.OrgReadersParams{OrgGrn: org.String(), Max: int32(max)})
	return who, pgxerr.Classify(err, "read the organization's readers", nil, nil)
}
