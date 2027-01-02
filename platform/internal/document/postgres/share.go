package postgres

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	policyfeedpg "github.com/garamsh/garam-server/platform/internal/policyfeed/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var _ document.ShareStore = (*Store)(nil)

// recipientsMax is the most people and bots a share offers to add.
const recipientsMax = 500

// plain runs fn in one transaction that names no organization, and may
// run it more than once: see again and transact.
func (s *Store) plain(ctx context.Context, what string, fn func(q *queries) error) error {
	return again(func() error {
		return s.transact(ctx, what, func(t pgx.Tx, q *queries) error {
			if err := fn(q); err != nil {
				return err
			}
			return policyfeedpg.Record(ctx, t)
		})
	})
}

// shareable locks an organization's page that is shared, published or
// exported.
func shareable(ctx context.Context, q *queries, org grn.GRN, id string) (document.Node, pgtype.UUID, error) {
	n, err := lock(ctx, q, org, id, "")
	if err != nil {
		return document.Node{}, pgtype.UUID{}, err
	}
	pid, _ := nodeID(n.ID)
	memory, err := underMemory(ctx, q, org, pid)
	if err != nil {
		return document.Node{}, pgtype.UUID{}, err
	}
	if err := document.Shareable(n.Kind, n.TrashedAt != nil, memory); err != nil {
		return document.Node{}, pgtype.UUID{}, err
	}
	return n, pid, nil
}

type shareRow struct {
	ID           pgtype.UUID
	RecipientGrn string
	Name         string
	Bot          bool
	Role         string
	SharedBy     string
	SharedAt     pgtype.Timestamptz
	PageOnly     bool
	FromAuthor   bool
}

func sharesFrom(rows []shareRow) []document.Share {
	out := make([]document.Share, 0, len(rows))
	for _, r := range rows {
		out = append(out, document.Share{
			ID: uuidString(r.ID), Recipient: r.RecipientGrn, Name: r.Name, Bot: r.Bot,
			Role: document.ShareRole(r.Role), PageOnly: r.PageOnly, By: r.SharedBy, At: r.SharedAt.Time,
		})
	}
	return out
}

func nodeShares(ctx context.Context, q *queries, pid pgtype.UUID) ([]document.Share, error) {
	rows, err := q.ListNodeShares(ctx, pid)
	if err != nil {
		return nil, pgxerr.Classify(err, "read who the page is shared with", nil, nil)
	}
	conv := make([]shareRow, len(rows))
	for i, r := range rows {
		conv[i] = shareRow(r)
	}
	return sharesFrom(conv), nil
}

func copyShares(ctx context.Context, q *queries, id pgtype.UUID) ([]document.Share, error) {
	rows, err := q.ListCopyShares(ctx, id)
	if err != nil {
		return nil, pgxerr.Classify(err, "read who the page is shared with", nil, nil)
	}
	conv := make([]shareRow, len(rows))
	for i, r := range rows {
		conv[i] = shareRow{
			ID: r.ID, RecipientGrn: r.RecipientGrn, Name: r.Name, Bot: r.Bot, Role: r.Role,
			SharedBy: r.SharedBy, SharedAt: r.SharedAt, PageOnly: r.PageOnly,
		}
	}
	return sharesFrom(conv), nil
}

// readSharing reads who the page pid is shared with, its publication
// and who it may be shared with.
func readSharing(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID) (document.Sharing, error) {
	shares, err := nodeShares(ctx, q, pid)
	if err != nil {
		return document.Sharing{}, err
	}
	out := document.Sharing{Shares: shares, Recipients: []document.Recipient{}}
	listed, err := q.NodeListedOnly(ctx, db.NodeListedOnlyParams{ID: pid, OrgGrn: org.String()})
	if err != nil {
		return document.Sharing{}, pgxerr.Classify(err, "read whether the page is listed only", nil, nil)
	}
	out.ListedOnly = listed
	if out.ListedAbove, err = decidingList(ctx, q, org, pid); err != nil {
		return document.Sharing{}, err
	}
	if out.ListedAbove == uuidString(pid) {
		out.ListedAbove = ""
	}
	pub, err := q.GetPublication(ctx, pid)
	switch {
	case err == nil:
		out.Publication = &document.Publication{Token: pub.Token, By: pub.PublishedBy, At: pub.PublishedAt.Time}
	case !errors.Is(err, pgx.ErrNoRows):
		return document.Sharing{}, pgxerr.Classify(err, "read the publication", nil, nil)
	}
	joinable, err := q.ShareRecipients(ctx, db.ShareRecipientsParams{OrgGrn: org.String(), Max: recipientsMax})
	if err != nil {
		return document.Sharing{}, pgxerr.Classify(err, "read who the page may be shared with", nil, nil)
	}
	slug := org.Identifier
	for _, j := range joinable {
		out.Recipients = append(out.Recipients, document.Recipient{ID: j.ID, Name: j.Name, Bot: j.Bot, Org: slug})
	}
	return out, nil
}

