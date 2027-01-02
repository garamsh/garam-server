package postgres

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam/lib/grn"
)

var _ document.ScopeStore = (*Store)(nil)

// scopeChain reads the scope of the page pid and those of the pages above
// it, the nearest first. The top has none.
func scopeChain(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID) ([]document.Above, error) {
	if !pid.Valid {
		return nil, nil
	}
	rows, err := q.ScopeChain(ctx, db.ScopeChainParams{OrgGrn: org.String(), ID: pid})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the scopes above the page", nil, nil)
	}
	ids := make([]pgtype.UUID, len(rows))
	out := make([]document.Above, len(rows))
	at := map[pgtype.UUID]int{}
	for i, r := range rows {
		ids[i], at[r.ID] = r.ID, i
		out[i] = document.Above{Page: uuidString(r.ID), Scope: document.Scope{Kind: document.ScopeKind(r.Scope)}}
	}
	shares, err := q.ScopeShares(ctx, ids)
	if err != nil {
		return nil, pgxerr.Classify(err, "read the lists above the page", nil, nil)
	}
	for _, s := range shares {
		scope := &out[at[s.NodeID]].Scope
		scope.Shares = append(scope.Shares, document.ScopeShare{
			Recipient: s.RecipientGrn, Role: document.ShareRole(s.Role), FromAuthor: s.FromAuthor,
		})
	}
	return out, nil
}

// directory reads who is in the organization now.
func directory(ctx context.Context, q *queries, org grn.GRN) (document.Directory, error) {
	out := document.Directory{Teams: map[string][]string{}}
	parties, err := q.ScopeParties(ctx, org.String())
	if err != nil {
		return out, pgxerr.Classify(err, "read the organization's participants", nil, nil)
	}
	for _, p := range parties {
		if p.Bot {
			out.Bots = append(out.Bots, p.Grn)
		} else {
			out.Members = append(out.Members, p.Grn)
		}
	}
	teams, err := q.ScopeTeams(ctx, org.String())
	if err != nil {
		return out, pgxerr.Classify(err, "read the organization's teams", nil, nil)
	}
	for _, t := range teams {
		out.Teams[t.GroupGrn] = append(out.Teams[t.GroupGrn], t.MemberGrn)
	}
	return out, nil
}

// scopePlan is a change of who a page is open to, worked out under the
// organization's lock (LockMoves). A preview and the change that confirms
// it are the same plan (ADR-0507 decision 9).
type scopePlan struct {
	org    grn.GRN
	caller string
	page   pgtype.UUID
	people document.Directory
	// own and above are the page's scope and the chain above it before
	// the change, and ownNow and aboveNow after it.
	own, ownNow     document.Scope
	above, aboveNow []document.Above
	pages           []followed
	asker           document.Asker
	// hides are the listed pages above either place that the caller may
	// not read.
	hides map[string]bool
}

// followed is the page that changes or one that follows it.
type followed struct {
	db.ScopeFollowersRow
	// keeps is whether who wrote the page reads it for that after the
	// change, while it follows.
	keeps bool
}

// planScope works out what becomes of the page pid, and of what follows
// it, with own as its scope under the page to. A caller that changes
// neither passes what it is.
func planScope(ctx context.Context, q *queries, org grn.GRN, caller string, pid pgtype.UUID, asker document.Asker,
	change func(own document.Scope, above []document.Above) (document.Scope, []document.Above, error)) (*scopePlan, error) {
	chain, err := scopeChain(ctx, q, org, pid)
	if err != nil {
		return nil, err
	}
	if len(chain) == 0 {
		return nil, document.ErrUnknownNode
	}
	p := &scopePlan{org: org, caller: caller, page: pid, own: chain[0].Scope, above: chain[1:], asker: asker, hides: map[string]bool{}}
	if p.ownNow, p.aboveNow, err = change(p.own, p.above); err != nil {
		return nil, err
	}
	if p.people, err = directory(ctx, q, org); err != nil {
		return nil, err
	}
	rows, err := q.ScopeFollowers(ctx, db.ScopeFollowersParams{OrgGrn: org.String(), ID: pid})
	if err != nil {
		return nil, pgxerr.Classify(err, "read the pages that follow the page", nil, nil)
	}
	was, is := document.Deciding(p.own, p.above), document.Deciding(p.ownNow, p.aboveNow)
	for _, r := range rows {
		// Nobody who narrows a folder takes a page from who wrote it, and
		// nobody is given one they could not read.
		keeps := r.Author != "" && (r.Keeps == r.Author || was.Holds(r.Author, p.people) ||
			p.alone(r.Alone, r.Author) || is.Holds(r.Author, p.people))
		p.pages = append(p.pages, followed{ScopeFollowersRow: r, keeps: keeps})
	}
	return p, p.hide(ctx)
}

