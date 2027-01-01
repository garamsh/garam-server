package api

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/accesslog"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/naming"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/staffaccess"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// garam's staff read an organization's content by the routes here alone
// (ADR-0479 decision 11). They are garam-server's own and not in the
// contract, all GET, and [Server.staffMay] decides each.

// StaffDocuments is what staff read of pages.
type StaffDocuments interface {
	// ReachedBy answers those of things that the page id is shared with.
	ReachedBy(ctx context.Context, org grn.GRN, id string, things []string) ([]string, error)
	// ReachedPages answers the pages thing is shared with, by ID.
	ReachedPages(ctx context.Context, org, thing grn.GRN, after string, most int) ([]document.ReachedPage, error)
	Node(ctx context.Context, org grn.GRN, id string) (document.Node, error)
	// KeptComments answers comments in their order, how many did not
	// open, and the number to go on after.
	KeptComments(ctx context.Context, org grn.GRN, id string, after int64, most int) ([]document.KeptComment, int, int64, error)
	File(ctx context.Context, org grn.GRN, id, reach string, version int) (document.File, error)
}

// StaffTasks writes one task as a company's file has it.
type StaffTasks interface {
	WriteTask(ctx context.Context, org grn.GRN, id string, w orgexport.Writer) error
}

// BotSettings writes what a company's file has of one bot.
type BotSettings interface {
	WriteBot(ctx context.Context, org, bot grn.GRN, w orgexport.Writer) error
}

// ShownRuns answers the runs of a bot that a viewer is listed, the latest
// first.
type ShownRuns interface {
	Shown(ctx context.Context, q botrun.ShownQuery) ([]botrun.Shown, error)
}

// StaffReading is what garam's staff read by. What reads content does it
// over connections that only read.
type StaffReading struct {
	// Readers are the accounts that are staff.
	Readers   []grn.GRN
	Readings  staffaccess.Readings
	Documents StaffDocuments
	Tasks     StaffTasks
	Bots      []BotSettings
	Runs      ShownRuns
	// Records is the access log, of which staff read what a bot did.
	Records accesslog.Store
}

// WithStaffReading serves the routes garam's staff read by. Without it
// they do not exist.
func (s *Server) WithStaffReading(reading StaffReading) *Server {
	s.staffReading = &reading
	return s
}

// MountStaff puts the routes staff read by on mux, each under
// middlewares, of which the last is the outermost.
func (s *Server) MountStaff(mux *http.ServeMux, middlewares ...func(http.Handler) http.Handler) {
	if s.staffReading == nil {
		return
	}
	for _, route := range staffRoutes {
		var h http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.serveStaff(w, r, route) })
		for _, m := range middlewares {
			h = m(h)
		}
		// Under every method: [Server.staffMay] answers any but GET as a
		// path that is not there, where the mux would say which are.
		mux.Handle(route.path, h)
	}
}

// staffPage is how many things one list names.
const staffPage = 100

var (
	errStaffAfter = errorx.New(errorx.KindInvalidArgument, "after is what the page before answered as next")
	// errStaffNameless refuses a member of staff whose line would name
	// nobody.
	errStaffNameless = errorx.New(errorx.KindFailedPrecondition, "garam's staff read under a name: set one in the account")
)

// staffRoute is one route staff read by.
type staffRoute struct {
	path string
	// want answers which of what is open lets the request read, nil where
	// nothing does.
	want func(s *Server, r *http.Request, org grn.GRN, open []staffaccess.Opened) (*staffaccess.Opened, error)
	// read reads what is answered, and writes nothing.
	read func(s *Server, r *http.Request, may staffReader) (staffAnswer, error)
}

// staffReader is a member of staff who may read what a request asks for.
type staffReader struct {
	org, staff grn.GRN
	name       string
	// by is what lets them, and open all that is open to them there.
	by   staffaccess.Opened
	open []staffaccess.Opened
}

// staffAnswer is what a route answers, which waits for its lines.
type staffAnswer struct {
	lines []staffaccess.Line
	body  any
	// file is sent in place of body.
	file *document.File
}

