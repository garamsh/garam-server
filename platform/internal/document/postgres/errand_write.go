package postgres

import (
	"context"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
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
func errandAuthor(bot, name string, look []byte, owner, ownerName string) (*document.ErrandAuthor, error) {
	if owner == "" {
		return nil, nil
	}
	l, err := botlook.FromColumn(look)
	if err != nil {
		return nil, err
	}
	return &document.ErrandAuthor{Bot: bot, BotName: name, Owner: owner, OwnerName: ownerName, BotLook: l}, nil
}

// errandWriter is who writes in the run w.
func errandWriter(ctx context.Context, q *queries, w document.ErrandWord) (*document.ErrandAuthor, error) {
	if run := q.taskRun; run != nil {
		owner, err := q.ParticipantName(ctx, w.Owner)
		if err != nil {
			return nil, pgxerr.Classify(err, "read the owner's name", nil, nil)
		}
		return &document.ErrandAuthor{Bot: w.Bot, BotName: run.BotName, Owner: w.Owner, OwnerName: owner.Name, BotLook: run.BotLook}, nil
	}
	row, err := q.GetErrand(ctx, db.GetErrandParams{OwnerGrn: w.Owner, ID: mustID(w.ID)})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the errand", document.ErrUnknownErrand, nil)
	}
	owner, err := q.ParticipantName(ctx, w.Owner)
	if err != nil {
		return nil, pgxerr.Classify(err, "read the owner's name", nil, nil)
	}
	return errandAuthor(w.Bot, row.BotName, row.BotLook, w.Owner, owner.Name)
}

// creditErrand adds the bot of a to those that wrote a version on an
// errand, once for a bot: as it was on the last of its errands, which
// comes after the others.
func creditErrand(on []document.ErrandAuthor, a db.ErrandAuthorsRow) ([]document.ErrandAuthor, error) {
	who, err := errandAuthor(a.BotGrn, a.BotName, a.BotLook, a.OwnerGrn, a.OwnerName)
	if err != nil {
		return on, err
	}
	return credit(on, *who), nil
}

func credit(on []document.ErrandAuthor, who document.ErrandAuthor) []document.ErrandAuthor {
	if i := slices.IndexFunc(on, func(o document.ErrandAuthor) bool { return o.Bot == who.Bot }); i >= 0 {
		on[i] = who
		return on
	}
	return append(on, who)
}

