package api

import (
	"cmp"
	"net/http"
	"slices"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/contact"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// What Cowork tells people and bots (garam ADR-0377 decision 17,
// ADR-0379 decision 8, ADR-0381).

// maxUnread is how many of the latest unread notices a list counts. Each
// is asked about and its page opened, so a list does not go through
// every one that was never read.
const maxUnread = 200

// maxNoticeBatch is the most notices one read of eachNotice asks for.
const maxNoticeBatch = 500

// inboxPerson is who a route on the caller's own Inbox is for.
func (s *Server) inboxPerson(r *http.Request) (*user.User, error) {
	if s.cowork == nil {
		return nil, errorx.New(errorx.KindUnavailable, "Cowork is not configured")
	}
	return s.currentUser(r)
}

// inboxBot is who a route on a bot's Inbox is asked as: the bot for its
// owner, so what either may not read is left out. The bot presents its
// credential, and its owner a session; to anyone else it is not there.
func (s *Server) inboxBot(r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, action string) (*user.User, error) {
	who, err := s.inboxBotOf(r, orgSlug, slug, action)
	if err != nil {
		return nil, err
	}
	return who, s.goneTasks(r, orgGRN(orgSlug))
}

func (s *Server) inboxBotOf(r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, action string) (*user.User, error) {
	if s.cowork == nil {
		return nil, errorx.New(errorx.KindUnavailable, "Cowork is not configured")
	}
	if delegatedPresented(r) {
		return s.botActor(r, orgSlug, slug, action)
	}
	if botCredentialPresented(r) {
		held, err := s.botActor(r, orgSlug, slug, action)
		if err != nil {
			return nil, err
		}
		b, err := s.registrations.Get(r.Context(), held.GRN)
		if err != nil {
			return nil, err
		}
		held.OnBehalfOf = b.Owner
		return held, nil
	}
	c, err := s.registrationCall(r, s.reader, orgSlug)
	if err != nil {
		return nil, err
	}
	b, err := s.registrationOf(r.Context(), c, slug)
	if err != nil {
		return nil, err
	}
	if b.Owner != c.user.GRN {
		return nil, registration.ErrBotNotFound
	}
	return &user.User{GRN: b.GRN, OnBehalfOf: b.Owner}, nil
}

// coworkPerson is a person or a bot as a task, a move or a notice names
// them.
func coworkPerson(id, name string) apigen.CoworkTaskPerson {
	g, err := grn.Parse(id)
	return apigen.CoworkTaskPerson{Id: id, Name: name, Bot: err == nil && (g.ServiceType == registration.ServiceType || contact.IsSeat(g))}
}

// errandBot is coworkPerson with the look of a bot on an errand, none
// for anybody else.
func errandBot(id, name string, look botlook.Look) apigen.CoworkTaskPerson {
	p := coworkPerson(id, name)
	p.Look = lookToAPI(look)
	return p
}

// told keeps the notices of the pages who may read, but for a page whose
// turn is theirs, which is among their tasks: one thing is told once, and
// a comment on it is another. The store answered for the copies.
func (s *Server) told(r *http.Request, who *user.User, notices []document.Notice) ([]document.Notice, error) {
	var on []document.Notice
	seen := map[grn.GRN]bool{}
	for _, n := range notices {
		if page := docOf(n.Org, n.Page); !n.Org.IsZero() && !seen[page] {
			seen[page] = true
			on = append(on, n)
		}
	}
	may, err := visible(s, r, &caller{user: who}, org.ActionDocumentRead, on, func(n document.Notice) grn.GRN { return docOf(n.Org, n.Page) })
	if err != nil {
		return nil, err
	}
	reads := map[grn.GRN]bool{}
	pages := map[grn.GRN][]string{}
	for _, n := range may {
		reads[docOf(n.Org, n.Page)] = true
		pages[n.Org] = append(pages[n.Org], n.Page)
	}
	turns := map[grn.GRN]bool{}
	for of, ids := range pages {
		tasks, err := s.cowork.Tasks(r.Context(), of, who.GRN.String(), ids)
		if err != nil {
			return nil, err
		}
		for _, p := range tasks {
			turns[docOf(of, p.Node.ID)] = p.Task.Turn() == who.GRN.String()
		}
	}
	out := make([]document.Notice, 0, len(notices))
	for _, n := range notices {
		page := docOf(n.Org, n.Page)
		if n.Org.IsZero() || reads[page] && (n.Comment != "" || !turns[page]) {
			out = append(out, n)
		}
	}
	return out, nil
}

// noticesAfter answers up to max of the notices q asks for that who may
// read, after the cursor, and how many of the latest maxUnread that are
// unread they may read. A notice of a page who may not read any more is
// neither listed nor counted.
func (s *Server) noticesAfter(r *http.Request, who *user.User, q document.NoticeQuery, from listfilter.Cursor, max int) ([]document.Notice, int, error) {
	after := document.Cursor{ID: from.ID}
	if !from.IsZero() {
		var err error
		if after.At, err = from.Time(); err != nil {
			return nil, 0, err
		}
	}
	list := q
	list.After, list.Max = after, max
	q.Unread, q.Max = true, maxUnread
	batch, err := s.cowork.Notices(r.Context(), list)
	if err != nil {
		return nil, 0, err
	}
	unreads, err := s.cowork.Notices(r.Context(), q)
	if err != nil {
		return nil, 0, err
	}
	// The page and the count are largely of the same notices, so who may
	// read them is asked of both at once.
	told, err := s.told(r, who, slices.Concat(batch, unreads))
	if err != nil {
		return nil, 0, err
	}
	kept := map[string]bool{}
	for _, n := range told {
		kept[n.ID] = true
	}
	left := func(n document.Notice) bool { return !kept[n.ID] }
	more := len(batch) == list.Max
	if more {
		last := batch[len(batch)-1]
		list.After = document.Cursor{At: last.At, ID: last.ID}
	}
	listed := slices.DeleteFunc(batch, left)
	if more && len(listed) < max {
		err := s.eachNotice(r, list, who, func(ns []document.Notice) bool {
			listed = append(listed, ns...)
			return len(listed) < max
		})
		if err != nil {
			return nil, 0, err
		}
	}
	return listed[:min(len(listed), max)], len(slices.DeleteFunc(unreads, left)), nil
}

func noticeCursor(n document.Notice) listfilter.Cursor { return listfilter.At(n.At, n.ID) }

// notices answers a page of what Cowork tells who.
func (s *Server) notices(r *http.Request, who *user.User, p listfilter.Page, unread bool) (apigen.CoworkNoticeList, error) {
	out := apigen.CoworkNoticeList{Notices: []apigen.CoworkNotice{}}
	listed, count, err := s.noticesAfter(r, who, document.NoticeQuery{Who: who.GRN, Unread: unread}, p.After, p.Size+1)
	if err != nil {
		return out, err
	}
	out.Unread = count
	listed, out.NextPageToken = listfilter.Cut(listed, p, noticeCursor)
	for _, n := range listed {
		out.Notices = append(out.Notices, noticeToAPI(n))
	}
	return out, nil
}

type noticePart struct {
	notices []document.Notice
	unread  int
}

// everyNotices answers a page of what Cowork tells who in every
// organization, each read by itself. Those of a personal page are of
// none, and are answered where none is named.
func (s *Server) everyNotices(r *http.Request, who *user.User, only *string, size int, token *string) (apigen.CoworkNoticeList, error) {
	out := apigen.CoworkNoticeList{Notices: []apigen.CoworkNotice{}}
	at, err := placesOf(token)
	if err != nil {
		return out, err
	}
	for _, c := range at.held {
		if _, err := c.Time(); err != nil {
			return out, err
		}
	}
	r, cancel, orgs, err := s.listOf(r, who.GRN, only, at)
	if err != nil {
		return out, err
	}
	defer cancel()
	left, err := s.orgsLeft(r.Context(), ownGRNs(orgs))
	if err != nil {
		return out, err
	}
	part := func(r *http.Request, of string, q document.NoticeQuery) (noticePart, error) {
		ns, unread, err := s.noticesAfter(r, who, q, at.after(of), size+1)
		return noticePart{notices: ns, unread: unread}, err
	}
	var copies func(*http.Request) (noticePart, error)
	if only == nil {
		copies = func(r *http.Request) (noticePart, error) {
			return part(r, noOrg, document.NoticeQuery{Who: who.GRN, OwnCopies: true})
		}
	}
	read, err := eachOrg(s, r, orgs, only != nil, func(r *http.Request, o ownOrg) (noticePart, error) {
		if off, err := s.coworkOff(r.Context(), o.grn); err != nil || off {
			return noticePart{}, err
		}
		if left[o.grn] {
			return noticePart{}, errTasksLeft
		}
		return part(r, o.grn.String(), document.NoticeQuery{Who: who.GRN, Org: o.grn})
	}, copies)
	if err != nil {
		return out, err
	}
	out.Orgs, out.OutsideOrgs = read.orgs, read.outside
	parts := make(map[string][]document.Notice, len(read.values))
	for of, v := range read.values {
		parts[of] = v.notices
		out.Unread = min(out.Unread+v.unread, maxUnread)
	}
	listed, next := mergeParts(parts, size, at, func(a, b document.Notice) int {
		return cmp.Or(b.At.Compare(a.At), cmp.Compare(b.ID, a.ID))
	}, noticeCursor)
	out.NextPageToken = next
	for _, n := range listed {
		out.Notices = append(out.Notices, noticeToAPI(n))
	}
	return out, nil
}

// eachNotice reads the notices q asks for, a batch at a time to the
// end, and hands on those who may read, until more says there are
// enough. Each batch is twice the one before: each one is another round
// of asking, and where most are left out there are many to get through.
func (s *Server) eachNotice(r *http.Request, q document.NoticeQuery, who *user.User, more func([]document.Notice) bool) error {
	for {
		batch, err := s.cowork.Notices(r.Context(), q)
		if err != nil {
			return err
		}
		kept, err := s.told(r, who, batch)
		if err != nil {
			return err
		}
		if !more(kept) || len(batch) < q.Max {
			return nil
		}
		last := batch[len(batch)-1]
		q.After = document.Cursor{At: last.At, ID: last.ID}
		q.Max = max(q.Max, min(2*q.Max, maxNoticeBatch))
	}
}

func noticeToAPI(n document.Notice) apigen.CoworkNotice {
	out := apigen.CoworkNotice{
		Id: n.ID, Title: n.Title, Kind: apigen.CoworkNoticeKind(n.Kind), By: errandBot(n.By, n.ByName, n.ByLook), At: n.At, Read: n.Read,
		Page: optional(n.Page), Share: optional(n.Share), Comment: optional(n.Comment),
		Thread: optional(n.Thread),
	}
	if !n.Org.IsZero() {
		out.Org, out.OrgName = &n.Org.Identifier, &n.OrgName
	}
	return out
}

// ListMyCoworkNotices lists what others' changes tell the caller, in
// every organization.
func (s *Server) ListMyCoworkNotices(w http.ResponseWriter, r *http.Request, params apigen.ListMyCoworkNoticesParams) {
	who, err := s.inboxPerson(r)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, nil, document.NoticesPerPage)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.everyNotices(r, who, params.OnlyOrg, p.Size, params.PageToken)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ListBotCoworkNotices lists the comments that mention or answer a
// registered bot.
func (s *Server) ListBotCoworkNotices(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, params apigen.ListBotCoworkNoticesParams) {
	who, err := s.inboxBot(r, orgSlug, slug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	s.listNotices(w, r, who, params.PageSize, params.PageToken, params.Unread != nil && *params.Unread)
}

func (s *Server) listNotices(w http.ResponseWriter, r *http.Request, who *user.User, size *apigen.PageSize, token *apigen.PageToken, unread bool) {
	p, err := listfilter.ParsePage(size, token, document.NoticesPerPage)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.notices(r, who, p, unread)
	if err == nil {
		out.Notices, err = asGiven(s, r, out.Notices, unkept)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ReadMyCoworkNotices marks the caller's notices read.
func (s *Server) ReadMyCoworkNotices(w http.ResponseWriter, r *http.Request) {
	who, err := s.inboxPerson(r)
	if err != nil {
		writeError(w, err)
		return
	}
	s.readNotices(w, r, who)
}

// ReadBotCoworkNotices marks a registered bot's notices read. The bot
// alone marks them: a session is not who they are for.
func (s *Server) ReadBotCoworkNotices(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug) {
	if s.cowork == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "Cowork is not configured"))
		return
	}
	who, err := s.botActor(r, orgSlug, slug, org.ActionDocumentRead)
	if err == nil {
		err = s.goneTasks(r, orgGRN(orgSlug))
	}
	if err != nil {
		writeError(w, err)
		return
	}
	s.readNotices(w, r, who)
}

func (s *Server) readNotices(w http.ResponseWriter, r *http.Request, who *user.User) {
	var body apigen.CoworkNoticesRead
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	read := document.NoticesRead{}
	if body.Ids != nil {
		read.IDs = *body.Ids
	}
	if body.UpTo != nil {
		read.UpTo = *body.UpTo
	}
	if err := read.Check(); err != nil {
		writeError(w, err)
		return
	}
	if read.UpTo != "" {
		shut, err := s.coworkShut(r.Context(), who.GRN)
		if err != nil {
			writeError(w, err)
			return
		}
		read.Except = shut
	}
	// The notices of an organization whose tasks have left are rows of the
	// Inbox now, and are left as they were.
	if who.GRN.ServiceType == user.ServiceType {
		held, err := s.orgs.ListActiveOrgsByMember(r.Context(), who.GRN)
		if err != nil {
			writeError(w, err)
			return
		}
		of := make([]grn.GRN, len(held))
		for i, o := range held {
			of[i] = o.GRN
		}
		left, err := s.orgsLeft(r.Context(), of)
		if err != nil {
			writeError(w, err)
			return
		}
		for o := range left {
			read.Except = append(read.Except, o.String())
		}
	}
	if err := s.cowork.ReadNotices(r.Context(), who.GRN, read); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
