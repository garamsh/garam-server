package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	rules "github.com/garamsh/garam/lib/task"
)

// The rows of the Inbox of what a service told (garam ADR-0475 decisions
// 9 and 12). A row is a number, a kind and a link: what it says is read
// from the link as the list is, by the reader's own right.

const commentLocator = "comment="

// eventWords is what was read of the things the rows of events link, by
// one reader.
type eventWords struct {
	// state is how each thing stands, by its ID. One not named is
	// hidden.
	state    map[string]apigen.LinkPreviewState
	pages    map[string]orgservice.Preview
	comments map[string]orgservice.Comment
	sharers  map[string]string
	// unlined are the comments whose words are not this viewer's: of a
	// copy that is a bot's alone, read in the bot's Inbox by its owner.
	unlined map[string]bool
}

// ids are those an event row names as having done something.
func (w eventWords) ids() []string {
	out := make([]string, 0, len(w.comments)+len(w.sharers))
	for _, c := range w.comments {
		out = append(out, c.By)
	}
	for _, by := range w.sharers {
		out = append(out, by)
	}
	return out
}

// eventLinkID is the ID of the thing a group of events links.
func eventLinkID(g task.InboxGroup) string { return g.Key() }

// readEvents reads what the rows of events among groups link, as c may
// read it now: a page the policy service lets c read, and a copy c owns
// or it is shared with.
func (s *Server) readEvents(r *http.Request, c *caller, groups []task.InboxGroup, viewer grn.GRN) (eventWords, error) {
	w := eventWords{state: map[string]apigen.LinkPreviewState{}}
	var ids, comments, shared []string
	for _, g := range groups {
		if !slices.ContainsFunc(g.Rows, func(r task.InboxRow) bool { return r.Event != nil }) {
			continue
		}
		id := eventLinkID(g)
		ids = append(ids, id)
		for _, row := range g.Rows {
			if of, ok := strings.CutPrefix(row.Event.Locator, commentLocator); ok {
				comments = append(comments, of)
			}
			if row.Event.Kind == orgservice.Shared {
				shared = append(shared, id)
			}
		}
	}
	if len(ids) == 0 {
		return w, nil
	}
	all := func(state apigen.LinkPreviewState) eventWords {
		for _, id := range ids {
			w.state[id] = state
		}
		return w
	}
	if !c.org.IsZero() {
		off, err := s.coworkOff(r.Context(), c.org)
		if err != nil || off {
			return all(apigen.LinkPreviewOff), err
		}
	}
	// A page's words are no token's without the scope to read them.
	// An owner reading their bot's Inbox does so by their session, which
	// no scope holds.
	session := !delegatedPresented(r) && !botCredentialPresented(r)
	byOwner := session && !c.user.OnBehalfOf.IsZero()
	if !byOwner && requireNamedScope(r, c, org.ActionDocumentRead) != nil {
		return w, nil
	}
	service := s.reached[orgservice.Cowork]
	if service == nil {
		return all(apigen.LinkPreviewUnavailable), nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), previewWait)
	defer cancel()
	unread := func(err error) eventWords {
		slog.WarnContext(r.Context(), "the words of events are not read",
			slog.String("error", errorx.Wrap(err, "read events", errorx.KindUnavailable).Error()))
		return all(apigen.LinkPreviewUnavailable)
	}
	var err error
	if c.org.IsZero() {
		if w.pages, err = service.CopyPreviews(ctx, c.user.GRN.String(), ids); err != nil {
			return unread(err), nil
		}
	} else {
		if w.pages, err = service.Previews(ctx, c.org, ids); err != nil {
			return unread(err), nil
		}
		found := make([]string, 0, len(w.pages))
		for id := range w.pages {
			found = append(found, id)
		}
		may, err := visible(s, r, c, org.ActionDocumentRead, found, func(id string) grn.GRN {
			return docOf(c.org, id)
		})
		if err != nil {
			return w, err
		}
		for _, id := range found {
			if !slices.Contains(may, id) {
				delete(w.pages, id)
			}
		}
	}
	for id, p := range w.pages {
		w.state[id] = apigen.LinkPreviewRead
		if p.Unreadable {
			w.state[id] = apigen.LinkPreviewUnavailable
		}
	}
	if w.comments, err = service.SaidComments(ctx, c.org, comments); err != nil {
		return unread(err), nil
	}
	// A comment of a thing the reader may not read says nothing.
	for id, said := range w.comments {
		if w.state[said.On] != apigen.LinkPreviewRead {
			delete(w.comments, id)
		}
	}
	if c.org.IsZero() && !viewer.IsZero() && viewer != c.user.GRN && len(w.comments) > 0 {
		theirs, err := service.CopyPreviews(ctx, viewer.String(), ids)
		if err != nil {
			return unread(err), nil
		}
		w.unlined = map[string]bool{}
		for id, said := range w.comments {
			if _, ok := theirs[said.On]; !ok {
				w.unlined[id] = true
			}
		}
	}
	readable := slices.DeleteFunc(shared, func(id string) bool { return w.state[id] != apigen.LinkPreviewRead })
	if w.sharers, err = service.Sharers(ctx, c.user.GRN.String(), readable); err != nil {
		return unread(err), nil
	}
	return w, nil
}