// Sharing implements document.ShareStore.
func (s *Store) Sharing(ctx context.Context, org grn.GRN, id string) (document.Sharing, error) {
	var out document.Sharing
	err := s.tx(ctx, org, "read sharing", func(q *queries) error {
		_, pid, err := shareable(ctx, q, org, id)
		if err != nil {
			return err
		}
		out, err = readSharing(ctx, q, org, pid)
		return err
	})
	return out, err
}

func recipientIDs(shares []document.ShareDraft) []string {
	ids := make([]string, 0, len(shares))
	for _, d := range shares {
		ids = append(ids, d.Recipient)
	}
	return ids
}

// uniq is ids sorted, each once.
func uniq(ids []string) []string {
	slices.Sort(ids)
	return slices.Compact(ids)
}

// SetShares implements document.ShareStore. It is made as SetScope
// makes it: a page shared only to those listed has a list of its own, one
// with shares alone is open to everyone with them, and one with neither
// follows the page above. Who narrows a page is on its list with manage.
func (s *Store) SetShares(ctx context.Context, org grn.GRN, by, id string, given []document.ShareDraft, listedOnly *bool, right document.ScopeRight) (document.Sharing, error) {
	var out document.Sharing
	err := s.scoped(ctx, org, "share page", id, func(q *queries, pid pgtype.UUID) error {
		held, err := nodeShares(ctx, q, pid)
		if err != nil {
			return err
		}
		shares, err := document.PageShareDrafts(given, held)
		if err != nil {
			return err
		}
		was, err := q.NodeListedOnly(ctx, db.NodeListedOnlyParams{ID: pid, OrgGrn: org.String()})
		if err != nil {
			return pgxerr.Classify(err, "read whether the page is listed only", nil, nil)
		}
		listed := was
		if listedOnly != nil {
			listed = *listedOnly
		}
		if listed && !was && !slices.ContainsFunc(shares, func(d document.ShareDraft) bool { return d.Recipient == by && !d.PageOnly }) {
			shares = append(shares, document.ShareDraft{Recipient: by, Role: document.RoleManage})
		}
		if len(shares) > document.MaxShares {
			return document.ErrShares
		}
		w := document.ScopeWrite{}
		var alone []string
		for _, d := range shares {
			if !d.PageOnly {
				w.Scope.Shares = append(w.Scope.Shares, document.ScopeShare{Recipient: d.Recipient, Role: d.Role})
				continue
			}
			alone = append(alone, d.Recipient)
			if !slices.ContainsFunc(held, func(h document.Share) bool { return h.PageOnly && h.Recipient == d.Recipient }) {
				return document.ErrShareAlone
			}
			if err := q.SetPageShare(ctx, db.SetPageShareParams{Role: string(d.Role), NodeID: pid, RecipientGrn: d.Recipient}); err != nil {
				return pgxerr.Classify(err, "share page", nil, nil)
			}
		}
		switch {
		case listed:
			w.Scope.Kind = document.ScopeListed
		case len(w.Scope.Shares) > 0:
			w.Scope.Kind = document.ScopeEveryone
		}
		if err := q.KeepPageShares(ctx, db.KeepPageSharesParams{NodeID: pid, Keep: append([]string{}, alone...)}); err != nil {
			return pgxerr.Classify(err, "share page", nil, nil)
		}
		kept := slices.DeleteFunc(slices.Clone(held), func(h document.Share) bool { return h.PageOnly && !slices.Contains(alone, h.Recipient) })
		if err := setScope(ctx, q, org, by, pid, w, right, kept); err != nil {
			return err
		}
		out, err = readSharing(ctx, q, org, pid)
		return err
	})
	return out, err
}