func (m staffReader) line(grant string, item grn.GRN, kind string, listed *int) staffaccess.Line {
	return staffaccess.Line{Org: m.org, Grant: grant, Staff: m.staff, Name: m.name, Item: item, Kind: kind, Listed: listed}
}

// one is the answer of body, which is item, a thing of kind.
func (m staffReader) one(kind string, item grn.GRN, body any) staffAnswer {
	return staffAnswer{lines: []staffaccess.Line{m.line(m.by.Grant, item, kind, nil)}, body: body}
}

// list is the answer of body, which names listed things of item.
func (m staffReader) list(kind string, item grn.GRN, listed int, body any) staffAnswer {
	return staffAnswer{lines: []staffaccess.Line{m.line(m.by.Grant, item, kind, &listed)}, body: body}
}

var staffRoutes = []staffRoute{
	{"/v1/staff/orgs/{org}/access", wantAnything, readStaffAccess},
	{"/v1/staff/orgs/{org}/groups/{thing}/documents", wantOf(staffaccess.Documents, org.ServiceTypeGroup), readStaffDocuments},
	{"/v1/staff/orgs/{org}/projects/{thing}/documents", wantOf(staffaccess.Documents, org.ServiceTypeProject), readStaffDocuments},
	{"/v1/staff/orgs/{org}/documents/{document}", wantDocument, readStaffDocument},
	{"/v1/staff/orgs/{org}/documents/{document}/comments", wantDocument, readStaffComments},
	{"/v1/staff/orgs/{org}/documents/{document}/file", wantDocument, readStaffFile},
	{"/v1/staff/orgs/{org}/tasks/{task}", wantTask, readStaffTask},
	{"/v1/staff/orgs/{org}/groups/{thing}/bots", wantOf(staffaccess.Bots, org.ServiceTypeGroup), readStaffBots},
	{"/v1/staff/orgs/{org}/projects/{thing}/bots", wantOf(staffaccess.Bots, org.ServiceTypeProject), readStaffBots},
	{"/v1/staff/orgs/{org}/bots/{bot}", wantBot, readStaffBot},
	{"/v1/staff/orgs/{org}/bots/{bot}/runs", wantBot, readStaffRuns},
	{"/v1/staff/orgs/{org}/bots/{bot}/records", wantBot, readStaffRecords},
}

// staffMay is the one function that decides what staff read: that the
// caller is staff, in a browser, signed in within 12 hours, and that a
// grant of an owner opens what the request asks for now. Every refusal is
// answered as a path that does not exist is, so that it says nothing of
// what is there. No policy is asked and nothing is remembered.
func (s *Server) staffMay(r *http.Request, route staffRoute) (staffReader, error) {
	if site := r.Header.Get("Sec-Fetch-Site"); r.Method != http.MethodGet || site != "" && site != "same-origin" && site != "none" {
		// A link on another page brings the cookie along, and the company
		// would be told of a read nobody made.
		return staffReader{}, errNoRoute
	}
	if _, bearer, _ := presentedSession(r); bearer {
		return staffReader{}, errNoRoute
	}
	current, err := s.currentSession(r)
	if err != nil {
		if errorx.IsKind(err, errorx.KindUnavailable) || errorx.IsKind(err, errorx.KindInternal) {
			return staffReader{}, err
		}
		return staffReader{}, errNoRoute
	}
	if current.session.Kind != authn.SessionBrowser || time.Since(current.session.SignedInAt) > staffaccess.SignedInWithin ||
		!slices.Contains(s.staffReading.Readers, current.user.GRN) {
		return staffReader{}, errNoRoute
	}
	out := staffReader{org: orgGRN(r.PathValue("org")), staff: current.user.GRN, name: naming.OfPerson(current.user.Nickname)}
	if out.open, err = s.staffReading.Readings.Opened(r.Context(), out.org); err != nil {
		return staffReader{}, err
	}
	by, err := route.want(s, r, out.org, out.open)
	if err != nil {
		return staffReader{}, hidden(err)
	}
	if by == nil {
		return staffReader{}, errNoRoute
	}
	if out.name == "" {
		return staffReader{}, errStaffNameless
	}
	out.by = *by
	return out, nil
}

