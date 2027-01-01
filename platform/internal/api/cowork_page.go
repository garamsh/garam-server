package api

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The page operations of Cowork (ADR-0356, ADR-0363): every node is a
// page, addressed by its ID, under a parent at a position, with the
// sheet that says what its children have.

// documentAction is the action a role's strongest permission asks.
var documentActions = map[cowork.Action]string{
	cowork.ActionRead: org.ActionDocumentRead, cowork.ActionComment: org.ActionDocumentComment,
	cowork.ActionWrite: org.ActionDocumentWrite, cowork.ActionManage: org.ActionDocumentManage,
}

// pageFacts is what a page is shown with beside itself: what the caller
// may do with it, the sheet of the page above it, nil for none, and the
// state of its comments.
type pageFacts struct {
	access apigen.CoworkPageAccess
	parent *cowork.Sheet
	said   document.CommentsState
	// shared is a page shared with anybody but the caller.
	shared bool
}

// accessOf is what the caller may do with each page: the policy
// service's answer to the document actions on the page, as the role the
// strongest of them makes, and whether the page holds shares of its own
// (ADR-0363 decision 9), with the sheet of the page above it, which
// says what of its values it is shown with. A bot's delegated token
// holds no action its scope does not name, as mayOn holds it to: only
// the read is taken as given, the page being in the answer. Who may
// write is answered edit, whether they may comment or not, so the role
// never says less than a change of the page would be let do. The
// answers are asked in batches. A page the caller may no longer read
// has no role to answer and is not in the map: its access may be
// withdrawn between the question that listed it and this one. Nor is one
// a run of a bot is not given for its mark ([asGiven]).
func (s *Server) accessOf(r *http.Request, c *caller, nodes []document.Node) (map[string]pageFacts, error) {
	nodes, err := asGiven(s, r, nodes, markedNode)
	if err != nil {
		return nil, err
	}
	out := make(map[string]pageFacts, len(nodes))
	if len(nodes) == 0 {
		return out, nil
	}
	actions := cowork.RoleManage.Actions()
	per := len(actions)
	step := max(evaluationsPerCall/per, 1)
	for from := 0; from < len(nodes); from += step {
		chunk := nodes[from:min(from+step, len(nodes))]
		questions := make([]policydecision.Question, 0, len(chunk)*per)
		for _, n := range chunk {
			for _, act := range actions {
				q := partiesOf(c.user)
				q.Action, q.Resource, q.Probe = documentActions[act], docOf(c.org, n.ID), true
				questions = append(questions, q)
			}
		}
		decisions, err := s.decisions.Evaluations(r.Context(), questions)
		if err != nil {
			return nil, errorx.Wrap(err, "policy decision", errorx.KindUnavailable)
		}
		for i, n := range chunk {
			allowed := decisions[i*per : (i+1)*per]
			may := func(a cowork.Action) bool {
				inScope := !scoped(c.user) || a == cowork.ActionRead ||
					requireScope(c.user, documentActions[a]) == nil
				return inScope && allowed[slices.Index(actions, a)].Allowed
			}
			role, reads := cowork.RoleFrom(func(a cowork.Action) bool {
				return may(a) || a == cowork.ActionComment && may(cowork.ActionWrite)
			})
			if !reads {
				continue
			}
			out[n.ID] = pageFacts{access: apigen.CoworkPageAccess{Role: apigen.CoworkShareRole(role)}}
		}
	}
	ids := make([]string, len(nodes))
	var parents []string
	for i, n := range nodes {
		ids[i] = n.ID
		if n.Parent != "" && !slices.Contains(parents, n.Parent) {
			parents = append(parents, n.Parent)
		}
	}
	sheets, err := s.cowork.ParentSheets(r.Context(), c.org, parents)
	if err != nil {
		return nil, err
	}
	own, err := s.cowork.Own(r.Context(), c.org, c.user.GRN.String(), ids)
	if err != nil {
		return nil, err
	}
	said, err := s.cowork.CommentsStates(r.Context(), c.org, ids)
	if err != nil {
		return nil, err
	}
	for _, n := range nodes {
		a, reads := out[n.ID]
		if !reads {
			continue
		}
		a.access.Own, a.shared, a.parent, a.said = own[n.ID].Access, own[n.ID].Shared, sheets[n.Parent], said[n.ID]
		out[n.ID] = a
	}
	return out, nil
}

// accessOn is accessOf of one page, refused as no such page where the
// caller may no longer read it.
func (s *Server) accessOn(r *http.Request, c *caller, n document.Node) (pageFacts, error) {
	a, err := s.accessOf(r, c, []document.Node{n})
	if err != nil {
		return pageFacts{}, err
	}
	facts, reads := a[n.ID]
	if !reads {
		return pageFacts{}, document.ErrUnknownNode
	}
	return facts, nil
}