// tellShared tells each person and bot newly named in a list that the
// page was shared with them, and takes that back from each the list
// names no more. A team's share tells nobody, and a role that changed is
// nothing new (ADR-0495).
func tellShared(ctx context.Context, q *queries, org grn.GRN, id pgtype.UUID, by string, was []document.Share, now []document.ShareDraft) error {
	moved, err := q.moved(ctx, org)
	if err != nil || !moved {
		return err
	}
	old := make([]string, len(was))
	for i, s := range was {
		old[i] = s.Recipient
	}
	next := recipientIDs(now)
	link := eventLink(org, id)
	if err := addEvents(ctx, q, org, orgservice.Shared, link, "", by, without(next, old...)); err != nil {
		return err
	}
	return addEvents(ctx, q, org, orgservice.Gone, link, "", by, uniq(without(old, next...)))
}

// ListedUnder implements document.ShareStore.
func (s *Store) ListedUnder(ctx context.Context, org grn.GRN, id string) ([]string, error) {
	pid, err := nodeID(id)
	if err != nil {
		return nil, document.ErrUnknownNode
	}
	rows, err := s.reads().ListedWithin(ctx, db.ListedWithinParams{OrgGrn: org.String(), ID: pid})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the restrictions under the page", nil, nil)
	}
	return uuidStrings(rows), nil
}

func uuidStrings(ids []pgtype.UUID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, uuidString(id))
	}
	return out
}

// Own implements document.ShareStore.
func (s *Store) Own(ctx context.Context, org grn.GRN, caller string, ids []string) (map[string]document.Own, error) {
	out := map[string]document.Own{}
	uuids := make([]pgtype.UUID, 0, len(ids))
	for _, id := range ids {
		if pid, err := nodeID(id); err == nil {
			uuids = append(uuids, pid)
		}
	}
	if len(uuids) == 0 {
		return out, nil
	}
	rows, err := s.reads().OwnNodes(ctx, db.OwnNodesParams{Caller: caller, OrgGrn: org.String(), Ids: uuids})
	if err != nil {
		return nil, pgxerr.Classify(err, "read which pages hold access of their own", nil, nil)
	}
	for _, r := range rows {
		out[uuidString(r.ID)] = document.Own{Access: true, Shared: r.Shared}
	}
	return out, nil
}

// ManagerCandidates implements document.ShareStore.
func (s *Store) ManagerCandidates(ctx context.Context, org grn.GRN, id string, most int) ([]grn.GRN, error) {
	pid, err := nodeID(id)
	if err != nil {
		return nil, err
	}
	rows, err := s.reads().ManagerCandidates(ctx, db.ManagerCandidatesParams{OrgGrn: org.String(), ID: pid, Most: int32(most)})
	if err != nil {
		return nil, pgxerr.Classify(err, "read who may manage the page", nil, nil)
	}
	out := make([]grn.GRN, 0, len(rows))
	for _, r := range rows {
		g, err := grn.Parse(r)
		if err != nil {
			return nil, errorx.Wrap(err, "a member's GRN", errorx.KindInternal)
		}
		out = append(out, g)
	}
	return out, nil
}

// Publish implements document.ShareStore.
func (s *Store) Publish(ctx context.Context, org grn.GRN, by, id string, overOrg bool) (document.Publication, error) {
	token, err := document.NewToken()
	if err != nil {
		return document.Publication{}, err
	}
	var out document.Publication
	err = s.tx(ctx, org, "publish page", func(q *queries) error {
		if err := q.LockMoves(ctx, org.String()); err != nil {
			return pgxerr.Classify(err, "lock moves", nil, nil)
		}
		_, pid, err := shareable(ctx, q, org, id)
		if err != nil {
			return err
		}
		restricted, err := mayPublish(ctx, q, org, by, pid, overOrg)
		if err != nil {
			return err
		}
		if err := q.InsertPublication(ctx, db.InsertPublicationParams{
			NodeID: pid, OrgGrn: org.String(), Token: token, PublishedBy: by, Restricted: restricted,
		}); err != nil {
			return pgxerr.Classify(err, "publish page", nil, nil)
		}
		pub, err := q.GetPublication(ctx, pid)
		if err != nil {
			return pgxerr.Classify(err, "read the publication", nil, nil)
		}
		out = document.Publication{Token: pub.Token, By: pub.PublishedBy, At: pub.PublishedAt.Time}
		return nil
	})
	return out, err
}