// event is one row of a group of events.
func (v inboxViewing) event(g task.InboxGroup, row task.InboxRow, w eventWords) inboxDrawn {
	id := eventLinkID(g)
	kind := apigen.InboxEventKind(row.Event.Kind)
	out := apigen.InboxRow{
		Id: row.ID, At: row.At, Kind: apigen.InboxEvent, Link: g.Link,
		Of:   apigen.InboxSubject{Type: apigen.InboxOfEvent, Id: row.OfID, Event: &kind},
		Turn: apigen.InboxTurnNone, Reply: apigen.InboxReplyNone, Preview: apigen.LinkPreviewHidden,
		Read: row.Read, Done: row.Done, Later: row.Later,
	}
	if v.org != "" {
		out.Org, out.OrgName = &v.org, &v.orgName
	}
	comment, isComment := strings.CutPrefix(row.Event.Locator, commentLocator)
	if row.Event.Locator != "" {
		out.Link = g.Link + "#" + row.Event.Locator
	}
	if state, ok := w.state[id]; ok {
		out.Preview = state
	}
	if out.Preview != apigen.LinkPreviewRead {
		return inboxDrawn{InboxRow: out, untold: true}
	}
	page := w.pages[id]
	out.Title = &page.Title
	drawn := inboxDrawn{outside: page.Outside}
	switch row.Event.Kind {
	case orgservice.Shared:
		out.From = v.sender(w.sharers[id])
	default:
		out.Reply = apigen.InboxReplyPage
	}
	if isComment {
		said, there := w.comments[comment]
		switch {
		case !there || said.Deleted:
			out.Deleted = true
		case said.Unreadable:
			out.Preview, out.Title, out.Reply = apigen.LinkPreviewUnavailable, nil, apigen.InboxReplyNone
			drawn.untold = true
		default:
			mentioned := slices.Contains(rules.Mentions(said.Body), v.who)
			out.Of.Mentioned, out.From = &mentioned, v.sender(said.By)
			out.Edited = said.EditedAt != nil && said.EditedAt.After(row.At)
			if !w.unlined[comment] {
				out.Line = optional(inboxLine(said.Body))
			}
			drawn.outside = drawn.outside || said.Outside
		}
	}
	drawn.InboxRow = out
	return drawn
}

// AdmitEvent reports whether an event is still to be a row. A mention in
// a page's body and a share are written where the policy service is not
// asked, so it is asked here whether the reader may read the page, and,
// of a mention, whether the page still makes it. Every other event was
// asked before it was written.
func (s *Server) AdmitEvent(ctx context.Context, e orgservice.Event) (bool, error) {
	if !e.MustBeAsked() {
		return true, nil
	}
	service := s.reached[orgservice.Cowork]
	link, err := grn.Parse(e.Link)
	if service == nil || err != nil {
		return false, errorx.New(errorx.KindInternal, "an event cannot be asked about")
	}
	if e.Kind == orgservice.Mentioned {
		still, err := service.StillMentions(ctx, e.Org, link.Identifier, e.Reader)
		if err != nil || !still {
			return false, err
		}
	}
	q, ok, err := s.readerQuestion(ctx, e.Reader)
	if err != nil || !ok {
		return false, unanswered(err)
	}
	q.Action, q.Resource, q.Probe = org.ActionDocumentRead, link, true
	decisions, err := s.decisions.Evaluations(ctx, []policydecision.Question{q})
	if err != nil {
		return false, unanswered(errorx.Wrap(err, "policy decision"))
	}
	return decisions[0].Allowed, nil
}

// unanswered marks err as [orgservice.ErrUnanswered] where nothing
// answered.
func unanswered(err error) error {
	if errorx.IsKind(err, errorx.KindUnavailable) || errorx.IsKind(err, errorx.KindDeadlineExceeded) ||
		errors.Is(err, context.DeadlineExceeded) {
		return errors.Join(orgservice.ErrUnanswered, err)
	}
	return err
}