// visible is the pages the caller may read: the policy service's
// answer to document.read on each page, asked in batches. A page the
// caller has no share on, and no role over, is left out of every list,
// and so is one that is not of the errand the request is made under,
// whose run has read all that are not.
func (s *Server) visible(r *http.Request, c *caller) document.Visible {
	may := s.mayList(r, c)
	return func(ctx context.Context, pages []document.Node) ([]document.Node, error) {
		shown, err := may(ctx, pages)
		if err != nil {
			return nil, err
		}
		return shown, s.keepAnswered(r.WithContext(ctx), c, shown)
	}
}

// mayList is visible of pages of which some may not be answered.
// Whoever answers them keeps those first (keepAnswered).
func (s *Server) mayList(r *http.Request, c *caller) document.Visible {
	return func(ctx context.Context, pages []document.Node) ([]document.Node, error) {
		shown, err := visible(s, r.WithContext(ctx), c, org.ActionDocumentRead, pages, func(n document.Node) grn.GRN {
			return docOf(c.org, n.ID)
		})
		if err != nil || c.user.Errand == nil {
			return notMarked(r, shown), err
		}
		return s.ofErrand(r.WithContext(ctx), c, shown)
	}
}

// convert carries a value across two types that spell it the same in
// JSON, as the API's sheet and the library's are.
func convert[To any](from any) (To, error) {
	var to To
	raw, err := json.Marshal(from)
	if err != nil {
		return to, errorx.Wrap(err, "encode the value", errorx.KindInternal)
	}
	if err := json.Unmarshal(raw, &to); err != nil {
		return to, errorx.Wrap(err, "the value is not well formed", errorx.KindInvalidArgument)
	}
	return to, nil
}

func sheetToAPI(sheet cowork.Sheet) apigen.CoworkSheet {
	out, err := convert[apigen.CoworkSheet](sheet)
	if err != nil {
		return apigen.CoworkSheet{Properties: []apigen.CoworkPropertyDefinition{}, Views: []apigen.CoworkPageView{}, OwnProperties: &[]apigen.CoworkPropertyDefinition{}}
	}
	if out.Properties == nil {
		out.Properties = []apigen.CoworkPropertyDefinition{}
	}
	if out.Views == nil {
		out.Views = []apigen.CoworkPageView{}
	}
	// Always answered, so a screen knows this server keeps them
	// (garam ADR-0409).
	if out.OwnProperties == nil {
		out.OwnProperties = &[]apigen.CoworkPropertyDefinition{}
	}
	// A view's filter and sort are lists the spec requires, empty where
	// the view has none, and never null.
	for i := range out.Views {
		if out.Views[i].Filter == nil {
			out.Views[i].Filter = []apigen.CoworkCondition{}
		}
		if out.Views[i].Sort == nil {
			out.Views[i].Sort = []apigen.CoworkSortKey{}
		}
	}
	return out
}

// sheetFromAPI refuses a sheet that names the folder mark both ways and
// differs, which reading it as JSON would settle without a word.
func sheetFromAPI(sheet apigen.CoworkSheet) (cowork.Sheet, error) {
	if _, err := cowork.Mark(sheet.Folder, sheet.Drawer); err != nil {
		return cowork.Sheet{}, err
	}
	return convert[cowork.Sheet](sheet)
}

// asNamed is err as a request is answered that named the folder mark
// folder, drawer, both or neither: one that said drawer alone is from
// before ADR-0439 and reads that name's code.
func asNamed(err error, folder, drawer *bool) error {
	if folder == nil && drawer != nil {
		return cowork.UnderOldName(err)
	}
	return err
}

func propertyValues(p document.Properties) apigen.CoworkPropertyValues {
	out := apigen.CoworkPropertyValues{}
	for id, raw := range p {
		out[id] = raw
	}
	return out
}

// propertiesFromAPI keeps values as the JSON they were sent in; the
// store reads each as its property's kind.
func propertiesFromAPI(p *apigen.CoworkPropertyValues) (document.Properties, error) {
	if p == nil {
		return nil, nil
	}
	out := make(document.Properties, len(*p))
	for id, v := range *p {
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, errorx.Wrap(err, "a property value", errorx.KindInvalidArgument)
		}
		out[id] = raw
	}
	return out, nil
}