// alone says whether a share of a page alone, which names recipients, is
// who's too.
func (p *scopePlan) alone(recipients []string, who string) bool {
	return document.Scope{Kind: document.ScopeListed, Shares: sharesOf(recipients)}.Holds(who, p.people)
}

func sharesOf(recipients []string) []document.ScopeShare {
	out := make([]document.ScopeShare, len(recipients))
	for i, who := range recipients {
		out[i] = document.ScopeShare{Recipient: who, Role: document.RoleView}
	}
	return out
}

// hide marks the listed pages above either place that the caller may not
// read: those whose list, as it is read under the lock, does not hold
// them, and those the policy service refuses them besides.
func (p *scopePlan) hide(ctx context.Context) error {
	var asked []string
	for _, a := range slices.Concat(p.above, p.aboveNow) {
		switch {
		case a.Scope.Kind != document.ScopeListed:
		case !a.Scope.Holds(p.caller, p.people):
			p.hides[a.Page] = true
		case !slices.Contains(asked, a.Page):
			asked = append(asked, a.Page)
		}
	}
	if len(asked) == 0 || p.asker.Denied == nil {
		return nil
	}
	denied, err := p.asker.Denied(ctx, asked)
	for _, page := range denied {
		p.hides[page] = true
	}
	return err
}

// seen is a chain as the caller may know it.
func (p *scopePlan) seen(chain []document.Above) []document.Above {
	out := slices.Clone(chain)
	for i, a := range out {
		out[i].Scope.Hidden = p.hides[a.Page]
	}
	return out
}

// moves says whether the page's place changes.
func (p *scopePlan) moves() bool {
	return !slices.EqualFunc(p.above, p.aboveNow, func(a, b document.Above) bool { return a.Page == b.Page })
}

// gate refuses with ErrFolderHolds where the change lets somebody in whom
// a listed page above does not hold and the caller does not manage it. A
// move is asked about the pages above the place the page leaves and about
// those above the one it goes to: whom the new place lets in may be
// nobody the old one does, and the page's own list may name somebody
// neither holds.
func (p *scopePlan) gate() error {
	above, aboveNow := p.seen(p.above), p.seen(p.aboveNow)
	var refused []string
	if p.moves() {
		joining := document.JoiningByMove(p.ownNow, document.Deciding(document.Scope{}, aboveNow))
		refused = append(document.Gate(p.caller, joining, above, p.people), document.Gate(p.caller, joining, aboveNow, p.people)...)
	} else {
		joining := document.Joining(document.Deciding(p.own, above), document.Deciding(p.ownNow, above), p.people)
		refused = document.Gate(p.caller, joining, above, p.people)
	}
	if len(refused) > 0 {
		return document.ErrFolderHolds
	}
	return nil
}

// ruled refuses with ErrPageRule a page with a scope of its own where a
// rule of the organization's own names a page above it.
func (p *scopePlan) ruled(ctx context.Context) error {
	if p.ownNow.Kind == "" || p.asker.Ruled == nil {
		return nil
	}
	var pages []string
	for _, a := range slices.Concat(p.above, p.aboveNow) {
		if !slices.Contains(pages, a.Page) {
			pages = append(pages, a.Page)
		}
	}
	if len(pages) == 0 {
		return nil
	}
	return p.asker.Ruled(ctx, pages)
}

// readers are who reads the page f besides what its scope says, before
// the change and after it.
func (p *scopePlan) readers(f followed) document.Followed {
	out := document.Followed{Page: uuidString(f.ID)}
	for _, who := range slices.Concat(p.people.Members, p.people.Bots) {
		if p.alone(f.Alone, who) {
			out.Before, out.After = append(out.Before, who), append(out.After, who)
		}
	}
	if f.Keeps != "" {
		out.Before = append(out.Before, f.Keeps)
	}
	if f.keeps && (f.ID != p.page || p.ownNow.Kind == "") {
		out.After = append(out.After, f.Author)
	}
	return out
}