// holdErrandWrite holds what a write in a run stands on until the
// transaction ends, and refuses it where that does not hold: who the
// organization's pages are shared with, then the task's page, then the
// errand. Whatever ends the errand takes them in that order. past is
// set to the pages read that a reader of the page written to may not,
// where that is why.
func holdErrandWrite(ctx context.Context, q *queries, org grn.GRN, w document.ErrandWrite, past *[]document.ErrandPage) error {
	if err := q.LockMoves(ctx, org.String()); err != nil {
		return pgxerr.Classify(err, "lock moves", nil, nil)
	}
	if w.Task != nil {
		return holdTaskErrandWrite(ctx, q, org, w, past)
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
	held, err := errandPages(ctx, q, org, []pgtype.UUID{row.NodeID}, []pgtype.UUID{row.NodeID, target})
	if err != nil {
		return err
	}
	if to, there := held[w.Target]; !there || !to.Beneath || !to.Covers(held[e.Page]) {
		return document.ErrErrandPage
	}
	c := conversation{task: row.NodeID, bot: e.Bot, number: row.Conversation.Int32, owner: e.Owner, errand: row.ID}
	if *past, err = conversationMisses(ctx, q, org, c, target, w.Asked); err == nil && len(*past) > 0 {
		err = document.ErrErrandReaders
	}
	return err
}

// onItsTask refuses a move in a run on any page but its errand's own. A
// task beneath it is another's work, though the owner may be one of its
// parties.
func onItsTask(ctx context.Context, q *queries, w document.ErrandWord, page string) error {
	row, err := q.GetErrand(ctx, db.GetErrandParams{OwnerGrn: w.Owner, ID: mustID(w.ID)})
	if err != nil {
		return pgxerr.Classify(err, "read the errand", document.ErrUnknownErrand, nil)
	}
	if id, err := nodeID(page); err != nil || id != row.NodeID {
		return document.ErrErrandPage
	}
	return nil
}

// mentionsNobody refuses a page written in a run that newly mentions
// somebody, as a comment that does is refused.
func (s *Store) mentionsNobody(before *document.Node, next document.Node) error {
	if s.under == nil {
		return nil
	}
	var was string
	if before != nil {
		was = before.Body
	}
	if len(document.NewMentions(next.Editor, was, next.Body)) > 0 {
		return document.ErrErrandMention
	}
	return nil
}

// errandPages answers what gives each of the pages ids its readers. One
// that is not there, or is in the trash, is not among them.
func errandPages(ctx context.Context, q *queries, org grn.GRN, roots, ids []pgtype.UUID) (map[string]document.PageReaders, error) {
	pages, err := q.ErrandPages(ctx, db.ErrandPagesParams{OrgGrn: org.String(), Ids: ids, Roots: roots})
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

// conversation is one conversation of a task and a bot, and the errand
// it is held in.
type conversation struct {
	task   pgtype.UUID
	bot    string
	number int32
	owner  string
	errand pgtype.UUID
}

// settled refuses what the policy service answered of pages where who
// reads them is not what it was then.
func settled(ctx context.Context, q *queries, org grn.GRN, pages []pgtype.UUID, asked document.ErrandAsked) error {
	if asked.Stamp == "" {
		return nil
	}
	now, err := errandStamp(ctx, q, org, pages)
	if err == nil && !asked.Holds(now) {
		err = document.ErrErrandReadMore
	}
	return err
}

// conversationMisses answers each page c has read that a reader of the
// page to may not read, as asked has it of the policy service too, and
// who that is. Those the owner let the errand tell are none.
func conversationMisses(ctx context.Context, q *queries, org grn.GRN, c conversation, to pgtype.UUID, asked document.ErrandAsked) ([]document.ErrandPage, error) {
	read, err := q.ErrandReads(ctx, db.ErrandReadsParams{NodeID: c.task, OrgGrn: org.String(), BotGrn: c.bot, Conversation: c.number})
	if err != nil {
		return nil, pgxerr.Classify(err, "read what the conversation has read", nil, nil)
	}
	pages := append(slices.Clone(read), to)
	if err := settled(ctx, q, org, pages, asked); err != nil {
		return nil, err
	}
	held, err := errandPages(ctx, q, org, []pgtype.UUID{c.task}, pages)
	if err != nil {
		return nil, err
	}
	readers, there := held[uuidString(to)]
	if !there {
		return nil, document.ErrErrandPage
	}
	lets, err := q.errandLets(ctx, c.owner, c.errand, c.number)
	if err != nil {
		return nil, err
	}
	var out []document.ErrandPage
	for _, id := range read {
		if id == to {
			continue
		}
		page := uuidString(id)
		if _, was := asked.Lets[page]; !was {
			return nil, document.ErrErrandReadMore
		}
		if past := document.ErrandMisses(page, held, readers, asked, lets.to[page]); len(past) > 0 {
			out = append(out, document.ErrandPage{Page: page, Readers: past})
		}
	}
	return out, nil
}

// askReaders has the errand of a write that was refused for its readers
// wait on its owner, who is told of the pages and those readers.
func (s *Store) askReaders(ctx context.Context, org grn.GRN, past []document.ErrandPage) error {
	word := s.under.Word
	e, err := s.Errand(ctx, word.Owner, word.ID)
	if err != nil {
		return err
	}
	return s.plain(ctx, "ask the bot's owner", func(q *queries) error {
		if _, err := lockTask(ctx, q, org, e.Page); err != nil {
			return err
		}
		return askOwner(ctx, q, org, word, document.ErrandQuestion{Kind: document.ErrandAsksReaders, Pages: past})
	})
}

// ReadOnErrand implements document.ErrandStore.
func (s *Store) ReadOnErrand(ctx context.Context, w document.ErrandWord, ids []string, covered func([]string) (map[string]bool, error)) (map[string]bool, error) {
	may, err := s.MayReadOnErrand(ctx, w, ids, covered)
	if err != nil {
		return nil, err
	}
	return may, s.KeepErrandReads(ctx, w, slices.Sorted(maps.Keys(may)))
}

// MayReadOnErrand implements document.ErrandStore.
func (s *Store) MayReadOnErrand(ctx context.Context, w document.ErrandWord, ids []string, covered func([]string) (map[string]bool, error)) (map[string]bool, error) {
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
	held, err := errandPages(ctx, q, e.Org, []pgtype.UUID{task}, pages)
	if err != nil {
		return nil, err
	}
	readers, there := held[e.Page]
	if !there {
		return nil, document.ErrErrandPage
	}
	// A page its owner let it read is read whoever reads the task: what
	// is written after is held to those the owner was told of.
	let, err := q.errandLets(ctx, w.Owner, mustID(w.ID), 0)
	if err != nil {
		return nil, err
	}
	var may []string
	for id, page := range held {
		if !let.opens[id] && page.Beneath && page.Covers(readers) {
			may = append(may, id)
		}
	}
	lets, err := covered(may)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, id := range pages {
		at := uuidString(id)
		if _, there := held[at]; there && (lets[at] || let.opens[at]) && slices.Contains(ids, at) {
			out[at] = true
		}
	}
	return out, nil
}

// KeepErrandReads implements document.ErrandStore.
func (s *Store) KeepErrandReads(ctx context.Context, w document.ErrandWord, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	pages := make([]pgtype.UUID, len(ids))
	for i, id := range ids {
		pages[i] = mustID(id)
	}
	runs, err := s.reads().PutErrandReads(ctx, db.PutErrandReadsParams{OwnerGrn: w.Owner, ID: mustID(w.ID), Run: int32(w.Run), Pages: pages})
	if err != nil {
		return pgxerr.Classify(err, "keep what the bot reads", nil, nil)
	}
	if runs == 0 {
		return document.ErrErrandState
	}
	return nil
}

// ErrandStamp implements document.ErrandStore.
func (s *Store) ErrandStamp(ctx context.Context, org grn.GRN, ids []string) (string, error) {
	pages := make([]pgtype.UUID, 0, len(ids))
	for _, id := range ids {
		page, err := nodeID(id)
		if err != nil {
			return "", err
		}
		pages = append(pages, page)
	}
	return errandStamp(ctx, s.reads(), org, pages)
}

func errandStamp(ctx context.Context, q *queries, org grn.GRN, pages []pgtype.UUID) (string, error) {
	row, err := q.ErrandStamp(ctx, db.ErrandStampParams{OrgGrn: org.String(), Ids: pages})
	if err != nil {
		return "", pgxerr.Classify(err, "read who reads the errand's pages", nil, nil)
	}
	if row.Unsettled {
		return document.ErrandUnsettled, nil
	}
	return row.Stamp, nil
}

// ErrandRead implements document.ErrandStore.
func (s *Store) ErrandRead(ctx context.Context, org grn.GRN, task, bot string) ([]string, error) {
	id, err := nodeID(task)
	if err != nil {
		return nil, document.ErrUnknownNode
	}
	q := s.reads()
	last, err := q.LastErrandConversation(ctx, db.LastErrandConversationParams{NodeID: id, BotGrn: bot})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the conversation", nil, nil)
	}
	read, err := q.ErrandReads(ctx, db.ErrandReadsParams{NodeID: id, OrgGrn: org.String(), BotGrn: bot, Conversation: last})
	if err != nil {
		return nil, pgxerr.Classify(err, "read what the conversation has read", nil, nil)
	}
	return uuidStrings(read), nil
}

// OrgReaders implements document.ErrandStore.
func (s *Store) OrgReaders(ctx context.Context, org grn.GRN, max int) ([]document.ErrandReader, error) {
	rows, err := s.reads().OrgReaders(ctx, db.OrgReadersParams{OrgGrn: org.String(), Max: int32(max)})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the organization's readers", nil, nil)
	}
	out := make([]document.ErrandReader, len(rows))
	for i, r := range rows {
		out[i] = document.ErrandReader{ID: r.Grn, Owner: r.Owner}
	}
	return out, nil
}