// pageToAPI shows a page; withBody leaves the body out, as a list does.
func pageToAPI(n document.Node, a pageFacts, withBody bool) apigen.CoworkPage {
	out := apigen.CoworkPage{
		Id: n.ID, Parent: optional(n.Parent), Position: n.Position, Title: n.Title, Kind: apigen.CoworkPageKind(n.Kind),
		Properties: propertyValues(document.Shown(a.parent, n.Sheet, n.Properties)), Sheet: sheetToAPI(n.SheetOf()), Access: a.access, TrashedAt: n.TrashedAt,
		Author: n.Author, Editor: n.Editor, Version: n.Version, Size: n.Size, CreatedAt: n.CreatedAt, ChangedAt: n.ChangedAt,
		CommentsState: commentsStateToAPI(a.said), Outside: &n.Outside,
	}
	if n.Reserved != "" {
		r := apigen.CoworkPageReserved(n.Reserved)
		out.Reserved = &r
	}
	if withBody {
		body := n.Body
		out.Body = &body
	}
	if a.shared {
		out.Shared = &a.shared
	}
	out.File = coworkFileToAPI(n.File)
	if len(n.Runs) > 0 {
		runs := make([]apigen.CoworkRun, 0, len(n.Runs))
		for _, run := range n.Runs {
			runs = append(runs, apigen.CoworkRun{Bot: run.Bot, At: run.At, Outcome: apigen.CoworkRunOutcome(run.Outcome), Note: optional(run.Note)})
		}
		out.Runs = &runs
	}
	return out
}

// pagesToAPI shows the pages access holds; see accessOf for the others.
func pagesToAPI(nodes []document.Node, access map[string]pageFacts) []apigen.CoworkPage {
	out := make([]apigen.CoworkPage, 0, len(nodes))
	for _, n := range nodes {
		if a, reads := access[n.ID]; reads {
			out = append(out, pageToAPI(n, a, false))
		}
	}
	return out
}

func versionToPageAPI(v document.NodeVersion, withBody bool) apigen.CoworkPageVersion {
	kind := apigen.CoworkPageVersionKind(v.Kind)
	if !kind.Valid() {
		// What an editor's pushes made before versions were automatic.
		kind = apigen.CoworkPageVersionEdit
	}
	out := apigen.CoworkPageVersion{
		Version: v.Version, Kind: kind, Title: v.Title, Parent: optional(v.Parent), Name: optional(v.Name),
		Properties: propertyValues(v.Properties), Editor: v.Editor, Authors: v.Authors, At: v.At,
	}
	if len(v.On) > 0 {
		errands := make([]apigen.CoworkErrandAuthor, 0, len(v.On))
		for _, a := range v.On {
			errands = append(errands, apigen.CoworkErrandAuthor{Bot: errandBot(a.Bot, a.BotName, a.BotLook), For: coworkPerson(a.Owner, a.OwnerName)})
		}
		out.Errands = &errands
	}
	if len(v.Causes) > 0 {
		causes := make([]apigen.CoworkPageCause, 0, len(v.Causes))
		for _, c := range v.Causes {
			causes = append(causes, causeToAPI(c))
		}
		out.Causes = &causes
	}
	if v.Sheet != nil {
		sheet := sheetToAPI(*v.Sheet)
		out.Sheet = &sheet
	}
	if withBody {
		body := v.Body
		out.Body = &body
	}
	return out
}

func pageDraftFromAPI(body apigen.CoworkPageDraft) (document.NodeDraft, error) {
	props, err := propertiesFromAPI(body.Properties)
	if err != nil {
		return document.NodeDraft{}, err
	}
	d := document.NodeDraft{
		Parent: chatQuery(body.Parent), After: chatQuery(body.After), Title: chatQuery(body.Title), Body: body.Body,
		Properties: props,
	}
	if body.Kind != nil {
		d.Kind = document.NodeKind(*body.Kind)
	}
	mark, err := cowork.Mark(body.Folder, body.Drawer)
	if err != nil {
		return document.NodeDraft{}, err
	}
	if mark != nil && *mark {
		sheet := cowork.NewFolder()
		d.Sheet = &sheet
	}
	return d, nil
}

func pageChangeFromAPI(body apigen.CoworkPageChange) document.NodeChange {
	return document.NodeChange{Title: body.Title, Body: body.Body, Version: body.Version}
}

// withoutOf reads the two parameters that leave pages out of a list.
func withoutOf(tasks, files *bool) document.Without {
	return document.Without{Tasks: tasks != nil && *tasks, Files: files != nil && *files}
}

// readableChildren is one page of the children of parent that the
// caller may read, and the token of the next. It reads on past the ones
// they may not, so the token names the last page shown and never one
// they were not. Those it answers are read by the errand the request is
// made under.
func (s *Server) readableChildren(r *http.Request, c *caller, parent string, without document.Without, p listfilter.Page) ([]document.Node, *string, error) {
	f := p.Filter()
	after := document.Cursor{Position: f.After.Key, ID: f.After.ID}
	var kept []document.Node
	for {
		nodes, err := s.cowork.Children(r.Context(), c.org, parent, without, after, f.Limit)
		if err != nil {
			return nil, nil, err
		}
		shown, err := s.mayList(r, c)(r.Context(), nodes)
		if err != nil {
			return nil, nil, err
		}
		kept = append(kept, shown...)
		if len(nodes) < f.Limit || len(kept) >= f.Limit {
			break
		}
		last := nodes[len(nodes)-1]
		after = document.Cursor{Position: last.Position, ID: last.ID}
	}
	kept, next := listfilter.Cut(kept[:min(len(kept), f.Limit)], p, func(n document.Node) listfilter.Cursor {
		return listfilter.Cursor{Key: n.Position, ID: n.ID}
	})
	return kept, next, s.keepAnswered(r, c, kept)
}