// opening is whom the change opens which pages to, of those outside the
// trash that the caller reads now, and its stamp.
func (p *scopePlan) opening(ctx context.Context, q *queries) (document.Opening, string, error) {
	above, aboveNow := p.seen(p.above), p.seen(p.aboveNow)
	before, after := document.Deciding(p.own, above), document.Deciding(p.ownNow, aboveNow)
	var pages []document.Followed
	for _, f := range p.pages {
		page := p.readers(f)
		if !f.Trashed && (before.Holds(p.caller, p.people) || slices.Contains(page.Before, p.caller) || f.ID == p.page) {
			pages = append(pages, page)
		}
	}
	opening := document.OpeningOf(before, after, pages, p.people)
	key, err := q.StampKey(ctx)
	if err != nil {
		return opening, "", pgxerr.Classify(err, "read the key of the stamps", nil, nil)
	}
	change := document.ScopeChange{Caller: p.caller, Page: uuidString(p.page), From: p.decides(p.own, p.above), Before: before, After: after}
	if p.moves() && len(p.aboveNow) > 0 {
		change.To = p.aboveNow[0].Page
	}
	return opening, document.Stamp(key, change, opening), nil
}

// decides is the page whose scope holds, empty for none.
func (p *scopePlan) decides(own document.Scope, above []document.Above) string {
	if own.Kind != "" {
		return uuidString(p.page)
	}
	for _, a := range above {
		if a.Scope.Kind != "" {
			return a.Page
		}
	}
	return ""
}

// listOf is decides where what holds is a list.
func (p *scopePlan) listOf(own document.Scope, above []document.Above) string {
	if document.Deciding(own, above).Kind != document.ScopeListed {
		return ""
	}
	return p.decides(own, above)
}

// settle writes what follows from the change once the page is where and
// what the plan says: who keeps a page for having written it, and which
// public links end. What the caller may not see of it is done all the
// same.
func (p *scopePlan) settle(ctx context.Context, q *queries) error {
	org := p.org.String()
	for _, keeps := range []bool{true, false} {
		var ids []pgtype.UUID
		for _, f := range p.pages {
			// A page that follows from now on starts again. What followed
			// before never loses who wrote it.
			fresh := f.ID == p.page && p.own.Kind != "" && p.ownNow.Kind == ""
			if f.Author != "" && f.keeps == keeps && (keeps || fresh) && (f.ID != p.page || p.ownNow.Kind == "") {
				ids = append(ids, f.ID)
			}
		}
		if len(ids) == 0 {
			continue
		}
		if err := q.SetAuthorKeeps(ctx, db.SetAuthorKeepsParams{Keeps: keeps, OrgGrn: org, Ids: ids}); err != nil {
			return pgxerr.Classify(err, "keep the pages for who wrote them", nil, nil)
		}
	}

	before, after := document.Deciding(p.own, p.above), document.Deciding(p.ownNow, p.aboveNow)
	list, listNow := p.listOf(p.own, p.above), p.listOf(p.ownNow, p.aboveNow)
	var end, keep []pgtype.UUID
	for _, f := range p.pages {
		if !f.Published {
			continue
		}
		opens := list == "" || slices.Contains(uuidStrings(f.Restricted), list)
		taken := len(document.OpeningOf(before, after, []document.Followed{p.readers(f)}, p.people).Taken) > 0
		if !opens || taken || list == "" && listNow != "" {
			end = append(end, f.ID)
		} else if list != listNow {
			keep = append(keep, f.ID)
		}
	}
	if len(end) > 0 {
		if err := q.EndPublications(ctx, db.EndPublicationsParams{OrgGrn: org, Ids: end}); err != nil {
			return pgxerr.Classify(err, "take back the public links", nil, nil)
		}
	}
	if len(keep) > 0 {
		restricted := []pgtype.UUID{}
		if listNow != "" {
			restricted = append(restricted, mustID(listNow))
		}
		if err := q.KeepPublications(ctx, db.KeepPublicationsParams{Restricted: restricted, OrgGrn: org, Ids: keep}); err != nil {
			return pgxerr.Classify(err, "keep the public links", nil, nil)
		}
	}
	return nil
}

// asAuthor refuses a caller who changes the page for having made it where
// they did not, or where it has a list of its own by now.
func (p *scopePlan) asAuthor() error {
	if p.pages == nil || len(p.own.Shares) > 0 || p.own.Kind == document.ScopeListed ||
		!slices.ContainsFunc(p.pages, func(f followed) bool { return f.ID == p.page && f.Author == p.caller }) {
		return document.ErrScopeChanged
	}
	return nil
}

// marks says whether the management the caller writes came of having
// written the page: by this change, or where that is all they manage by
// (ADR-0507 decision 24).
func (p *scopePlan) marks(author bool) bool {
	held := document.Deciding(p.own, p.above)
	return author || held.Manages(p.caller, p.people, false) && !held.Manages(p.caller, p.people, true)
}

