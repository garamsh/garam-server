package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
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
	c, err := s.registrationCall(r, orgSlug)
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
	return apigen.CoworkTaskPerson{Id: id, Name: name, Bot: err == nil && g.ServiceType == registration.ServiceType}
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

// notices answers a page of what Cowork tells who, and how many of the
// latest maxUnread that are unread they may read. A notice of a page who
// may not read any more is neither listed nor counted.
func (s *Server) notices(r *http.Request, who *user.User, p listfilter.Page, unread bool) (apigen.CoworkNoticeList, error) {
	out := apigen.CoworkNoticeList{Notices: []apigen.CoworkNotice{}}
	after := document.Cursor{ID: p.After.ID}
	if !p.After.IsZero() {
		var err error
		if after.At, err = p.After.Time(); err != nil {
			return out, err
		}
	}
	var listed []document.Notice
	err := s.eachNotice(r, document.NoticeQuery{Who: who.GRN, After: after, Unread: unread, Max: p.Size + 1}, who, func(ns []document.Notice) bool {
		listed = append(listed, ns...)
		return len(listed) <= p.Size
	})
	if err != nil {
		return out, err
	}
	unreads, err := s.cowork.Notices(r.Context(), document.NoticeQuery{Who: who.GRN, Unread: true, Max: maxUnread})
	if err != nil {
		return out, err
	}
	if unreads, err = s.told(r, who, unreads); err != nil {
		return out, err
	}
	out.Unread = len(unreads)
	listed, out.NextPageToken = listfilter.Cut(listed, p, func(n document.Notice) listfilter.Cursor { return listfilter.At(n.At, n.ID) })
	for _, n := range listed {
		out.Notices = append(out.Notices, noticeToAPI(n))
	}
	return out, nil
}

// eachNotice reads the notices q asks for, a batch at a time to the
// end, and hands on those who may read, until more says there are
// enough.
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
	}
}

func noticeToAPI(n document.Notice) apigen.CoworkNotice {
	out := apigen.CoworkNotice{
		Id: n.ID, Title: n.Title, Kind: apigen.CoworkNoticeKind(n.Kind), By: coworkPerson(n.By, n.ByName), At: n.At, Read: n.Read,
		Page: optional(n.Page), Share: optional(n.Share), Comment: optional(n.Comment),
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
	s.listNotices(w, r, who, params.PageSize, params.PageToken, false)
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
	if err := s.cowork.ReadNotices(r.Context(), who.GRN, read); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