// pageLister is who a list of pages is answered to: whoever reads the
// organization's, or a run of an errand, which lists what is under a
// page of its errand and nothing else.
func (s *Server) pageLister(r *http.Request, orgSlug apigen.Org, params apigen.ListCoworkPagesParams) (*caller, error) {
	c, err := s.coworkIn(r, orgSlug, s.actor)
	if err != nil {
		return nil, err
	}
	if c.user.Errand == nil {
		return c, s.authorize(r, c.org, c.user, org.ActionDocumentRead)
	}
	if chatQuery(params.Parent) == "" || params.Trashed != nil && *params.Trashed || params.Recent != nil && *params.Recent || params.Files != nil && *params.Files {
		return nil, identity.ErrInsufficientScope
	}
	return c, nil
}

// ListCoworkPages lists the children of a page, or the trash.
func (s *Server) ListCoworkPages(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListCoworkPagesParams) {
	c, err := s.pageLister(r, orgSlug, params)
	if err != nil {
		writeError(w, err)
		return
	}
	if params.Files != nil && *params.Files {
		s.listFilePages(w, r, c, params)
		return
	}
	if params.Recent != nil && *params.Recent {
		s.listRecentPages(w, r, c, params)
		return
	}
	if params.Trashed != nil && *params.Trashed {
		nodes, err := s.cowork.Trash(r.Context(), c.org)
		if err == nil {
			nodes, err = s.visible(r, c)(r.Context(), nodes)
		}
		if err != nil {
			writeError(w, err)
			return
		}
		a, err := s.accessOf(r, c, nodes)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, pageList(nodes, a, nil))
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, document.ChildrenPerPage)
	if err != nil {
		writeError(w, err)
		return
	}
	if parent := chatQuery(params.Parent); parent != "" {
		if err := s.mayOn(r, c, parent, org.ActionDocumentRead); err != nil {
			writeError(w, err)
			return
		}
	}
	nodes, next, err := s.readableChildren(r, c, chatQuery(params.Parent), withoutOf(params.WithoutTasks, params.WithoutFiles), p)
	if err != nil {
		writeError(w, err)
		return
	}
	a, err := s.accessOf(r, c, nodes)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pageList(nodes, a, next))
}

