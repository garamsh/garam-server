package postgres

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// commentPlace is a comment, on the page Node or on the copy Copy, never
// both.
type commentPlace struct {
	comment, node, copy pgtype.UUID
}

// tellOfComment tells whom, people and bots, of a comment by writes, in
// the transaction that writes it. Who may read the page is the caller's
// to have asked. Told of the comment before, one is told anew only where
// it now mentions them and did not.
func tellOfComment(ctx context.Context, q *queries, at commentPlace, by string, kind document.NoticeKind, whom []string) error {
	if len(whom) == 0 {
		return nil
	}
	return pgxerr.Classify(q.PutCommentNotices(ctx, db.PutCommentNoticesParams{
		NodeID: at.node, CopyID: at.copy, CommentID: at.comment, ByGrn: by, Kind: string(kind), Whom: whom, ErrandID: q.onErrand(),
	}), "tell of a comment", nil, nil)
}

// takeBackNotices takes back what a comment told whom, everybody where
// whom is nil. A comment deleted takes its notices with its row.
func takeBackNotices(ctx context.Context, q *queries, comment pgtype.UUID, whom []string) error {
	return pgxerr.Classify(q.DeleteCommentNotices(ctx, db.DeleteCommentNoticesParams{
		CommentID: comment, AllTold: whom == nil, Whom: whom,
	}), "take a comment's notices back", nil, nil)
}

// Notices implements document.NoticeStore.
func (s *Store) Notices(ctx context.Context, ask document.NoticeQuery) ([]document.Notice, error) {
	q := s.reads()
	of := ""
	if !ask.Org.IsZero() {
		of = ask.Org.String()
	}
	rows, err := q.ListNotices(ctx, db.ListNoticesParams{
		Who: ask.Who.String(), Unread: ask.Unread, OrgGrn: of, Copies: ask.OwnCopies,
		BeforeID: ask.After.ID, Before: pgtype.Timestamptz{Time: ask.After.At, Valid: true}, Max: int32(ask.Max),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "list notices", nil, nil)
	}
	out := make([]document.Notice, 0, len(rows))
	for _, r := range rows {
		look, err := botlook.FromColumn(r.BotLook)
		if err != nil {
			return nil, err
		}
		n := document.Notice{
			ID: uuidString(r.ID), OrgName: r.OrgName, Share: uuidString(r.ShareID), Comment: uuidString(r.CommentID),
			Thread: uuidString(r.ThreadID),
			By:     r.ByGrn, ByName: r.ByName, ByLook: look, Kind: document.NoticeKind(r.Kind), At: r.At.Time, Read: r.Read,
		}
		if r.NodeID.Valid {
			n.Page = uuidString(r.NodeID)
			if n.Org, err = grn.Parse(r.OrgGrn); err != nil {
				return nil, errorx.Wrap(err, "stored notice", errorx.KindInternal)
			}
			if r.BaseErrand.Valid {
				signed, err := q.taskErrandAuthor(ctx, ofOrg(n.Org), r.ByGrn, uuidString(r.BaseErrand))
				if err != nil {
					return nil, err
				}
				if signed != nil {
					n.ByName, n.ByLook = signed.BotName, signed.BotLook
				}
			}
			n.Title, err = q.nodeTitle(ctx, n.Org, r.NodeID, r.KeyVersion, r.Title, r.TitleSealed)
		} else {
			if r.CopyOwner == ask.Who.String() {
				n.Page, n.Share = r.CopySource, ""
			}
			n.Title, err = q.copyName(ctx, r.CopyOwner, r.CopyID, r.KeyVersion, r.Title, r.TitleSealed)
			// A copy's name is under its owner's key. One that does not
			// open costs that notice its name and the list nothing.
			if err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "a notice is answered without its copy's name",
					slog.String("copy", uuidString(r.CopyID)), slog.String("error", err.Error()))
				n.Title, err = "", nil
			}
		}
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

// ReadNotices implements document.NoticeStore.
func (s *Store) ReadNotices(ctx context.Context, who grn.GRN, read document.NoticesRead) error {
	if err := read.Check(); err != nil {
		return err
	}
	return s.plain(ctx, "mark notices read", func(q *queries) error {
		moved, own, err := q.movedNotices(ctx, who)
		if err != nil {
			return err
		}
		return pgxerr.Classify(q.ReadNotices(ctx, db.ReadNoticesParams{
			Who: who.String(), Ids: append([]string{}, read.IDs...), UpTo: read.UpTo,
			ExceptOrgs: append([]string{}, read.Except...), MovedOrgs: moved, OwnMoved: own,
		}), "mark notices read", nil, nil)
	})
}

// movedNotices answers where the unread notices of who have moved, and
// holds the move of the others off until the transaction ends. An old
// row of one that has takes no change.
func (q *queries) movedNotices(ctx context.Context, who grn.GRN) (orgs []string, own bool, err error) {
	orgs = []string{}
	if q.notices == nil {
		return orgs, false, nil
	}
	unread, err := q.UnreadNoticeOrgs(ctx, who.String())
	if err != nil {
		return nil, false, pgxerr.Classify(err, "mark notices read", nil, nil)
	}
	for _, of := range unread {
		var org grn.GRN
		if of != "" {
			if org, err = grn.Parse(of); err != nil {
				return nil, false, errorx.Wrap(err, "stored organization", errorx.KindInternal)
			}
		}
		moved, err := q.moved(ctx, org)
		switch {
		case err != nil:
			return nil, false, err
		case moved && of == "":
			own = true
		case moved:
			orgs = append(orgs, of)
		}
	}
	return orgs, own, nil
}