// marked is list with who manages by it marked where marks says so. A
// line that was there as it is keeps its mark.
func (p *scopePlan) marked(list document.Scope, author bool) document.Scope {
	marks := p.marks(author)
	list.Shares = slices.Clone(list.Shares)
	for i, s := range list.Shares {
		at := slices.IndexFunc(p.own.Shares, func(h document.ScopeShare) bool { return h.Recipient == s.Recipient && h.Role == s.Role })
		switch {
		case at >= 0:
			list.Shares[i].FromAuthor = p.own.Shares[at].FromAuthor
		default:
			list.Shares[i].FromAuthor = marks && s.Role == document.RoleManage
		}
	}
	return list
}

// writeScope gives the page pid a scope of its own, or none.
func writeScope(ctx context.Context, q *queries, org grn.GRN, by string, pid pgtype.UUID, scope document.Scope) error {
	set := func() error {
		err := q.SetNodeScope(ctx, db.SetNodeScopeParams{Scope: string(scope.Kind), ID: pid, OrgGrn: org.String()})
		return pgxerr.Classify(err, "set the page's scope", nil, nil)
	}
	// A share stands on a page with a scope, so it comes after the scope
	// and goes before it.
	if scope.Kind != "" {
		if err := set(); err != nil {
			return err
		}
	}
	keep := make([]string, len(scope.Shares))
	for i, s := range scope.Shares {
		keep[i] = s.Recipient
	}
	if err := q.KeepNodeShares(ctx, db.KeepNodeSharesParams{NodeID: pid, Keep: keep}); err != nil {
		return pgxerr.Classify(err, "set the page's list", nil, nil)
	}
	for _, s := range scope.Shares {
		if err := q.PutNodeShare(ctx, db.PutNodeShareParams{
			NodeID: pid, RecipientGrn: s.Recipient, Role: string(s.Role), SharedBy: by, FromAuthor: s.FromAuthor,
		}); err != nil {
			return pgxerr.Classify(err, "set the page's list", nil, nil)
		}
	}
	if scope.Kind == "" {
		return set()
	}
	return nil
}

// planOwn plans scope as the page pid's own where it stands, which by may
// set as right says.
func planOwn(ctx context.Context, q *queries, org grn.GRN, by string, pid pgtype.UUID, scope document.Scope, right document.ScopeRight) (*scopePlan, error) {
	p, err := planScope(ctx, q, org, by, pid, right.Asker,
		func(_ document.Scope, above []document.Above) (document.Scope, []document.Above, error) {
			return scope, above, nil
		})
	if err != nil {
		return nil, err
	}
	if right.Author {
		if err := p.asAuthor(); err != nil {
			return nil, err
		}
	}
	p.ownNow = p.marked(p.ownNow, right.Author)
	if len(scope.Shares) > document.MaxShares {
		return nil, document.ErrShares
	}
	if scope.Kind == document.ScopeListed && !slices.ContainsFunc(p.people.Members, func(who string) bool { return scope.Manages(who, p.people, false) }) {
		return nil, document.ErrNoManager
	}
	if err := recipients(ctx, q, org, scope.Shares); err != nil {
		return nil, err
	}
	if err := p.gate(); err != nil {
		return nil, err
	}
	return p, p.ruled(ctx)
}

// recipients refuses a list that names somebody who is not a member, an
// active bot or a team of the organization.
func recipients(ctx context.Context, q *queries, org grn.GRN, shares []document.ScopeShare) error {
	ids := make([]string, len(shares))
	for i, s := range shares {
		ids[i] = s.Recipient
	}
	if ids = uniq(ids); len(ids) == 0 {
		return nil
	}
	found, err := q.SharePrincipals(ctx, db.SharePrincipalsParams{OrgGrn: org.String(), Ids: ids})
	if err != nil {
		return pgxerr.Classify(err, "read the organization's participants", nil, nil)
	}
	if len(found) != len(ids) {
		return document.ErrRecipient
	}
	return nil
}

// confirm refuses a change that opens a page to somebody and that nobody
// was asked about, or was asked about as another (changed).
func confirm(opening document.Opening, stamp, confirmed string, changed error) error {
	switch {
	case !opening.Opens(), confirmed == stamp:
		return nil
	case confirmed == "":
		return document.ErrUnconfirmed
	}
	return changed
}