// mayPublish refuses a public link by somebody whose management of the
// page came of having written it, and where a narrowed page above is not
// theirs to open. It answers the list the link holds under. overOrg is
// whether by manages every page of the organization, which a list takes
// from them as it does from anybody (ADR-0507 decision 24).
func mayPublish(ctx context.Context, q *queries, org grn.GRN, by string, pid pgtype.UUID, overOrg bool) ([]pgtype.UUID, error) {
	chain, err := scopeChain(ctx, q, org, pid)
	if err != nil {
		return nil, err
	}
	people, err := directory(ctx, q, org)
	if err != nil {
		return nil, err
	}
	held := document.Deciding(document.Scope{}, chain)
	if !held.Manages(by, people, true) && (held.Kind == document.ScopeListed || !overOrg) {
		return nil, document.ErrLinkManager
	}
	if len(document.Gate(by, []string{document.ReaderAnyone}, chain, people)) > 0 {
		return nil, document.ErrFolderHolds
	}
	restricted := []pgtype.UUID{}
	list, err := decidingList(ctx, q, org, pid)
	if list != "" {
		restricted = append(restricted, mustID(list))
	}
	return restricted, err
}

// Unpublish implements document.ShareStore.
func (s *Store) Unpublish(ctx context.Context, org grn.GRN, id string) error {
	return s.tx(ctx, org, "unpublish page", func(q *queries) error {
		n, err := lock(ctx, q, org, id, "")
		if err != nil {
			return err
		}
		pid, _ := nodeID(n.ID)
		return pgxerr.Classify(q.DeletePublication(ctx, db.DeletePublicationParams{NodeID: pid, OrgGrn: org.String()}),
			"unpublish page", nil, nil)
	})
}

// Published implements document.ShareStore. A page that went to the
// trash or the memory, or stopped being a page, answers as unpublished,
// and so does one under a restriction its manager did not publish it
// under.
func (s *Store) Published(ctx context.Context, token string) (document.PublishedPage, error) {
	q := s.reads()
	row, err := q.GetPublished(ctx, token)
	if err != nil {
		return document.PublishedPage{}, pgxerr.Classify(err, "read the published page", document.ErrUnpublished, nil)
	}
	org, err := grn.Parse(row.OrgGrn)
	if err != nil {
		return document.PublishedPage{}, pgxerr.Classify(err, "read the published page", nil, nil)
	}
	memory, err := underMemory(ctx, q, org, row.PageID)
	if err != nil {
		return document.PublishedPage{}, err
	}
	if document.Shareable(document.NodeKind(row.Kind), row.Trashed, memory) != nil {
		return document.PublishedPage{}, document.ErrUnpublished
	}
	list, err := decidingList(ctx, q, org, row.PageID)
	if err != nil {
		return document.PublishedPage{}, err
	}
	if list != "" && !slices.Contains(row.Restricted, mustID(list)) {
		return document.PublishedPage{}, document.ErrUnpublished
	}
	name, body, err := q.nodeText(ctx, org, row.PageID, row.KeyVersion, row.Title, row.TitleSealed, row.Body, row.BodySealed)
	if err != nil {
		return document.PublishedPage{}, err
	}
	return document.PublishedPage{Org: org, Name: name, Body: body, OrgName: row.OrgName, ChangedAt: row.ChangedAt.Time}, nil
}

// copyRow is a copy as every query of one answers it.
type copyRow = db.LockCopyRow

// readCopy reads a copy with who it is shared with and its comments.
func readCopy(ctx context.Context, q *queries, r copyRow) (document.Copy, error) {
	c, err := q.openCopy(ctx, r)
	if err != nil {
		return document.Copy{}, err
	}
	if c.Shares, err = copyShares(ctx, q, r.ID); err != nil {
		return document.Copy{}, err
	}
	c.Comments, c.Said, err = saidOn(ctx, q, ofPerson(r.OwnerGrn), r.ID)
	return c, err
}

// fitsPersonal refuses a write that would take the owner's copies past
// their limit: grow is what the write adds.
func fitsPersonal(ctx context.Context, q *queries, owner string, grow int64) error {
	if grow <= 0 {
		return nil
	}
	used, err := q.CopiesUsage(ctx, owner)
	if err != nil {
		return pgxerr.Classify(err, "read the shared pages' usage", nil, nil)
	}
	if used+grow > document.PersonalLimitBytes {
		return document.ErrPersonalFull
	}
	return nil
}