// OrgBots implements document.ErrandStore.
func (s *Store) OrgBots(ctx context.Context, org grn.GRN, max int) ([]document.ErrandReader, error) {
	rows, err := s.reads().OrgBots(ctx, db.OrgBotsParams{OrgGrn: org.String(), Max: int32(max)})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the organization's bots", nil, nil)
	}
	out := make([]document.ErrandReader, len(rows))
	for i, r := range rows {
		out[i] = document.ErrandReader{ID: r.Grn, Owner: r.Owner}
	}
	return out, nil
}

// holdTaskErrandWrite is holdErrandWrite in a run of a task's errand.
// The base holds the task and the errand. The page written to is one
// the task links, or under one, that everybody in the task reads, and
// the task counts as something read: a reader of the page who is not in
// it is asked of the owner.
func holdTaskErrandWrite(ctx context.Context, q *queries, org grn.GRN, w document.ErrandWrite, past *[]document.ErrandPage) error {
	run, err := w.Task.Hold(ctx, q.t)
	if err != nil {
		return err
	}
	q.taskRun = &run
	if err := errandsOn(ctx, q, org); err != nil {
		return err
	}
	target, err := nodeID(w.Target)
	if err != nil {
		return document.ErrErrandPage
	}
	of := run.Reading
	read, err := taskReads(ctx, q, of)
	if err != nil {
		return err
	}
	pages := append(slices.Clone(read), target)
	if err := settled(ctx, q, org, pages, w.Asked); err != nil {
		return err
	}
	held, err := errandPages(ctx, q, org, pageIDs(of.Linked), pages)
	if err != nil {
		return err
	}
	to, there := held[w.Target]
	if !there || !to.Beneath || !to.Covers(of.Readers) {
		return document.ErrErrandPage
	}
	let, err := taskLets(ctx, q, of, w.Word.Owner, w.Word.ID)
	if err != nil {
		return err
	}
	misses := map[string][]string{}
	for _, id := range read {
		page := uuidString(id)
		if page == w.Target {
			continue
		}
		if _, was := w.Asked.Lets[page]; !was {
			return document.ErrErrandReadMore
		}
		if m := document.ErrandMisses(page, held, to, w.Asked, let.to[page]); len(m) > 0 {
			misses[page] = m
		}
	}
	// The task's words are the run's too. Its own bot reads them.
	known := map[string]bool{w.Word.Bot: true}
	maps.Copy(known, let.to[uuidString(taskWordsKey(of.Task))])
	// Nor do the bots the organization's policies let read the page, of
	// which the sharing says nothing.
	outside := of.Readers.Misses(to, known)
	for _, bot := range w.Asked.Bots {
		if !of.Readers.Bots[bot] && !known[bot] {
			outside = append(outside, bot)
		}
	}
	// The task's entry is first: a long question keeps it.
	if len(outside) > 0 {
		slices.Sort(outside)
		*past = append(*past, document.ErrandPage{Page: of.Task, Task: true, Readers: slices.Compact(outside)})
	}
	for _, page := range slices.Sorted(maps.Keys(misses)) {
		*past = append(*past, document.ErrandPage{Page: page, Readers: misses[page]})
	}
	if len(*past) > 0 {
		return document.ErrErrandReaders
	}
	return nil
}