// hidden is err, where it says that something is not there or that its
// name is none as a path that does not exist.
func hidden(err error) error {
	if errorx.IsKind(err, errorx.KindNotFound) || errorx.IsKind(err, errorx.KindInvalidArgument) {
		return errNoRoute
	}
	return err
}

// serveStaff answers one request of staff. The line of an answer is
// committed before the first byte of it, and where it cannot be, nothing
// is answered.
func (s *Server) serveStaff(w http.ResponseWriter, r *http.Request, route staffRoute) {
	may, err := s.staffMay(r, route)
	if err != nil {
		writeError(w, err)
		return
	}
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "private, no-store")
	answer, err := route.read(s, r, may)
	if err != nil {
		if errorx.IsKind(err, errorx.KindNotFound) {
			err = errNoRoute
		}
		writeError(w, err)
		return
	}
	if answer.file != nil {
		// One piece of it is in memory at a time, as of a page's file.
		release, err := s.cowork.HoldPiece(document.Receiving, may.org, may.staff.String(), may.staff.String())
		if err != nil {
			writeError(w, err)
			return
		}
		defer release()
	}
	for _, line := range answer.lines {
		err := s.staffReading.Readings.Keep(r.Context(), line)
		if errors.Is(err, staffaccess.ErrNotFound) {
			err = errNoRoute
		} else if err != nil {
			err = errorx.Wrap(err, "keep what a member of garam's staff is answered", errorx.KindInternal)
		}
		if err != nil {
			writeError(w, err)
			return
		}
	}
	if answer.file == nil {
		writeJSON(w, http.StatusOK, answer.body)
		return
	}
	f := answer.file
	sendPieces(w, f.Size, func() {
		h.Set("Content-Type", servedType(f.MediaType))
		h.Set("Content-Length", strconv.FormatInt(f.Size, 10))
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
	}, s.staffPieces(r, route, may.by.Grant, f))
}

// staffPieces are the pieces of f, before each of which the request is
// decided again: one of a grant that ended is cut within a piece. Where
// another grant than the one named by the last line lets it go on, that
// has a line of its own first.
func (s *Server) staffPieces(r *http.Request, route staffRoute, grant string, f *document.File) iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {
		for from := int64(0); from < f.Size; from += cowork.PieceSize {
			may, err := s.staffMay(r, route)
			if err == nil && may.by.Grant != grant {
				grant = may.by.Grant
				err = s.staffReading.Readings.Keep(r.Context(), may.line(grant, may.document(r), staffaccess.KindFile, nil))
			}
			if err != nil {
				yield(nil, err)
				return
			}
			for data, err := range f.Read(r.Context(), from, min(from+cowork.PieceSize, f.Size)-1) {
				if !yield(data, err) || err != nil {
					return
				}
			}
		}
	}
}

func wantAnything(_ *Server, _ *http.Request, _ grn.GRN, open []staffaccess.Opened) (*staffaccess.Opened, error) {
	if len(open) == 0 {
		return nil, nil
	}
	return &open[0], nil
}

// openedFor is the first of open that opens thing for what.
func openedFor(open []staffaccess.Opened, what staffaccess.Opens, thing func(grn.GRN) bool) *staffaccess.Opened {
	i := slices.IndexFunc(open, func(o staffaccess.Opened) bool { return o.Opens == what && thing(o.Thing) })
	if i < 0 {
		return nil
	}
	return &open[i]
}

// wantOf wants what of the team or the project that the path names.
func wantOf(what staffaccess.Opens, serviceType string) func(*Server, *http.Request, grn.GRN, []staffaccess.Opened) (*staffaccess.Opened, error) {
	return func(_ *Server, r *http.Request, orgGRN grn.GRN, open []staffaccess.Opened) (*staffaccess.Opened, error) {
		asked := grn.New(orgGRN.Identifier, serviceType, r.PathValue("thing"))
		return openedFor(open, what, func(g grn.GRN) bool { return g == asked }), nil
	}
}