// Copies implements document.ShareStore.
func (s *Store) Copies(ctx context.Context, owner string) ([]document.Copy, int64, error) {
	q := s.reads()
	rows, err := q.ListCopies(ctx, owner)
	if err != nil {
		return nil, 0, pgxerr.Classify(err, "list shared pages", nil, nil)
	}
	out := make([]document.Copy, 0, len(rows))
	var used int64
	ids := make([]pgtype.UUID, len(rows))
	for i, r := range rows {
		c, err := q.openCopy(ctx, copyRow(r))
		if err != nil {
			return nil, 0, err
		}
		out = append(out, c)
		used += r.Size
		ids[i] = r.ID
	}
	held, err := states(ctx, q, ids...)
	if err != nil {
		return nil, 0, err
	}
	for i := range out {
		out[i].Said = held[ids[i]]
	}
	slices.SortStableFunc(out, func(a, b document.Copy) int { return strings.Compare(a.Name, b.Name) })
	return out, used, nil
}

// Copy implements document.ShareStore.
func (s *Store) Copy(ctx context.Context, owner, source string) (document.Copy, error) {
	var out document.Copy
	err := s.plain(ctx, "read shared page", func(q *queries) error {
		r, err := q.GetCopy(ctx, db.GetCopyParams{OwnerGrn: owner, Source: source})
		if err != nil {
			return pgxerr.Classify(err, "read shared page", document.ErrUnknownCopy, nil)
		}
		out, err = readCopy(ctx, q, copyRow(r))
		return err
	})
	return out, err
}

// PutCopy implements document.ShareStore. A write over a version that
// is not the copy's latest is refused: the PC merges what readers wrote
// into its own page and sends the result over what it read.
func (s *Store) PutCopy(ctx context.Context, owner, source string, w document.CopyWrite) (document.Copy, error) {
	source, err := document.CopySource(source)
	if err != nil {
		return document.Copy{}, err
	}
	if w, err = w.Valid(); err != nil {
		return document.Copy{}, err
	}
	var out document.Copy
	err = s.plain(ctx, "keep shared page", func(q *queries) error {
		cur, err := q.LockCopy(ctx, db.LockCopyParams{OwnerGrn: owner, Source: source})
		var id pgtype.UUID
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			if w.Version != 0 {
				return document.ErrUnknownCopy
			}
			if err := fitsPersonal(ctx, q, owner, int64(len(w.Name)+len(w.Body)+2*seal.Overhead)); err != nil {
				return err
			}
			if id, err = q.insertCopy(ctx, owner, source, w.Name, w.Body); err != nil {
				return err
			}
		case err != nil:
			return pgxerr.Classify(err, "keep shared page", nil, nil)
		default:
			if w.Version != int(cur.Version) {
				return document.ErrCopyVersion
			}
			was, err := q.openCopy(ctx, cur)
			if err != nil {
				return err
			}
			if w.Name == was.Name && w.Body == was.Body {
				return document.ErrNoChange
			}
			grow := int64(len(w.Name)+len(w.Body)) - int64(len(was.Name)+len(was.Body))
			if err := fitsPersonal(ctx, q, owner, grow); err != nil {
				return err
			}
			id = cur.ID
			if err := q.updateCopy(ctx, owner, id, w.Name, w.Body, owner, true); err != nil {
				return err
			}
			if err := carryPlaces(ctx, q, owner, id, was.Body, w.Body); err != nil {
				return err
			}
		}
		if _, err := q.RefreshCopySize(ctx, id); err != nil {
			return pgxerr.Classify(err, "count shared page size", nil, nil)
		}
		r, err := q.GetCopy(ctx, db.GetCopyParams{OwnerGrn: owner, Source: source})
		if err != nil {
			return pgxerr.Classify(err, "read shared page", nil, nil)
		}
		out, err = readCopy(ctx, q, copyRow(r))
		return err
	})
	return out, err
}