// taskErrandAuthors answers, by errand and bot, who wrote in each of
// the errands ids of org's tasks, as the base has it.
func (q *queries) taskErrandAuthors(ctx context.Context, org grn.GRN, ids []string) (map[[2]string]document.ErrandAuthor, error) {
	if q.tasks == nil || len(ids) == 0 {
		return nil, nil
	}
	signed, err := q.tasks.SignedErrands(ctx, q.t, org, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[[2]string]document.ErrandAuthor, len(signed))
	owners := map[string]string{}
	for _, e := range signed {
		name, known := owners[e.Owner]
		if !known {
			owner, err := q.ParticipantName(ctx, e.Owner)
			if err != nil {
				return nil, pgxerr.Classify(err, "read the owner's name", nil, nil)
			}
			name, owners[e.Owner] = owner.Name, owner.Name
		}
		out[[2]string{e.ID, e.Bot}] = document.ErrandAuthor{
			Bot: e.Bot, BotName: e.Named.Name, BotLook: e.Named.Look, Owner: e.Owner, OwnerName: name,
		}
	}
	return out, nil
}

// taskErrandAuthor is the errand of a task that bot wrote a comment on,
// nil where owner is no organization or the errand is no task's.
func (q *queries) taskErrandAuthor(ctx context.Context, owner seal.Owner, bot, errand string) (*document.ErrandAuthor, error) {
	if who, asked := q.signed[[2]string{errand, bot}]; asked {
		return who, nil
	}
	if err := q.signTaskErrands(ctx, owner, [][2]string{{errand, bot}}); err != nil {
		return nil, err
	}
	return q.signed[[2]string{errand, bot}], nil
}