// CreateCoworkPage makes a page.
func (s *Server) CreateCoworkPage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.coworkMaker(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkPageDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if c.user.Errand != nil && !plainDraft(body) {
		writeError(w, identity.ErrInsufficientScope)
		return
	}
	body.Body = asWritten(c.user, body.Body)
	var d document.NodeDraft
	if body.TemplateOf != nil || body.FromTemplate != nil {
		d, err = s.templateDraft(r, c, body)
	} else {
		d, err = pageDraftFromAPI(body)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.mayUnder(r, c, d.Parent, org.ActionDocumentWrite); err != nil {
		writeError(w, err)
		return
	}
	if err := s.admitBot(r.Context(), c); err != nil {
		writeError(w, err)
		return
	}
	if err := s.namedDraft(r, c.org, &d); err != nil {
		writeError(w, err)
		return
	}
	ctx, raised := s.recording(r.Context())
	n, err := s.createPage(ctx, r, c, d)
	if err != nil {
		writeError(w, asNamed(err, body.Folder, body.Drawer))
		return
	}
	if err := s.awaitRaised(r.Context(), raised, c.org.String()); err != nil {
		writeError(w, err)
		return
	}
	s.writePage(w, r, c, http.StatusCreated, n, saidOf(d))
}

// createPage makes a page, shared with whoever its values give it to
// where they may not open it.
func (s *Server) createPage(ctx context.Context, r *http.Request, c *caller, d document.NodeDraft) (n document.Node, err error) {
	err = s.giving(r, c, d.Parent, assigneeIn(d.Properties), func(given document.Given) (err error) {
		d.Given = given
		return s.writes(r, c, d.Parent, func(to document.NodeStore, who string) error {
			n, err = to.CreateNode(ctx, c.org, who, d)
			return err
		})
	})
	return n, err
}

// writePage answers a page with its body and the caller's access, or
// what was sent of it to a caller who is told no more.
func (s *Server) writePage(w http.ResponseWriter, r *http.Request, c *caller, status int, n document.Node, x said) {
	if err := s.markLoaded(r, c.user, n.Outside); err != nil {
		writeError(w, err)
		return
	}
	told, err := s.tellsOf(r, c.user, n.Outside)
	if err != nil {
		writeError(w, err)
		return
	}
	if !told {
		writeJSON(w, status, x.page(n))
		return
	}
	a, err := s.accessOn(r, c, n)
	if err == nil {
		n.Body, err = s.asRead(r.Context(), c.user, c.org, n.ID, n.Body)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, status, pageToAPI(n, a, true))
}

// GetCoworkPage reads a page.
func (s *Server) GetCoworkPage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, err := s.coworkBotCallOn(r, orgSlug, org.ActionDocumentRead, id)
	if err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.Node(r.Context(), c.org, id)
	if err == nil {
		err = s.givenOne(r, n.Outside)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	s.writePage(w, r, c, http.StatusOK, n, said{})
}

// ChangeCoworkPage changes a page's title and body.
func (s *Server) ChangeCoworkPage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, err := s.coworkBotCallOn(r, orgSlug, org.ActionDocumentWrite, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkPageChange
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if body.Version < 1 {
		writeError(w, document.ErrVersion)
		return
	}
	sent := said{title: body.Title, body: body.Body}
	if body.Body, err = s.namedText(r, c.org, asWritten(c.user, body.Body)); err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.ChangeNode(r.Context(), c.org, c.user.GRN.String(), id, pageChangeFromAPI(body))
	if err != nil {
		writeError(w, err)
		return
	}
	s.writePage(w, r, c, http.StatusOK, n, sent)
}

// SetCoworkPageProperties sets or clears some of a page's values.
func (s *Server) SetCoworkPageProperties(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, err := s.coworkBotCallOn(r, orgSlug, org.ActionDocumentWrite, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkPropertyPatch
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if body.Version < 1 {
		writeError(w, document.ErrVersion)
		return
	}
	patch := make(map[string]json.RawMessage, len(body.Properties))
	for id, v := range body.Properties {
		raw, err := json.Marshal(v)
		if err != nil {
			writeError(w, errorx.Wrap(err, "a property value", errorx.KindInvalidArgument))
			return
		}
		patch[id] = raw
	}
	to, err := s.newAssignee(r, c, id, patch)
	if err != nil {
		writeError(w, err)
		return
	}
	ctx, raised := s.recording(r.Context())
	var n document.Node
	if err := s.giving(r, c, id, to, func(given document.Given) (err error) {
		n, err = s.cowork.AssignPage(ctx, c.org, c.user.GRN.String(), id, body.Version, patch, given)
		return err
	}); err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitRaised(r.Context(), raised, c.org.String()); err != nil {
		writeError(w, err)
		return
	}
	s.writePage(w, r, c, http.StatusOK, n, said{properties: patch})
}

// writableUnder is the pages under the page id that a change to its
// sheet would take a value from and the caller may write: the others
// keep the value, and nothing in the answer says there is one
// (ADR-0373). Each is with the reach it had before the caller was
// asked.
func (s *Server) writableUnder(r *http.Request, c *caller, id string, sheet func(cur *cowork.Sheet) cowork.Sheet) (map[string]string, error) {
	reach, err := s.cowork.Unfitted(r.Context(), c.org, id, sheet)
	if err != nil || len(reach) == 0 {
		return nil, err
	}
	ids, err := visible(s, r, c, org.ActionDocumentWrite, slices.Sorted(maps.Keys(reach)),
		func(id string) grn.GRN { return docOf(c.org, id) })
	if err != nil {
		return nil, err
	}
	writable := make(map[string]string, len(ids))
	for _, id := range ids {
		writable[id] = reach[id]
	}
	return writable, nil
}

// ChangeCoworkPageSheet replaces what a page says of its children.
func (s *Server) ChangeCoworkPageSheet(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, err := s.coworkBotCallOn(r, orgSlug, org.ActionDocumentWrite, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkSheetChange
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	sheet, err := sheetFromAPI(body.Sheet)
	if err != nil {
		writeError(w, err)
		return
	}
	writable, err := s.writableUnder(r, c, id, func(*cowork.Sheet) cowork.Sheet { return sheet })
	if err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.ChangeSheet(r.Context(), c.org, c.user.GRN.String(), id, sheet, body.Version, writable)
	if err != nil {
		writeError(w, asNamed(err, body.Sheet.Folder, body.Sheet.Drawer))
		return
	}
	s.writePage(w, r, c, http.StatusOK, n, said{sheet: &sheet})
}

// askedMove reads the move a request asks for and checks the caller may
// make it: what a move and its preview both do.
func (s *Server) askedMove(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) (*caller, document.NodeMove, error) {
	var none document.NodeMove
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentWrite, id)
	if err != nil {
		return nil, none, err
	}
	var body apigen.CoworkPageMove
	if err := decodeJSON(r, &body); err != nil {
		return nil, none, err
	}
	move, err := s.mayMove(r, c, id, document.NodeMove{
		Parent: chatQuery(body.Parent), After: chatQuery(body.After), Confirmed: chatQuery(body.Confirmed),
	})
	return c, move, err
}

// PreviewCoworkPageMove says what a move would change, and makes none:
// it records nothing and raises no mark (ADR-0429 decision 4).
func (s *Server) PreviewCoworkPageMove(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, move, err := s.askedMove(w, r, orgSlug, id)
	if err != nil {
		writeError(w, err)
		return
	}
	effect, err := s.cowork.PreviewMoveNode(r.Context(), c.org, c.user.GRN.String(), id, move)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.CoworkPageMovePreview{ChangesAccess: effect.ChangesAccess, Stamp: effect.Stamp})
}

// MoveCoworkPage moves a page under another, or reorders it.
func (s *Server) MoveCoworkPage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, move, err := s.askedMove(w, r, orgSlug, id)
	if err != nil {
		writeError(w, err)
		return
	}
	ctx, raised := s.recording(r.Context())
	n, err := s.cowork.MoveNode(ctx, c.org, c.user.GRN.String(), id, move)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitRaised(r.Context(), raised, c.org.String()); err != nil {
		writeError(w, err)
		return
	}
	s.writePage(w, r, c, http.StatusOK, n, said{parent: move.Parent})
}