// DeleteCopy implements document.ShareStore. The copy is held while its
// comments' revision is compared, as whoever says something there holds
// it too.
func (s *Store) DeleteCopy(ctx context.Context, owner, source string, kept *int64) error {
	return s.plain(ctx, "stop sharing", func(q *queries) error {
		cur, err := q.LockCopy(ctx, db.LockCopyParams{OwnerGrn: owner, Source: source})
		if err != nil {
			return pgxerr.Classify(err, "stop sharing", document.ErrUnknownCopy, nil)
		}
		if kept != nil {
			held, err := states(ctx, q, cur.ID)
			if err != nil {
				return err
			}
			if held[cur.ID].Revision != *kept {
				return document.ErrCopyComments
			}
		}
		if _, err = q.DeleteCopy(ctx, db.DeleteCopyParams{OwnerGrn: owner, Source: source}); err != nil {
			return pgxerr.Classify(err, "stop sharing", nil, nil)
		}
		return tellUnshared(ctx, q, cur.ID)
	})
}

// tellUnshared drops what waits to be told of a copy that is gone, and
// takes every row of it back from whoever holds one.
func tellUnshared(ctx context.Context, q *queries, id pgtype.UUID) error {
	moved, err := q.moved(ctx, grn.GRN{})
	if err != nil || !moved {
		return err
	}
	link := eventLink(grn.GRN{}, id)
	if err := q.DropLinkEvents(ctx, link); err != nil {
		return pgxerr.Classify(err, "drop a copy's events", nil, nil)
	}
	return addGone(ctx, q, grn.GRN{}, link, "*")
}

// SetCopyShares implements document.ShareStore.
func (s *Store) SetCopyShares(ctx context.Context, owner, source string, shares []document.ShareDraft) (document.Copy, error) {
	shares, err := document.ShareDrafts(owner, shares)
	if err != nil {
		return document.Copy{}, err
	}
	var out document.Copy
	err = s.plain(ctx, "share page", func(q *queries) error {
		cur, err := q.LockCopy(ctx, db.LockCopyParams{OwnerGrn: owner, Source: source})
		if err != nil {
			return pgxerr.Classify(err, "share page", document.ErrUnknownCopy, nil)
		}
		ids := recipientIDs(shares)
		if len(ids) > 0 {
			found, err := q.CopyRecipients(ctx, db.CopyRecipientsParams{OwnerGrn: owner, Narrow: true, Ids: ids, Max: document.MaxShares})
			if err != nil {
				return pgxerr.Classify(err, "read who the page may be shared with", nil, nil)
			}
			if len(found) != len(ids) {
				return document.ErrRecipient
			}
		}
		held, err := q.CopyShareNames(ctx, cur.ID)
		if err != nil {
			return pgxerr.Classify(err, "read who the page is shared with", nil, nil)
		}
		was := make([]document.Share, len(held))
		for i, who := range held {
			was[i] = document.Share{Recipient: who}
		}
		if err := tellShared(ctx, q, grn.GRN{}, cur.ID, owner, was, shares); err != nil {
			return err
		}
		if err := q.KeepCopyShares(ctx, db.KeepCopySharesParams{CopyID: cur.ID, Keep: ids}); err != nil {
			return pgxerr.Classify(err, "share page", nil, nil)
		}
		for _, d := range shares {
			if err := q.PutCopyShare(ctx, db.PutCopyShareParams{
				CopyID: cur.ID, RecipientGrn: d.Recipient, Role: string(d.Role), SharedBy: owner,
			}); err != nil {
				return pgxerr.Classify(err, "share page", nil, nil)
			}
		}
		out, err = readCopy(ctx, q, cur)
		return err
	})
	return out, err
}

// Recipients implements document.ShareStore.
func (s *Store) Recipients(ctx context.Context, owner string) ([]document.Recipient, error) {
	rows, err := s.reads().CopyRecipients(ctx, db.CopyRecipientsParams{OwnerGrn: owner, Ids: []string{}, Max: recipientsMax})
	if err != nil {
		return nil, pgxerr.Classify(err, "read who the page may be shared with", nil, nil)
	}
	out := make([]document.Recipient, 0, len(rows))
	for _, r := range rows {
		org := ""
		if g, err := grn.Parse(r.OrgGrn); err == nil {
			org = g.Identifier
		}
		out = append(out, document.Recipient{ID: r.ID, Name: r.Name, Bot: r.Bot, Org: org})
	}
	slices.SortStableFunc(out, func(a, b document.Recipient) int {
		switch {
		case a.Bot != b.Bot && !a.Bot:
			return -1
		case a.Bot != b.Bot:
			return 1
		case a.Name < b.Name:
			return -1
		case a.Name > b.Name:
			return 1
		}
		return 0
	})
	return out, nil
}