// through is the first of open that opens what of a thing among those
// that of answers, of the teams and projects open for it.
func through(open []staffaccess.Opened, what staffaccess.Opens, of func(things []string) ([]string, error)) (*staffaccess.Opened, error) {
	var things []string
	for _, o := range open {
		if o.Opens == what {
			things = append(things, o.Thing.String())
		}
	}
	if len(things) == 0 {
		return nil, nil
	}
	by, err := of(things)
	if err != nil {
		return nil, err
	}
	return openedFor(open, what, func(g grn.GRN) bool { return slices.Contains(by, g.String()) }), nil
}

func wantDocument(s *Server, r *http.Request, orgGRN grn.GRN, open []staffaccess.Opened) (*staffaccess.Opened, error) {
	// A page has one name, by which its line is found again.
	if id, err := uuid.Parse(r.PathValue("document")); err != nil || id.String() != r.PathValue("document") {
		return nil, nil
	}
	return through(open, staffaccess.Documents, func(things []string) ([]string, error) {
		return s.staffReading.Documents.ReachedBy(r.Context(), orgGRN, r.PathValue("document"), things)
	})
}

func wantBot(s *Server, r *http.Request, orgGRN grn.GRN, open []staffaccess.Opened) (*staffaccess.Opened, error) {
	return through(open, staffaccess.Bots, func(things []string) ([]string, error) {
		return s.staffReading.Readings.BotStandsIn(r.Context(), orgGRN, staffBot(r, orgGRN), things)
	})
}

// staffBot is the bot the path names.
func staffBot(r *http.Request, orgGRN grn.GRN) grn.GRN {
	return grn.New(orgGRN.Identifier, botrecord.ServiceType, r.PathValue("bot"))
}

func wantTask(_ *Server, r *http.Request, orgGRN grn.GRN, open []staffaccess.Opened) (*staffaccess.Opened, error) {
	asked := grn.New(orgGRN.Identifier, "task", r.PathValue("task"))
	return openedFor(open, staffaccess.Task, func(g grn.GRN) bool { return g == asked }), nil
}

// staffOpened is a thing that is open to staff.
type staffOpened struct {
	Thing  string            `json:"thing"`
	Name   string            `json:"name,omitempty"`
	Opens  staffaccess.Opens `json:"opens"`
	Grant  string            `json:"grant"`
	EndsAt time.Time         `json:"endsAt"`
}

func readStaffAccess(_ *Server, _ *http.Request, may staffReader) (staffAnswer, error) {
	out := make([]staffOpened, len(may.open))
	named := map[string]int{}
	var grants []string
	for i, o := range may.open {
		out[i] = staffOpened{Thing: o.Thing.String(), Name: o.Name, Opens: o.Opens, Grant: o.Grant, EndsAt: o.EndsAt.UTC()}
		if named[o.Grant] == 0 {
			grants = append(grants, o.Grant)
		}
		named[o.Grant]++
	}
	answer := staffAnswer{body: map[string]any{"open": out}}
	for _, g := range grants {
		n := named[g]
		answer.lines = append(answer.lines, may.line(g, may.org, staffaccess.KindAccess, &n))
	}
	return answer, nil
}

type staffDocument struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
}

func readStaffDocuments(s *Server, r *http.Request, may staffReader) (staffAnswer, error) {
	pages, err := s.staffReading.Documents.ReachedPages(r.Context(), may.org, may.by.Thing, r.URL.Query().Get("after"), staffPage)
	if err != nil {
		if errorx.IsKind(err, errorx.KindNotFound) {
			err = errStaffAfter
		}
		return staffAnswer{}, err
	}
	out := struct {
		Documents []staffDocument `json:"documents"`
		Next      string          `json:"next,omitempty"`
	}{Documents: make([]staffDocument, len(pages))}
	for i, p := range pages {
		out.Documents[i] = staffDocument{ID: p.ID, Kind: string(p.Kind), Title: p.Title}
	}
	if len(pages) == staffPage {
		out.Next = pages[staffPage-1].ID
	}
	return may.list(staffaccess.KindDocuments, may.by.Thing, len(pages), out), nil
}

type staffFile struct {
	Name      string `json:"name"`
	MediaType string `json:"mediaType"`
	Size      int    `json:"size"`
}