// TrashCoworkPage moves a page and what is under it to the trash.
func (s *Server) TrashCoworkPage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentWrite, id)
	if err != nil {
		writeError(w, err)
		return
	}
	checked, err := s.mayDeleteUnder(r, c, id, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.TrashNode(r.Context(), c.org, c.user.GRN.String(), id, checked)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writePage(w, r, c, http.StatusOK, n, said{})
}

// RestoreCoworkPage brings a page back from the trash.
func (s *Server) RestoreCoworkPage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentRead, id)
	if err != nil {
		writeError(w, err)
		return
	}
	asked, err := s.mayRestore(r, c, id)
	if err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.RestoreNode(r.Context(), c.org, c.user.GRN.String(), id, asked)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writePage(w, r, c, http.StatusOK, n, said{})
}

// QueryCoworkView reads the children of a page through one of its
// views.
func (s *Server) QueryCoworkView(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID, view apigen.CoworkViewID) {
	c, err := s.coworkBotCallOn(r, orgSlug, org.ActionDocumentRead, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkViewQuery
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	read := document.ViewRead{Me: c.user.GRN.String(), From: body.From, To: body.To, After: chatQuery(body.PageToken)}
	if read.Location, err = time.LoadLocation(body.TimeZone); err != nil || body.TimeZone == "" {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "timeZone is an IANA time zone, such as Asia/Seoul"))
		return
	}
	if body.Filter != nil {
		f, err := convert[[]cowork.Condition](*body.Filter)
		if err != nil {
			writeError(w, err)
			return
		}
		read.Filter = &f
	}
	if body.Sort != nil {
		k, err := convert[[]cowork.SortKey](*body.Sort)
		if err != nil {
			writeError(w, err)
			return
		}
		read.Sort = &k
	}
	parent, err := s.cowork.Node(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	children, err := s.cowork.AllChildren(r.Context(), c.org, id)
	if err == nil {
		children, err = s.visible(r, c)(r.Context(), children)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	ans, err := document.QueryView(parent, view, children, read)
	if err != nil {
		writeError(w, err)
		return
	}
	a, err := s.accessOf(r, c, ans.Rows)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.CoworkViewAnswer{Pages: pagesToAPI(ans.Rows, a), NextPageToken: optional(ans.Next)}
	if ans.Layout == cowork.LayoutBoard {
		groups := make([]apigen.CoworkViewGroup, 0, len(ans.Groups))
		for _, g := range ans.Groups {
			groups = append(groups, apigen.CoworkViewGroup{Key: optional(g.Key), Count: g.Count})
		}
		out.Groups = &groups
	}
	writeJSON(w, http.StatusOK, out)
}

// ListCoworkPageVersions lists a page's versions.
func (s *Server) ListCoworkPageVersions(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, in, err := s.coworkPastOn(r, orgSlug, org.ActionDocumentRead, id, s.currentUser, false)
	if err != nil {
		writeError(w, err)
		return
	}
	versions, err := s.cowork.Versions(r.Context(), c.org, id, in.home)
	if err == nil {
		err = s.hideCauses(r, c, versions)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.CoworkPageVersionList{Versions: make([]apigen.CoworkPageVersion, 0, len(versions))}
	for _, v := range versions {
		out.Versions = append(out.Versions, versionToPageAPI(v, false))
	}
	writeJSON(w, http.StatusOK, out)
}

// GetCoworkPageVersion reads one version of a page.
func (s *Server) GetCoworkPageVersion(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID, version int) {
	c, in, err := s.coworkPastOn(r, orgSlug, org.ActionDocumentRead, id, s.currentUser, false)
	if err != nil {
		writeError(w, err)
		return
	}
	v, err := s.cowork.Version(r.Context(), c.org, id, in.home, version)
	if err == nil {
		err = s.hideCauses(r, c, []document.NodeVersion{v})
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, versionToPageAPI(v, true))
}

// PutCoworkPageFile keeps a file in a file page.
func (s *Server) PutCoworkPageFile(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID, params apigen.PutCoworkPageFileParams) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentWrite, id)
	if err != nil {
		writeError(w, err)
		return
	}
	if params.Version < 1 {
		writeError(w, document.ErrVersion)
		return
	}
	data, release, err := s.readFile(w, r, c)
	if err != nil {
		writeError(w, err)
		return
	}
	defer release()
	n, err := s.cowork.PutFile(r.Context(), c.org, c.user.GRN.String(), id, params.Version, data)
	if err != nil {
		writeError(w, err)
		return
	}
	a, err := s.accessOn(r, c, n)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pageToAPI(n, a, false))
}