// orgSlug is the slug of an organization's GRN, empty where it is none.
func orgSlug(org string) string {
	if org == "" {
		return ""
	}
	g, err := grn.Parse(org)
	if err != nil {
		return ""
	}
	return g.Identifier
}

// SharedWith implements document.ShareStore.
func (s *Store) SharedWith(ctx context.Context, recipient string) ([]document.SharedPage, error) {
	q := s.reads()
	rows, err := q.ListSharedWith(ctx, db.ListSharedWithParams{RecipientGrn: recipient, Max: document.SharedPages})
	if err != nil {
		return nil, pgxerr.Classify(err, "list what is shared with you", nil, nil)
	}
	out := make([]document.SharedPage, 0, len(rows))
	ids := make([]pgtype.UUID, len(rows))
	for i, r := range rows {
		if ids[i] = r.CopyID; r.IsNode {
			ids[i] = r.NodeID
		}
	}
	held, err := states(ctx, q, ids...)
	if err != nil {
		return nil, err
	}
	templates, err := s.templatesAmong(ctx, rows)
	if err != nil {
		return nil, err
	}
	for i, r := range rows {
		if r.IsNode && templates[uuidString(r.NodeID)] {
			continue
		}
		kind, node := document.SharedCopy, ""
		var name string
		if r.IsNode {
			kind, node = document.SharedNode, uuidString(r.NodeID)
			org, _ := grn.Parse(r.OrgGrn)
			name, err = q.nodeTitle(ctx, org, r.NodeID, r.KeyVersion, r.Name, r.NameSealed)
		} else {
			name, err = q.copyName(ctx, r.OwnerGrn, r.CopyID, r.KeyVersion, r.Name, r.NameSealed)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, document.SharedPage{
			Share: uuidString(r.ID), Kind: kind, Node: node, Org: orgSlug(r.OrgGrn), OrgName: r.OrgName, Owner: r.OwnerGrn,
			OwnerName: r.OwnerName, Name: name, Version: int(r.Version), Role: document.ShareRole(r.Role),
			ChangedAt: r.ChangedAt.Time, SharedAt: r.SharedAt.Time, Comments: []document.Comment{}, Said: held[ids[i]],
		})
	}
	return out, nil
}

// templatesAmong says which of the pages shared are templates, which no
// list of pages holds (garam ADR-0436).
func (s *Store) templatesAmong(ctx context.Context, rows []db.ListSharedWithRow) (map[string]bool, error) {
	byOrg := map[string][]string{}
	for _, r := range rows {
		if r.IsNode {
			byOrg[r.OrgGrn] = append(byOrg[r.OrgGrn], uuidString(r.NodeID))
		}
	}
	out := map[string]bool{}
	for of, ids := range byOrg {
		org, err := grn.Parse(of)
		if err != nil {
			return nil, err
		}
		sheets, err := s.ParentSheets(ctx, org, ids)
		if err != nil {
			return nil, err
		}
		for id, sheet := range sheets {
			out[id] = sheet != nil && sheet.AsTemplate
		}
	}
	return out, nil
}

// shareOf reads a share of recipient. A share of a page that went to
// the trash, of an organization the recipient is no longer in, or that
// is not theirs answers as unknown.
func shareOf(ctx context.Context, q *queries, recipient, share string) (db.GetShareOfRow, error) {
	id, err := nodeID(share)
	if err != nil {
		return db.GetShareOfRow{}, document.ErrUnknownShare
	}
	row, err := q.GetShareOf(ctx, db.GetShareOfParams{ID: id, RecipientGrn: recipient})
	if err != nil {
		return db.GetShareOfRow{}, pgxerr.Classify(err, "read the shared page", document.ErrUnknownShare, nil)
	}
	if !row.Reaches {
		return db.GetShareOfRow{}, document.ErrUnknownShare
	}
	if row.NodeID.Valid {
		org, _ := grn.Parse(row.OrgGrn)
		memory, err := underMemory(ctx, q, org, row.NodeID)
		if err != nil {
			return db.GetShareOfRow{}, err
		}
		if document.Shareable(document.NodeKind(row.Kind), row.Trashed, memory) != nil {
			return db.GetShareOfRow{}, document.ErrUnknownShare
		}
	}
	return row, nil
}

