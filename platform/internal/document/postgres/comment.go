package postgres

import (
	"context"
	"errors"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var _ document.CommentStore = (*Store)(nil)

// commented is a page or a copy, held locked while something is said
// about it or what was said is read.
type commented struct {
	q     *queries
	owner seal.Owner
	id    pgtype.UUID
	// org and node are the organization's page, and copy the copy where
	// node is nil.
	org  grn.GRN
	node *document.Node
	copy document.Copy
}

func (c *commented) version() int {
	if c.node != nil {
		return c.node.Version
	}
	return c.copy.Version
}

// about runs fn on what on names, locked, in one transaction.
func (s *Store) about(ctx context.Context, on document.CommentsOn, what string, fn func(c *commented) error) error {
	if on.Node != "" {
		return s.tx(ctx, on.Org, what, func(q *queries) error {
			n, pid, err := shareable(ctx, q, on.Org, on.Node)
			if err != nil {
				return err
			}
			return fn(&commented{q: q, owner: ofOrg(on.Org), id: pid, org: on.Org, node: &n})
		})
	}
	return s.plain(ctx, what, func(q *queries) error {
		row, err := lockCopyOn(ctx, q, on)
		if err != nil {
			return err
		}
		held, err := q.openCopy(ctx, row)
		if err != nil {
			return err
		}
		return fn(&commented{q: q, owner: ofPerson(held.Owner), id: row.ID, copy: held})
	})
}

// lockCopyOn locks a copy as its owner or as a recipient names it. The
// share is read again once the copy is held, which SetCopyShares holds
// too: one taken off meanwhile is no longer a share.
func lockCopyOn(ctx context.Context, q *queries, on document.CommentsOn) (copyRow, error) {
	if on.Share == "" {
		row, err := q.LockCopy(ctx, db.LockCopyParams{OwnerGrn: on.Owner, Source: on.Source})
		return row, pgxerr.Classify(err, "lock the shared page", document.ErrUnknownCopy, nil)
	}
	share, err := shareOf(ctx, q, on.Recipient, on.Share)
	if err != nil {
		return copyRow{}, err
	}
	row, err := q.LockCopyByID(ctx, share.CopyID)
	if err != nil {
		return copyRow{}, pgxerr.Classify(err, "lock the shared page", document.ErrUnknownShare, nil)
	}
	_, err = shareOf(ctx, q, on.Recipient, on.Share)
	return copyRow(row), err
}

// ShareOn implements document.CommentStore.
func (s *Store) ShareOn(ctx context.Context, recipient, share string) (document.CommentsOn, error) {
	row, err := shareOf(ctx, s.reads(), recipient, share)
	if err != nil {
		return document.CommentsOn{}, err
	}
	if !row.NodeID.Valid {
		return document.CommentsOn{Recipient: recipient, Share: share}, nil
	}
	org, err := grn.Parse(row.OrgGrn)
	if err != nil {
		return document.CommentsOn{}, errorx.Wrap(err, "stored page", errorx.KindInternal)
	}
	return document.CommentsOn{Org: org, Node: uuidString(row.NodeID)}, nil
}

// states reads the state of the comments of pages and copies.
func states(ctx context.Context, q *queries, ids ...pgtype.UUID) (map[pgtype.UUID]document.CommentsState, error) {
	rows, err := q.CommentsStates(ctx, ids)
	if err != nil {
		return nil, pgxerr.Classify(err, "read the state of the comments", nil, nil)
	}
	out := make(map[pgtype.UUID]document.CommentsState, len(rows))
	for _, r := range rows {
		out[r.ID] = document.CommentsState{Open: int(r.Open), Revision: r.CommentsRevision}
	}
	return out, nil
}

// CommentsStates implements document.CommentStore.
func (s *Store) CommentsStates(ctx context.Context, _ grn.GRN, ids []string) (map[string]document.CommentsState, error) {
	pages := make([]pgtype.UUID, 0, len(ids))
	for _, id := range ids {
		if pid, err := nodeID(id); err == nil {
			pages = append(pages, pid)
		}
	}
	held, err := states(ctx, s.reads(), pages...)
	if err != nil {
		return nil, err
	}
	out := make(map[string]document.CommentsState, len(held))
	for id, state := range held {
		out[uuidString(id)] = state
	}
	return out, nil
}

// latestComments answers the latest comments on a page or a copy, the
// oldest first.
func latestComments(ctx context.Context, q *queries, owner seal.Owner, on pgtype.UUID) ([]document.Comment, error) {
	rows, err := q.LatestComments(ctx, db.LatestCommentsParams{Page: on, Max: document.PageComments})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the comments", nil, nil)
	}
	if err := signRows(ctx, q, owner, rows, func(r db.LatestCommentsRow) saidRow { return saidRow(r) }); err != nil {
		return nil, err
	}
	out := make([]document.Comment, len(rows))
	for i, r := range rows {
		if out[len(rows)-1-i], _, err = q.openComment(ctx, owner, on, saidRow(r)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// saidOn answers the latest comments on a page or a copy with their state.
func saidOn(ctx context.Context, q *queries, owner seal.Owner, on pgtype.UUID) ([]document.Comment, document.CommentsState, error) {
	comments, err := latestComments(ctx, q, owner, on)
	if err != nil {
		return nil, document.CommentsState{}, err
	}
	held, err := states(ctx, q, on)
	return comments, held[on], err
}

// Comments implements document.CommentStore.
func (s *Store) Comments(ctx context.Context, on document.CommentsOn, query document.CommentQuery) (document.CommentList, error) {
	arg := db.ListThreadsParams{Resolved: query.Resolved, Max: int32(query.Page.Size) + 1}
	if query.Thread != "" {
		id, err := nodeID(query.Thread)
		if err != nil {
			return document.CommentList{}, document.ErrUnknownComment
		}
		arg.Thread = id
	} else if !query.Page.After.IsZero() {
		before, err := strconv.ParseInt(query.Page.After.Key, 10, 64)
		if err != nil || before < 1 {
			return document.CommentList{}, listfilter.ErrToken
		}
		arg.Before = before
	}
	var out document.CommentList
	err := s.about(ctx, on, "read comments", func(c *commented) error {
		arg.Page = c.id
		rows, err := c.q.ListThreads(ctx, arg)
		if err != nil {
			return pgxerr.Classify(err, "read the conversations", nil, nil)
		}
		if arg.Thread.Valid && len(rows) == 0 {
			return document.ErrUnknownComment
		}
		var next *string
		rows, next = listfilter.Cut(rows, query.Page, func(r db.ListThreadsRow) listfilter.Cursor {
			return listfilter.Cursor{Key: strconv.FormatInt(r.LastSeq, 10), ID: uuidString(r.ID)}
		})
		held, err := states(ctx, c.q, c.id)
		if err != nil {
			return err
		}
		out = document.CommentList{Version: c.version(), Revision: held[c.id].Revision, Next: next, Comments: []document.Comment{}}
		if out.Threads, err = s.threads(ctx, c, rows); err != nil {
			return err
		}
		switch {
		case arg.Thread.Valid:
			out.Comments, err = threadComments(ctx, c, arg.Thread)
		case arg.Before == 0:
			out.Comments, err = latestComments(ctx, c.q, c.owner, c.id)
		}
		return err
	})
	return out, err
}

func threadComments(ctx context.Context, c *commented, thread pgtype.UUID) ([]document.Comment, error) {
	rows, err := c.q.ThreadComments(ctx, db.ThreadCommentsParams{ThreadID: thread, Max: cowork.MaxThreadComments})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the conversation", nil, nil)
	}
	if err := signRows(ctx, c.q, c.owner, rows, func(r db.ThreadCommentsRow) saidRow { return saidRow(r) }); err != nil {
		return nil, err
	}
	out := make([]document.Comment, len(rows))
	for i, r := range rows {
		if out[len(rows)-1-i], _, err = c.q.openComment(ctx, c.owner, c.id, saidRow(r)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// threads reads conversations off their rows with where their words
// stand. One found by its words is kept anew, which moves neither the
// page's version nor the revision of its comments.
func (s *Store) threads(ctx context.Context, c *commented, rows []db.ListThreadsRow) ([]document.Thread, error) {
	out := make([]document.Thread, len(rows))
	var places []document.Place
	var of []int
	if err := signRows(ctx, c.q, c.owner, rows, firstOf); err != nil {
		return nil, err
	}
	for i, r := range rows {
		first, place, err := c.q.openComment(ctx, c.owner, c.id, firstOf(r))
		if err != nil {
			return nil, err
		}
		out[i] = document.Thread{First: first, Count: int(r.Count), LastAt: r.LastAt.Time}
		if place != nil {
			places, of = append(places, *place), append(of, i)
		}
	}
	if len(places) == 0 {
		return out, nil
	}
	body, err := s.body(ctx, c)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	now, anew, err := body.Hold(places)
	if err != nil {
		return nil, err
	}
	for k, i := range of {
		out[i].Place = &now[k]
		if place, ok := anew[k]; ok {
			if _, err := c.set(ctx, out[i].First, &place, unedited); err != nil {
				return nil, err
			}
		}
	}
	if len(anew) == 0 {
		return out, nil
	}
	return out, c.resize(ctx)
}

func firstOf(r db.ListThreadsRow) saidRow {
	return saidRow{
		ID: r.ID, ThreadID: r.ThreadID, Seq: r.Seq, AuthorGrn: r.AuthorGrn, Name: r.Name, Bot: r.Bot, Body: r.Body, BodySealed: r.BodySealed,
		Place: r.Place, KeyVersion: r.KeyVersion, CreatedAt: r.CreatedAt, EditedAt: r.EditedAt, Deleted: r.Deleted,
		ResolvedBy: r.ResolvedBy, ResolvedAt: r.ResolvedAt, ResolvedName: r.ResolvedName,
		ForGrn: r.ForGrn, ForName: r.ForName, BotLook: r.BotLook,
	}
}

// body is the body the conversations of c are on, to be closed. A page
// with no Yjs state is given one, as its first writer would.
func (s *Store) body(ctx context.Context, c *commented) (*document.Body, error) {
	if c.node == nil {
		return document.CopyBody(c.copy.Body), nil
	}
	st, err := s.live(ctx, c.q, c.org, *c.node)
	if err != nil {
		return nil, err
	}
	return document.PageBody(s.engine, st)
}

// pin answers the place of a new conversation in the body as it is.
func (s *Store) pin(ctx context.Context, c *commented, d document.PlaceDraft) (*document.Place, error) {
	body, err := s.body(ctx, c)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	var earlier *document.Body
	if d.At != nil && d.Version != 0 && d.Version != c.version() {
		if earlier, err = s.earlier(ctx, c, d.Version); err != nil {
			return nil, err
		}
		if earlier == nil {
			d.At = nil
		} else {
			defer earlier.Close()
		}
	}
	place, err := body.Pin(d, earlier)
	if err != nil {
		return nil, err
	}
	return &place, nil
}

// earlier is the page at an earlier version, nil where it is not to be
// had: a copy keeps no history, and a page keeps its own for a time. An
// offset in it then says nothing.
func (s *Store) earlier(ctx context.Context, c *commented, version int) (*document.Body, error) {
	if c.node == nil || version > c.version() {
		return nil, nil
	}
	st, err := s.liveAt(ctx, c.q, c.org, c.id, version)
	if errors.Is(err, document.ErrHistory) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return document.PageBody(s.engine, st)
}

// room refuses what would take the owner of c past its limit.
func (c *commented) room(ctx context.Context, grow int64) error {
	if c.node != nil {
		return fits(ctx, c.q, c.org, grow)
	}
	return fitsPersonal(ctx, c.q, c.copy.Owner, grow)
}

// resize counts a copy's bytes again; a page's are counted by triggers.
func (c *commented) resize(ctx context.Context) error {
	if c.node != nil {
		return nil
	}
	_, err := c.q.RefreshCopySize(ctx, c.id)
	return pgxerr.Classify(err, "count shared page size", nil, nil)
}

// moved says that what is said about c changed.
func (c *commented) moved(ctx context.Context) error {
	if err := c.resize(ctx); err != nil {
		return err
	}
	if c.node != nil {
		return pgxerr.Classify(c.q.MoveNodeComments(ctx, c.id), "count the comments' changes", nil, nil)
	}
	return pgxerr.Classify(c.q.MoveCopyComments(ctx, c.id), "count the comments' changes", nil, nil)
}

// lock reads and locks the comment id of c with its place, and answers
// the bytes its row keeps.
func (c *commented) lock(ctx context.Context, id string) (document.Comment, *document.Place, int64, error) {
	cid, err := nodeID(id)
	if err != nil {
		return document.Comment{}, nil, 0, document.ErrUnknownComment
	}
	row, err := c.q.LockComment(ctx, db.LockCommentParams{ID: cid, Page: c.id})
	if err != nil {
		return document.Comment{}, nil, 0, pgxerr.Classify(err, "read the comment", document.ErrUnknownComment, nil)
	}
	said, place, err := c.q.openComment(ctx, c.owner, c.id, row)
	return said, place, int64(len(row.Body) + len(row.BodySealed) + len(row.Place)), err
}

// thread locks the conversation a comment replies in.
func (c *commented) thread(ctx context.Context, id string) (document.Comment, error) {
	first, _, _, err := c.lock(ctx, id)
	switch {
	case err != nil:
		return document.Comment{}, err
	case first.Thread != first.ID:
		return document.Comment{}, document.ErrUnknownComment
	case first.Resolved != nil:
		return document.Comment{}, document.ErrThreadResolved
	}
	n, err := c.q.ThreadSize(ctx, mustID(first.ID))
	if err != nil {
		return document.Comment{}, pgxerr.Classify(err, "count the comments", nil, nil)
	}
	if n >= cowork.MaxThreadComments {
		return document.Comment{}, document.ErrThreads
	}
	return first, nil
}

// opens refuses one open conversation more than a page holds.
func (c *commented) opens(ctx context.Context) error {
	held, err := states(ctx, c.q, c.id)
	if err != nil {
		return err
	}
	if held[c.id].Open >= cowork.MaxThreads {
		return document.ErrThreads
	}
	return nil
}

// unedited is what set is told of a change that is not the writer's.
const unedited = -1

// set writes what the row of said keeps sealed, its words and its place
// under one key. was is how much the row kept before its writer changed
// it, or unedited.
func (c *commented) set(ctx context.Context, said document.Comment, place *document.Place, was int64) (document.Comment, error) {
	edited := was != unedited
	id := mustID(said.ID)
	sealed, err := c.q.sealComment(ctx, c.owner, c.id, id, said.Body, place)
	if err != nil {
		return document.Comment{}, err
	}
	if edited {
		if err := c.room(ctx, sealed.size()-was); err != nil {
			return document.Comment{}, err
		}
	}
	row, err := c.q.SetComment(ctx, db.SetCommentParams{
		ID: id, KeyVersion: sealed.version, BodySealed: sealed.body, Place: sealed.place, Edited: edited, Deleted: said.Deleted,
	})
	if err != nil {
		return document.Comment{}, pgxerr.Classify(err, "change the comment", document.ErrUnknownComment, nil)
	}
	said.Outside = row.Outside
	if edited {
		said.EditedAt = &row.EditedAt.Time
	}
	return said, nil
}

// Comment implements document.CommentStore.
func (s *Store) Comment(ctx context.Context, on document.CommentsOn, author string, d document.CommentDraft, t document.CommentTelling) (document.Comment, error) {
	if err := d.Valid(); err != nil {
		return document.Comment{}, err
	}
	var out document.Comment
	err := s.about(ctx, on, "comment", func(c *commented) error {
		id := newID()
		thread := id
		if d.Thread != "" {
			first, err := c.thread(ctx, d.Thread)
			if err != nil {
				return err
			}
			thread = mustID(first.ID)
		} else if err := c.opens(ctx); err != nil {
			return err
		}
		telling := telling{id: id, thread: thread, author: author, after: d.Body}
		told, err := c.tells(ctx, t, telling)
		if err != nil {
			return err
		}
		var place *document.Place
		if d.Place != nil {
			if place, err = s.pin(ctx, c, *d.Place); err != nil {
				return err
			}
		}
		sealed, err := c.q.sealComment(ctx, c.owner, c.id, id, d.Body, place)
		if err != nil {
			return err
		}
		if err := c.room(ctx, sealed.size()); err != nil {
			return err
		}
		arg := db.InsertCommentParams{ID: id, ThreadID: thread, AuthorGrn: author, KeyVersion: sealed.version, BodySealed: sealed.body, Place: sealed.place, ErrandID: c.q.onErrand()}
		if c.node != nil {
			arg.NodeID = c.id
		} else {
			arg.CopyID = c.id
		}
		row, err := c.q.InsertComment(ctx, arg)
		if err != nil {
			return pgxerr.Classify(err, "comment", nil, nil)
		}
		if err := c.tell(ctx, telling, told); err != nil {
			return err
		}
		if err := c.moved(ctx); err != nil {
			return err
		}
		who, err := c.q.ParticipantName(ctx, author)
		if err != nil {
			return pgxerr.Classify(err, "read the author's name", nil, nil)
		}
		var on *document.ErrandAuthor
		if s.under != nil {
			if on, err = errandWriter(ctx, c.q, s.under.Word); err != nil {
				return err
			}
			who.Name, who.Bot = on.BotName, true
		}
		out = document.Comment{
			ID: uuidString(id), Thread: uuidString(thread), Author: author, Name: who.Name, Bot: who.Bot, On: on, Body: d.Body, At: row.CreatedAt.Time,
			Unreached: told.unreached, Outside: row.Outside,
		}
		return nil
	})
	return out, err
}

// ChangeComment implements document.CommentStore.
func (s *Store) ChangeComment(ctx context.Context, on document.CommentsOn, who, id string, change document.CommentChange, t document.CommentTelling) (document.Comment, error) {
	if err := change.Valid(); err != nil {
		return document.Comment{}, err
	}
	var out document.Comment
	err := s.about(ctx, on, "change comment", func(c *commented) error {
		said, place, size, err := c.lock(ctx, id)
		if err != nil {
			return err
		}
		if change.Resolved != nil {
			out, err = c.resolve(ctx, said, who, *change.Resolved)
			return err
		}
		if said.Author != who || said.Deleted {
			return document.ErrCommentAuthor
		}
		if said.Body == *change.Body {
			out = said
			return nil
		}
		telling := telling{
			id: mustID(said.ID), thread: mustID(said.Thread), author: who, before: said.Body, after: *change.Body, changes: true,
		}
		told, err := c.tells(ctx, t, telling)
		if err != nil {
			return err
		}
		said.Body = *change.Body
		if out, err = c.set(ctx, said, place, size); err != nil {
			return err
		}
		if err := c.tell(ctx, telling, told); err != nil {
			return err
		}
		out.Unreached = told.unreached
		return c.moved(ctx)
	})
	return out, err
}

// resolve resolves or reopens the conversation first began. One that is
// so already stays as it is, by whoever made it so.
func (c *commented) resolve(ctx context.Context, first document.Comment, who string, on bool) (document.Comment, error) {
	if first.Thread != first.ID {
		return document.Comment{}, document.ErrNotThread
	}
	if on == (first.Resolved != nil) {
		return first, nil
	}
	by := pgtype.Text{String: who, Valid: on}
	if !on {
		if err := c.opens(ctx); err != nil {
			return document.Comment{}, err
		}
	}
	at, err := c.q.ResolveThread(ctx, db.ResolveThreadParams{ID: mustID(first.ID), By: by})
	if err != nil {
		return document.Comment{}, pgxerr.Classify(err, "resolve the conversation", document.ErrUnknownComment, nil)
	}
	first.Resolved = nil
	if on {
		name, err := c.q.ParticipantName(ctx, who)
		if err != nil {
			return document.Comment{}, pgxerr.Classify(err, "read who resolved it", nil, nil)
		}
		first.Resolved = &document.Resolution{By: who, Name: name.Name, At: at.Time}
	}
	return first, c.moved(ctx)
}

// DeleteComment implements document.CommentStore.
func (s *Store) DeleteComment(ctx context.Context, on document.CommentsOn, who, id string, manages bool) error {
	return s.about(ctx, on, "delete comment", func(c *commented) error {
		said, place, _, err := c.lock(ctx, id)
		if err != nil {
			return err
		}
		if said.Deleted {
			return document.ErrUnknownComment
		}
		if said.Author != who && !manages {
			return document.ErrCommentAuthor
		}
		n, err := c.q.ThreadSize(ctx, mustID(said.Thread))
		if err != nil {
			return pgxerr.Classify(err, "count the comments", nil, nil)
		}
		gone := said.ID
		also := []pgtype.UUID{}
		switch {
		case said.ID == said.Thread && n > 1:
			said.Body, said.Deleted = "", true
			if _, err := c.set(ctx, said, place, unedited); err != nil {
				return err
			}
			if err := c.takeBack(ctx, mustID(said.ID)); err != nil {
				return err
			}
			return c.moved(ctx)
		case said.ID != said.Thread && n == 2:
			first, _, _, err := c.lock(ctx, said.Thread)
			if err != nil {
				return err
			}
			if first.Deleted {
				// The last thing said is deleted, which ends the
				// conversation: its reply goes with its first comment.
				gone = first.ID
				also = append(also, mustID(first.ID))
			}
		}
		if err := c.takeBack(ctx, append(also, mustID(said.ID))...); err != nil {
			return err
		}
		if err := c.q.DeleteComment(ctx, mustID(gone)); err != nil {
			return pgxerr.Classify(err, "delete the comment", nil, nil)
		}
		return c.moved(ctx)
	})
}

// carryPlaces takes the places on the copy id of owner from the body it
// had to the one it has now.
func carryPlaces(ctx context.Context, q *queries, owner string, id pgtype.UUID, from, to string) error {
	if from == to {
		return nil
	}
	rows, err := q.PlacedComments(ctx, id)
	if err != nil {
		return pgxerr.Classify(err, "read the conversations", nil, nil)
	}
	if len(rows) == 0 {
		return nil
	}
	c := &commented{q: q, owner: ofPerson(owner), id: id}
	runs := document.KeptRuns(from, to)
	for _, r := range rows {
		said, place, err := q.openComment(ctx, c.owner, id, saidRow(r))
		if err != nil {
			return err
		}
		next := document.CarryPlace(*place, runs)
		if place.Span == nil || *next.Span == *place.Span {
			continue
		}
		if _, err := c.set(ctx, said, &next, unedited); err != nil {
			return err
		}
	}
	return nil
}

// readers answers who of whom may read c: on a page what the policy
// service answered before, an UnaskedReadersError where it was not asked about
// one, and on a copy its owner and its recipients.
func (c *commented) readers(ctx context.Context, t document.CommentTelling, whom []string) (map[string]bool, error) {
	if len(whom) == 0 {
		return nil, nil
	}
	if c.node == nil {
		rows, err := c.q.CopyReaders(ctx, c.id)
		if err != nil {
			return nil, pgxerr.Classify(err, "read who the page is shared with", nil, nil)
		}
		out := make(map[string]bool, len(rows))
		for _, who := range rows {
			out[who] = true
		}
		return out, nil
	}
	var unasked []string
	for _, who := range whom {
		if _, ok := t.Readers[who]; !ok {
			unasked = append(unasked, who)
		}
	}
	if len(unasked) > 0 {
		return nil, &document.UnaskedReadersError{Who: unasked}
	}
	return t.Readers, nil
}

func without(all []string, drop ...string) []string {
	return slices.DeleteFunc(slices.Clone(all), func(s string) bool { return slices.Contains(drop, s) })
}