// SearchCoworkPages searches the pages in memory, a title by the start
// of a word and a body by whole words.
func (s *Server) SearchCoworkPages(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.SearchCoworkPagesParams) {
	c, err := s.coworkBotCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	q, err := document.Query(params.Q)
	if err != nil {
		writeError(w, err)
		return
	}
	keep := func(n document.Node) bool { return document.Matches(n, q) }
	if under := chatQuery(params.Under); under != "" {
		if err := s.mayOn(r, c, under, org.ActionDocumentRead); err != nil {
			writeError(w, err)
			return
		}
		inside, err := s.descendants(r.Context(), c, under)
		if err != nil {
			writeError(w, err)
			return
		}
		keep = func(n document.Node) bool { return inside[n.ID] && document.Matches(n, q) }
	}
	found, err := document.Find(r.Context(), s.cowork, c.org, s.visible(r, c), keep, document.SearchResults)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writePages(w, r, c, found)
}

// descendants are the IDs of the pages under the page id, outside the
// trash.
func (s *Server) descendants(ctx context.Context, c *caller, id string) (map[string]bool, error) {
	if _, err := s.cowork.Node(ctx, c.org, id); err != nil {
		return nil, err
	}
	ids, err := s.cowork.Descendants(ctx, c.org, id)
	if err != nil {
		return nil, err
	}
	under := make(map[string]bool, len(ids))
	for _, i := range ids {
		under[i] = true
	}
	return under, nil
}

// pageList is the answer of the list of pages and of the tree, saying
// that this server knows folders (ADR-0388), also under the name they
// had before ADR-0439: a client offers them only where an answer says
// so.
func pageList(nodes []document.Node, a map[string]pageFacts, next *string) apigen.CoworkPageList {
	folders := true
	return apigen.CoworkPageList{Pages: pagesToAPI(nodes, a), NextPageToken: next, Folders: &folders, Drawers: &folders}
}

func (s *Server) writePages(w http.ResponseWriter, r *http.Request, c *caller, nodes []document.Node) {
	a, err := s.accessOf(r, c, nodes)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.CoworkPageList{Pages: pagesToAPI(nodes, a)})
}

// ListCoworkPageBacklinks lists the pages that link a page, found by
// reading the links of the pages in memory.
func (s *Server) ListCoworkPageBacklinks(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, err := s.coworkBotCallOn(r, orgSlug, org.ActionDocumentRead, id)
	if err != nil {
		writeError(w, err)
		return
	}
	if _, err := s.cowork.Node(r.Context(), c.org, id); err != nil {
		writeError(w, err)
		return
	}
	found, err := document.Find(r.Context(), s.cowork, c.org, s.visible(r, c),
		func(n document.Node) bool { return n.ID != id && n.LinksTo(id) }, document.SearchResults)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writePages(w, r, c, found)
}

// GetCoworkPageTree answers every page outside the trash and the
// memory.
func (s *Server) GetCoworkPageTree(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.GetCoworkPageTreeParams) {
	c, err := s.coworkBotCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	nodes, err := s.cowork.Tree(r.Context(), c.org, withoutOf(params.WithoutTasks, params.WithoutFiles))
	if err == nil {
		nodes, err = s.visible(r, c)(r.Context(), nodes)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	access, err := s.accessOf(r, c, nodes)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pageList(nodes, access, nil))
}