// sharedPage reads the page a share names, with its comments.
func sharedPage(ctx context.Context, q *queries, row db.GetShareOfRow) (document.SharedPage, error) {
	out := document.SharedPage{
		Share: uuidString(row.ID), Org: orgSlug(row.OrgGrn), OrgName: row.OrgName, Owner: row.OwnerGrn,
		OwnerName: row.OwnerName, Role: document.ShareRole(row.Role), SharedAt: row.SharedAt.Time,
	}
	var err error
	if row.NodeID.Valid {
		org, _ := grn.Parse(row.OrgGrn)
		n, err := readHeld(ctx, q, org, row.NodeID)
		if errors.Is(err, document.ErrUnknownNode) {
			return document.SharedPage{}, document.ErrUnknownShare
		}
		if err != nil {
			return document.SharedPage{}, err
		}
		out.Kind, out.Node, out.Name, out.Body, out.Version, out.ChangedAt = document.SharedNode, n.ID, n.Title, n.Body, n.Version, n.ChangedAt
		out.Comments, out.Said, err = saidOn(ctx, q, ofOrg(org), row.NodeID)
		return out, err
	}
	r, err := q.LockCopyByID(ctx, row.CopyID)
	if err != nil {
		return document.SharedPage{}, pgxerr.Classify(err, "read the shared page", document.ErrUnknownShare, nil)
	}
	c, err := q.openCopy(ctx, copyRow(r))
	if err != nil {
		return document.SharedPage{}, err
	}
	out.Kind, out.Name, out.Body, out.Version, out.ChangedAt = document.SharedCopy, c.Name, c.Body, c.Version, c.ChangedAt
	out.Comments, out.Said, err = saidOn(ctx, q, ofPerson(c.Owner), row.CopyID)
	return out, err
}

// SharedPage implements document.ShareStore.
func (s *Store) SharedPage(ctx context.Context, recipient, share string) (document.SharedPage, error) {
	var out document.SharedPage
	err := s.plain(ctx, "read the shared page", func(q *queries) error {
		row, err := shareOf(ctx, q, recipient, share)
		if err != nil {
			return err
		}
		out, err = sharedPage(ctx, q, row)
		return err
	})
	return out, err
}

// ChangeShared implements document.ShareStore. An organization's page
// is changed as any node is, merged over the version written; a copy
// takes a write over its latest version alone.
func (s *Store) ChangeShared(ctx context.Context, recipient, share, body string, version int) (document.SharedPage, error) {
	var out document.SharedPage
	err := s.plain(ctx, "change the shared page", func(q *queries) error {
		row, err := shareOf(ctx, q, recipient, share)
		if err != nil {
			return err
		}
		// A copy is written by an edit share alone. A page of an
		// organization is written by whoever the policy service lets
		// write it, which the route has asked (ADR-0373), and the role of
		// the share is no part of it.
		if !row.NodeID.Valid && document.ShareRole(row.Role) != document.RoleEdit {
			return document.ErrReadOnly
		}
		if row.NodeID.Valid {
			org, _ := grn.Parse(row.OrgGrn)
			cur, err := lock(ctx, q, org, uuidString(row.NodeID), "")
			if err != nil {
				return err
			}
			if _, err := s.changeHeld(ctx, q, org, recipient, cur, document.NodeChange{Body: &body, Version: version}); err != nil {
				return err
			}
		} else {
			if err := document.Content(document.FormatMarkdown, body); err != nil {
				return err
			}
			r, err := q.LockCopyByID(ctx, row.CopyID)
			if err != nil {
				return pgxerr.Classify(err, "change the shared page", document.ErrUnknownShare, nil)
			}
			cur, err := q.openCopy(ctx, copyRow(r))
			if err != nil {
				return err
			}
			if version != cur.Version {
				return document.ErrCopyVersion
			}
			if body == cur.Body {
				return document.ErrNoChange
			}
			if err := fitsPersonal(ctx, q, cur.Owner, int64(len(body)-len(cur.Body))); err != nil {
				return err
			}
			if err := q.updateCopy(ctx, cur.Owner, r.ID, cur.Name, body, recipient, false); err != nil {
				return err
			}
			if err := carryPlaces(ctx, q, cur.Owner, r.ID, cur.Body, body); err != nil {
				return err
			}
			if _, err := q.RefreshCopySize(ctx, r.ID); err != nil {
				return pgxerr.Classify(err, "count shared page size", nil, nil)
			}
		}
		out, err = sharedPage(ctx, q, row)
		return err
	})
	return out, err
}