// signTaskErrands keeps who wrote in each of of, an errand and a bot.
func (q *queries) signTaskErrands(ctx context.Context, owner seal.Owner, of [][2]string) error {
	org, err := grn.Parse(owner.GRN)
	if err != nil || owner.Person || len(of) == 0 {
		return err
	}
	ids := make([]string, len(of))
	for i, k := range of {
		ids[i] = k[0]
	}
	slices.Sort(ids)
	signed, err := q.taskErrandAuthors(ctx, org, slices.Compact(ids))
	if err != nil {
		return err
	}
	if q.signed == nil {
		q.signed = map[[2]string]*document.ErrandAuthor{}
	}
	for _, k := range of {
		q.signed[k] = nil
		if who, there := signed[k]; there {
			q.signed[k] = &who
		}
	}
	return nil
}

// signRows asks the base once of the errands the comments rows were
// written on, before each is opened.
func signRows[T any](ctx context.Context, q *queries, owner seal.Owner, rows []T, row func(T) saidRow) error {
	var of [][2]string
	for _, r := range rows {
		if said := row(r); said.ErrandID.Valid {
			of = append(of, [2]string{uuidString(said.ErrandID), said.AuthorGrn})
		}
	}
	return q.signTaskErrands(ctx, owner, of)
}

// creditTaskErrands answers the authors each version of the page pid in
// (after, through] holds by an errand of a task, in the order they
// wrote.
func (q *queries) creditTaskErrands(ctx context.Context, org grn.GRN, pid pgtype.UUID, after, through int32) ([]versionAuthor, error) {
	rows, err := q.TaskErrandChanges(ctx, db.TaskErrandChangesParams{NodeID: pid, AfterVersion: after, Through: through})
	if err != nil {
		return nil, pgxerr.Classify(err, "read who wrote on an errand", nil, nil)
	}
	var ids []string
	for _, r := range rows {
		ids = append(ids, uuidString(r.ErrandID))
	}
	signed, err := q.taskErrandAuthors(ctx, org, ids)
	if err != nil {
		return nil, err
	}
	var out []versionAuthor
	for _, r := range rows {
		if who, there := signed[[2]string{uuidString(r.ErrandID), r.ByGrn}]; there {
			out = append(out, versionAuthor{version: int(r.Version), who: who})
		}
	}
	return out, nil
}

// versionAuthor is who wrote a change that made version.
type versionAuthor struct {
	version int
	who     document.ErrandAuthor
}
