package api

import (
	"cmp"
	"net/http"
	"slices"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgevent"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// WithOrgEvents gives the server the store of the organizations' events
// and mail (ADR-0282). A server without it answers those routes
// unavailable.
func (s *Server) WithOrgEvents(store orgevent.Store) *Server {
	s.orgEvents = store
	return s
}

// orgEventCall is what an events or mail route reads before it acts: the
// signed-in member of the organization, who holds action in it. The
// organization's server decides, and a member without it is refused.
func (s *Server) orgEventCall(r *http.Request, orgSlug apigen.Org, action string) (*caller, error) {
	if s.orgEvents == nil {
		return nil, errorx.New(errorx.KindUnavailable, "organization events are not configured")
	}
	u, err := s.currentUser(r)
	if err != nil {
		return nil, err
	}
	c, err := s.callerIn(r, orgGRN(orgSlug), u)
	if err != nil {
		return nil, err
	}
	if err := s.authorize(r, c.org, c.user, action); err != nil {
		return nil, err
	}
	return c, nil
}

// ListOrgEvents answers what happened in the organization beyond its
// audit records, to an administrator.
func (s *Server) ListOrgEvents(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListOrgEventsParams) {
	c, err := s.orgEventCall(r, orgSlug, org.ActionOrgEventRead)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, orgevent.PageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	events, err := s.orgEvents.Events(r.Context(), c.org, p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	events, next := listfilter.Cut(events, p, func(e orgevent.Event) listfilter.Cursor { return listfilter.At(e.At, e.ID) })
	out := apigen.OrgEventList{Events: make([]apigen.OrgEvent, 0, len(events)), NextPageToken: next}
	for _, e := range events {
		out.Events = append(out.Events, apigen.OrgEvent{
			Id: e.ID, Kind: apigen.OrgEventKind(e.Kind), Who: e.Who.String(), WhoName: e.WhoName, Detail: e.Detail, At: e.At,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// SendOrgMail keeps one mail for every member of the organization, for
// an administrator.
func (s *Server) SendOrgMail(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.orgEventCall(r, orgSlug, org.ActionOrgMailSend)
	if err != nil {
		writeError(w, err)
		return
	}
	var req apigen.OrgMailBody
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	subject, body, err := orgevent.Draft(req.Subject, req.Body)
	if err != nil {
		writeError(w, err)
		return
	}
	m, err := s.orgEvents.SendMail(r.Context(), c.org, c.user.GRN, subject, body)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, apigen.OrgMailSent{Id: m.ID, Subject: m.Subject, SentAt: m.SentAt, Recipients: m.Recipients})
}

// ListMyOrgMail answers the mail sent to every member that reached the
// caller, and what others' changes to Cowork pages tell them
// (ADR-0380).
func (s *Server) ListMyOrgMail(w http.ResponseWriter, r *http.Request, params apigen.ListMyOrgMailParams) {
	if s.orgEvents == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "organization events are not configured"))
		return
	}
	u, err := s.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, orgevent.PageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	mail, err := s.orgEvents.MailOf(r.Context(), u.GRN, p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	items := make([]inboxItem, 0, len(mail))
	for _, m := range mail {
		items = append(items, inboxItem{mail: apigen.OrgMail{
			Id: m.ID, Org: m.Org.String(), OrgName: m.OrgName, Sender: m.Sender.String(), SenderName: m.SenderName,
			Subject: m.Subject, Body: m.Body, SentAt: m.SentAt,
		}})
	}
	told, err := s.coworkNotices(r, u.GRN, p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	items = append(items, told...)
	slices.SortStableFunc(items, func(a, b inboxItem) int {
		return cmp.Or(b.mail.SentAt.Compare(a.mail.SentAt), cmp.Compare(b.mail.Id, a.mail.Id))
	})
	items, next := listfilter.Cut(items, p, func(i inboxItem) listfilter.Cursor { return listfilter.At(i.mail.SentAt, i.mail.Id) })
	out := apigen.OrgMailList{Mail: make([]apigen.OrgMail, 0, len(items)), NextPageToken: next}
	for _, i := range items {
		if i.page != nil {
			// The title is the page's, so the item is only for who may
			// read it now.
			reads, err := s.reads(r.Context(), u.GRN, *i.page)
			if err != nil {
				writeError(w, err)
				return
			}
			if !reads {
				continue
			}
		}
		out.Mail = append(out.Mail, i.mail)
	}
	writeJSON(w, http.StatusOK, out)
}

// inboxItem is one item of a person's inbox. page is the Cowork page it
// tells of, nil for a mail.
type inboxItem struct {
	mail apigen.OrgMail
	page *grn.GRN
}

// coworkNotices answers what others' changes to Cowork pages tell the
// person who, as items of their inbox.
func (s *Server) coworkNotices(r *http.Request, who grn.GRN, f listfilter.Filter) ([]inboxItem, error) {
	if s.cowork == nil {
		return nil, nil
	}
	after := document.Cursor{ID: f.After.ID}
	if !f.After.IsZero() {
		at, err := f.After.Time()
		if err != nil {
			return nil, err
		}
		after.At = at
	}
	notices, err := s.cowork.Notices(r.Context(), who, after, f.Limit)
	if err != nil {
		return nil, err
	}
	out := make([]inboxItem, 0, len(notices))
	for _, n := range notices {
		page := docOf(n.Org, n.Page)
		subject, body := noticeText(n)
		out = append(out, inboxItem{page: &page, mail: apigen.OrgMail{
			Id: n.ID, Org: n.Org.String(), OrgName: n.OrgName, Sender: n.By, SenderName: n.ByName,
			Subject: subject, Body: body, SentAt: n.At,
		}})
	}
	return out, nil
}

// noticeText is what an inbox item on a Cowork page says: its subject,
// and one line that links the page.
func noticeText(n document.Notice) (subject, body string) {
	title := n.Title
	if title == "" {
		title = "Untitled"
	}
	link := document.LinkTo(title, n.Page)
	switch n.Kind {
	case document.NoticeMentioned:
		return "You are mentioned in " + title, n.ByName + " mentioned you in " + link + "."
	case document.NoticeAssigned:
		return "You are named on " + title, n.ByName + " named you on " + link + "."
	case document.NoticeDone:
		return title + " is done", n.ByName + " finished " + link + "."
	default:
		return title + " is in review", n.ByName + " put " + link + " in review."
	}
}