// ListPinnedCoworkPages answers the organization's pinned pages.
func (s *Server) ListPinnedCoworkPages(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	nodes, err := s.cowork.Pins(r.Context(), c.org)
	if err == nil {
		nodes, err = s.visible(r, c)(r.Context(), nodes)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	s.writePages(w, r, c, nodes)
}

func (s *Server) writeAgenda(w http.ResponseWriter, r *http.Request, c *caller, entries []document.AgendaEntry, size *int32, token *string) {
	var n int
	if size != nil {
		n = int(*size)
	}
	page, next, err := document.AgendaPage(entries, n, chatQuery(token))
	if err != nil {
		writeError(w, err)
		return
	}
	a, err := s.accessOf(r, c, agendaNodes(page))
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.CoworkAgenda{Entries: make([]apigen.CoworkAgendaEntry, 0, len(page)), NextPageToken: optional(next)}
	for _, e := range page {
		facts, reads := a[e.Node.ID]
		if !reads {
			continue
		}
		roles := make([]apigen.CoworkAgendaRole, 0, len(e.Roles))
		for _, role := range e.Roles {
			roles = append(roles, apigen.CoworkAgendaRole(role))
		}
		out.Entries = append(out.Entries, apigen.CoworkAgendaEntry{Page: pageToAPI(e.Node, facts, false), Roles: roles})
	}
	writeJSON(w, http.StatusOK, out)
}

// ListMyAssignedCoworkPages answers the pages assigned to the caller,
// or whose accountable they are, not done.
func (s *Server) ListMyAssignedCoworkPages(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListMyAssignedCoworkPagesParams) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	me := c.user.GRN.String()
	assigned, err := s.assignedPages(r, c, me)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeAgenda(w, r, c, assigned, params.PageSize, params.PageToken)
}

// assignedPages answers the pages assigned to me that are not done,
// none where the organization's tasks are moved: a page that was a task
// is a task from then on, and its values change nothing (garam-server
// ADR-0467 decision 17).
func (s *Server) assignedPages(r *http.Request, c *caller, me string) ([]document.AgendaEntry, error) {
	if s.tasks != nil {
		switch err := s.tasks.Open(r.Context(), c.org); {
		case err == nil:
			return nil, nil
		case !errors.Is(err, task.ErrNotFound) && !errors.Is(err, task.ErrMoving):
			return nil, err
		}
	}
	found, err := document.Find(r.Context(), s.cowork, c.org, s.visible(r, c),
		func(n document.Node) bool { return document.Names(n, me) }, document.MaxScan)
	if err != nil {
		return nil, err
	}
	return document.Assigned(found, me), nil
}

// ListMyScheduledCoworkPages answers the pages the caller is named on
// that fall within a span.
func (s *Server) ListMyScheduledCoworkPages(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListMyScheduledCoworkPagesParams) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	me := c.user.GRN.String()
	found, err := document.Find(r.Context(), s.cowork, c.org, s.visible(r, c),
		func(n document.Node) bool { return document.Names(n, me) }, document.MaxScan)
	if err != nil {
		writeError(w, err)
		return
	}
	entries, err := document.Scheduled(found, me, params.From, params.To)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeAgenda(w, r, c, entries, params.PageSize, params.PageToken)
}

// RecordCoworkPageRun records a run of the registered bot that presents
// its credential on the page assigned to it. The credential is the
// whole of its authority, as for its chat (ADR-0294).
func (s *Server) RecordCoworkPageRun(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, id apigen.CoworkPageID) {
	if s.cowork == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "Cowork is not configured"))
		return
	}
	held, err := s.botActor(r, orgSlug, bot, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkRunReport
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if err := s.mayAsBot(r, orgGRN(orgSlug), held, id, org.ActionDocumentWrite); err != nil {
		writeError(w, err)
		return
	}
	botCaller := &caller{org: orgGRN(orgSlug), user: held}
	if err := s.admitBot(r.Context(), botCaller); err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.RecordRun(r.Context(), orgGRN(orgSlug), held.GRN.String(), id, document.Run{
		At: time.Now(), Outcome: document.RunOutcome(body.Outcome), Note: chatQuery(body.Note),
	})
	if err != nil {
		writeError(w, err)
		return
	}
	told, err := s.tellsOf(r, held, n.Outside)
	if err != nil {
		writeError(w, err)
		return
	}
	if !told {
		writeJSON(w, http.StatusOK, said{}.page(n))
		return
	}
	a, err := s.accessOn(r, botCaller, n)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pageToAPI(n, a, false))
}

// agendaNodes are the pages of an agenda's entries.
func agendaNodes(entries []document.AgendaEntry) []document.Node {
	out := make([]document.Node, len(entries))
	for i, e := range entries {
		out[i] = e.Node
	}
	return out
}