// staffPageSaid is a page as staff read one. What it links is named by
// its ID, which is asked for by itself.
type staffPageSaid struct {
	staffDocument
	// Text is a page's as Markdown, and another kind's as it is kept.
	Text      string              `json:"text"`
	Values    document.Properties `json:"values"`
	Sheet     *cowork.Sheet       `json:"sheet,omitempty"`
	Links     []string            `json:"links"`
	File      *staffFile          `json:"file,omitempty"`
	Author    string              `json:"author"`
	Editor    string              `json:"editor"`
	CreatedAt time.Time           `json:"createdAt"`
	ChangedAt time.Time           `json:"changedAt"`
}

func (m staffReader) document(r *http.Request) grn.GRN {
	return grn.New(m.org.Identifier, "document", r.PathValue("document"))
}

func readStaffDocument(s *Server, r *http.Request, may staffReader) (staffAnswer, error) {
	n, err := s.staffReading.Documents.Node(r.Context(), may.org, r.PathValue("document"))
	if err != nil {
		return staffAnswer{}, err
	}
	out := staffPageSaid{
		staffDocument: staffDocument{ID: n.ID, Kind: string(n.Kind), Title: n.Title}, Text: n.Body, Values: n.Properties, Sheet: n.Sheet,
		Links: append([]string{}, n.Links...), Author: n.Author, Editor: n.Editor, CreatedAt: n.CreatedAt.UTC(), ChangedAt: n.ChangedAt.UTC(),
	}
	if n.Kind == document.NodePage {
		text, _, _, err := document.Export(n.Title, n.Body, document.ExportMarkdown)
		if err != nil {
			return staffAnswer{}, err
		}
		out.Text = string(text)
	}
	if n.File != nil {
		out.File = &staffFile{Name: n.File.Name, MediaType: n.File.MediaType, Size: n.File.Bytes}
	}
	return may.one(staffaccess.KindDocument, may.document(r), out), nil
}

func readStaffComments(s *Server, r *http.Request, may staffReader) (staffAnswer, error) {
	after := int64(0)
	if asked := r.URL.Query().Get("after"); asked != "" {
		var err error
		if after, err = strconv.ParseInt(asked, 10, 64); err != nil || after < 1 {
			return staffAnswer{}, errStaffAfter
		}
	}
	comments, shut, next, err := s.staffReading.Documents.KeptComments(r.Context(), may.org, r.PathValue("document"), after, staffPage)
	if err != nil {
		return staffAnswer{}, err
	}
	out := struct {
		Comments []document.KeptComment `json:"comments"`
		// Unreadable is how many did not open.
		Unreadable int    `json:"unreadable,omitempty"`
		Next       string `json:"next,omitempty"`
	}{Comments: append([]document.KeptComment{}, comments...), Unreadable: shut}
	if next > 0 {
		out.Next = strconv.FormatInt(next, 10)
	}
	return may.list(staffaccess.KindComments, may.document(r), len(comments), out), nil
}

func readStaffFile(s *Server, r *http.Request, may staffReader) (staffAnswer, error) {
	f, err := s.staffReading.Documents.File(r.Context(), may.org, r.PathValue("document"), "", 0)
	if err != nil {
		return staffAnswer{}, err
	}
	answer := may.one(staffaccess.KindFile, may.document(r), nil)
	answer.file = &f
	return answer, nil
}

func readStaffTask(s *Server, r *http.Request, may staffReader) (staffAnswer, error) {
	var w orgexport.Collected
	if err := s.staffReading.Tasks.WriteTask(r.Context(), may.org, may.by.Thing.Identifier, &w); err != nil {
		return staffAnswer{}, err
	}
	said, opened, err := w.Only()
	if err != nil {
		return staffAnswer{}, err
	}
	if !opened {
		return staffAnswer{}, errorx.New(errorx.KindInternal, "a task does not open")
	}
	out := struct {
		Task json.RawMessage `json:"task"`
		// Unreadable is how many things in it did not open.
		Unreadable int `json:"unreadable,omitempty"`
	}{Task: said, Unreadable: len(w.Passed)}
	return may.one(staffaccess.KindTask, may.by.Thing, out), nil
}