// SetScope implements document.ScopeStore.
func (s *Store) SetScope(ctx context.Context, org grn.GRN, by, id string, w document.ScopeWrite, right document.ScopeRight) error {
	return s.scoped(ctx, org, "set the page's scope", id, func(q *queries, pid pgtype.UUID) error {
		held, err := nodeShares(ctx, q, pid)
		if err != nil {
			return err
		}
		return setScope(ctx, q, org, by, pid, w, right, held)
	})
}

// setScope plans a scope for the page pid and writes it. held is who it
// was shared with.
func setScope(ctx context.Context, q *queries, org grn.GRN, by string, pid pgtype.UUID, w document.ScopeWrite, right document.ScopeRight, held []document.Share) error {
	p, err := planOwn(ctx, q, org, by, pid, w.Scope, right)
	if err != nil {
		return err
	}
	opening, stamp, err := p.opening(ctx, q)
	if err != nil {
		return err
	}
	if err := confirm(opening, stamp, w.Confirmed, document.ErrScopeChanged); err != nil {
		return err
	}
	if err := writeScope(ctx, q, org, by, pid, p.ownNow); err != nil {
		return err
	}
	if err := p.settle(ctx, q); err != nil {
		return err
	}
	now := make([]document.ShareDraft, 0, len(w.Scope.Shares))
	for _, s := range w.Scope.Shares {
		now = append(now, document.ShareDraft{Recipient: s.Recipient, Role: s.Role})
	}
	for _, s := range held {
		if s.PageOnly {
			now = append(now, document.ShareDraft{Recipient: s.Recipient, Role: s.Role, PageOnly: true})
		}
	}
	return tellShared(ctx, q, org, pid, by, held, now)
}

// PreviewScope implements document.ScopeStore.
func (s *Store) PreviewScope(ctx context.Context, org grn.GRN, by, id string, w document.ScopeWrite, right document.ScopeRight) (opening document.Opening, stamp string, err error) {
	err = s.scoped(ctx, org, "preview the page's scope", id, func(q *queries, pid pgtype.UUID) error {
		p, err := planOwn(ctx, q, org, by, pid, w.Scope, right)
		if err != nil {
			return err
		}
		opening, stamp, err = p.opening(ctx, q)
		return err
	})
	return opening, stamp, err
}

// scoped runs fn on the page id, which may have a scope, under the lock
// every change of who reaches a page takes.
func (s *Store) scoped(ctx context.Context, org grn.GRN, what, id string, fn func(q *queries, pid pgtype.UUID) error) error {
	return s.tx(ctx, org, what, func(q *queries) error {
		if err := q.LockMoves(ctx, org.String()); err != nil {
			return pgxerr.Classify(err, "lock moves", nil, nil)
		}
		n, pid, err := shareable(ctx, q, org, id)
		if err != nil {
			return err
		}
		if n.Reserved != "" {
			return document.ErrReserved
		}
		return fn(q, pid)
	})
}

// PlaceOf implements document.ScopeStore.
func (s *Store) PlaceOf(ctx context.Context, org grn.GRN, id string) (document.ScopePlace, error) {
	if id == "" {
		return document.ScopePlace{}, nil
	}
	pid, err := nodeID(id)
	if err != nil {
		return document.ScopePlace{}, document.ErrUnknownNode
	}
	row, err := s.reads().PageMaker(ctx, db.PageMakerParams{OrgGrn: org.String(), ID: pid})
	if err != nil {
		return document.ScopePlace{}, pgxerr.Classify(err, "read who made the page", document.ErrUnknownNode, nil)
	}
	list, err := decidingList(ctx, s.reads(), org, pid)
	return document.ScopePlace{List: list, Follows: row.Follows, Own: row.Own, Maker: row.Maker}, err
}

// decidingList is the page whose list decides who reads the page pid,
// empty where none does and for the top.
func decidingList(ctx context.Context, q *queries, org grn.GRN, pid pgtype.UUID) (string, error) {
	if !pid.Valid {
		return "", nil
	}
	id, err := q.DecidingList(ctx, db.DecidingListParams{OrgGrn: org.String(), ID: pid})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", pgxerr.Classify(err, "read the list that holds for the page", nil, nil)
	}
	return uuidString(id), nil
}

// changesAccess says whether the change opens the page or a page that
// follows it to anybody or takes one from anybody, or gives anybody
// another role.
func (p *scopePlan) changesAccess() bool {
	before, after := document.Deciding(p.own, p.above), document.Deciding(p.ownNow, p.aboveNow)
	return !before.Same(after)
}
