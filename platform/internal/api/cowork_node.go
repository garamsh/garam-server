package api

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The deprecated node operations (ADR-0327, ADR-0363 decision 1). They
// keep their paths and their shapes and answer over the page model: a
// node is a page, its path the titles of the pages down to it, its
// type read from the values the page holds, and a todo's or a
// schedule's fields the built-in properties. They answer with the
// Deprecation and Sunset headers of deprecation.go and leave with the
// route. Nothing new is added to them: what a page can do beyond a
// node is the page operations'.

// trashRoot is the path the deprecated list gives the trash.
const trashRoot = "/.trash"

// splitPath reads a node path: the titles, from the top down, of the
// pages it goes through.
func splitPath(path string) []string {
	var out []string
	for _, seg := range strings.Split(path, "/") {
		if seg != "" {
			out = append(out, seg)
		}
	}
	return out
}

// childOf answers the child of parent titled title, through list.
func childOf(parent string, title string, list func(parent string) ([]document.Node, error)) (string, error) {
	kids, err := list(parent)
	if err != nil {
		return "", err
	}
	found := ""
	for _, k := range kids {
		if k.Title != title {
			continue
		}
		if found != "" {
			return "", errAmbiguous
		}
		found = k.ID
	}
	if found == "" {
		return "", document.ErrUnknownParent
	}
	return found, nil
}

// resolve answers the ID of the page a path names, ” for the top.
// A page the caller may not read is not on the path: it answers as a
// page that is not there.
func (s *Server) resolve(r *http.Request, c *caller, path string) (string, error) {
	return walk(path, func(parent string) ([]document.Node, error) {
		kids, err := s.cowork.AllChildren(r.Context(), c.org, parent)
		if err != nil {
			return nil, err
		}
		return s.visible(r, c)(r.Context(), kids)
	})
}

func walk(path string, list func(parent string) ([]document.Node, error)) (string, error) {
	id := ""
	for _, seg := range splitPath(path) {
		var err error
		if id, err = childOf(id, seg, list); err != nil {
			return "", err
		}
	}
	return id, nil
}

// legacyType reads the type of a node off the page.
func legacyType(n document.Node) apigen.CoworkNodeType {
	v := n.Built()
	switch {
	case n.Sheet != nil && !n.OwnSheet:
		return apigen.CoworkDrawerNode
	case !v[cowork.PropertyWhen].Empty():
		return apigen.CoworkScheduleNode
	case !v[cowork.PropertyStatus].Empty() || !v[cowork.PropertyAssignee].Empty() || !v[cowork.PropertyAccountable].Empty():
		return apigen.CoworkTodoNode
	}
	return apigen.CoworkNodeType(n.Kind)
}

func formatDate(d cowork.Date) string {
	if d.Day {
		return d.Start.Format(time.DateOnly)
	}
	return d.Start.Format(time.RFC3339)
}

func legacyTodo(n document.Node) *apigen.CoworkTodo {
	v := n.Built()
	status := cowork.Status(v[cowork.PropertyStatus].String())
	if status == "" {
		status = cowork.StatusPlanned
	}
	if status == cowork.StatusReview {
		status = cowork.StatusWaiting
	}
	out := apigen.CoworkTodo{
		Assignee: optional(v[cowork.PropertyAssignee].String()), Accountable: v[cowork.PropertyAccountable].String(),
		Status: apigen.CoworkTodoStatus(status), Runs: []apigen.CoworkTodoRun{},
	}
	if due := v[cowork.PropertyDue]; !due.Empty() {
		out.Due = optional(formatDate(due.Date()))
	}
	for _, run := range n.Runs {
		out.Runs = append(out.Runs, apigen.CoworkTodoRun{Bot: run.Bot, At: run.At, Outcome: apigen.CoworkRunOutcome(run.Outcome), Note: optional(run.Note)})
	}
	return &out
}

func legacySchedule(n document.Node) *apigen.CoworkSchedule {
	v := n.Built()
	when := v[cowork.PropertyWhen].Date()
	out := apigen.CoworkSchedule{Start: when.Start, Attendees: v[cowork.PropertyAttendees].People(), Room: optional(v[cowork.PropertyRoom].String())}
	if !when.End.IsZero() {
		end := when.End
		out.End = &end
	}
	if out.Attendees == nil {
		out.Attendees = []string{}
	}
	return &out
}

// legacyFieldKind is the kind of field a property is, where the
// deprecated drawer has one.
var legacyFieldKind = map[cowork.Kind]apigen.CoworkFieldKind{
	cowork.KindText: apigen.CoworkFieldText, cowork.KindNumber: apigen.CoworkFieldNumber,
	cowork.KindCheckbox: apigen.CoworkFieldCheckbox, cowork.KindDate: apigen.CoworkFieldDate,
	cowork.KindPerson: apigen.CoworkFieldPerson, cowork.KindSelect: apigen.CoworkFieldSelect,
}

func legacyDrawer(sheet cowork.Sheet) *apigen.CoworkDrawer {
	fields := []apigen.CoworkField{}
	for _, d := range sheet.Properties {
		kind, ok := legacyFieldKind[d.Kind]
		if !ok {
			continue
		}
		f := apigen.CoworkField{Name: d.Name, Kind: kind}
		if d.Kind == cowork.KindSelect {
			opts := make([]string, 0, len(d.Options))
			for _, o := range d.Options {
				opts = append(opts, o.Name)
			}
			f.Options = &opts
		}
		fields = append(fields, f)
	}
	view := apigen.CoworkViewTable
	if len(sheet.Views) > 0 {
		view = apigen.CoworkView(sheet.Views[0].Layout)
	}
	def := apigen.CoworkPageNode
	return &apigen.CoworkDrawer{Fields: &fields, DefaultType: &def, View: &view, Template: optional(sheet.Template)}
}

// legacyValue shows a value as a field of the deprecated node holds it.
func legacyValue(def cowork.Definition, raw json.RawMessage) (any, bool) {
	v, ok := def.Parse(raw)
	if !ok || v.Empty() {
		return nil, false
	}
	switch v.Kind() {
	case cowork.KindNumber:
		return v.Number(), true
	case cowork.KindCheckbox:
		return v.Checkbox(), true
	case cowork.KindDate:
		return formatDate(v.Date()), true
	case cowork.KindSelect:
		for _, o := range def.Options {
			if o.ID == v.String() {
				return o.Name, true
			}
		}
		return nil, false
	case cowork.KindPeople:
		return v.People(), true
	}
	return v.String(), true
}

// legacyNode shows a page as a node. parent is the page above it, nil
// at the top: its sheet names the fields. path is the titles down to
// the page as paths answers them, nil where there is none.
func (s *Server) legacyNode(c *caller, n document.Node, parent *document.Node, path []string, withBody bool) apigen.CoworkNode {
	if path == nil {
		path = []string{n.Title}
	}
	full := "/" + strings.Join(path, "/")
	above := "/" + strings.Join(path[:len(path)-1], "/")
	props := apigen.CoworkProperties{}
	for _, def := range legacyDefinitions(parent, n.Sheet) {
		raw, held := n.Properties[string(def.ID)]
		if !held {
			continue
		}
		if v, ok := legacyValue(def, raw); ok {
			props[def.Name] = v
		}
	}
	out := apigen.CoworkNode{
		Id: n.ID, Path: full, Parent: above, Name: n.Title, Type: legacyType(n), Properties: props,
		Author: n.Author, Editor: n.Editor, Version: n.Version, Size: n.Size, CreatedAt: n.CreatedAt, ChangedAt: n.ChangedAt,
	}
	switch out.Type {
	case apigen.CoworkDrawerNode:
		out.Drawer = legacyDrawer(n.SheetOf())
	case apigen.CoworkScheduleNode:
		out.Schedule = legacySchedule(n)
	case apigen.CoworkTodoNode:
		out.Todo = legacyTodo(n)
	}
	if n.TrashedAt != nil {
		out.TrashedFrom = &full
	}
	if n.Reserved != "" {
		rs := apigen.CoworkNodeReserved(n.Reserved)
		out.Reserved = &rs
	}
	if withBody {
		body := n.Body
		out.Body = &body
	}
	out.File = coworkFileToAPI(n.File)
	return out
}

// builtinIDs are the built-in properties, which a drawer's fields never
// were.
var builtinIDs = func() []cowork.PropertyID {
	out := make([]cowork.PropertyID, 0, len(cowork.Builtins))
	for _, d := range cowork.Builtins {
		out = append(out, d.ID)
	}
	return out
}()

// legacyNodes shows pages as nodes, reading the sheet of each distinct
// parent once.
func (s *Server) legacyNodes(r *http.Request, c *caller, nodes []document.Node) []apigen.CoworkNode {
	parents := map[string]*document.Node{}
	out := make([]apigen.CoworkNode, 0, len(nodes))
	paths := s.paths(r, c, idsOfPages(nodes))
	for _, n := range nodes {
		out = append(out, s.legacyNode(c, n, s.shownParent(r, c, n, parents), paths[n.ID], false))
	}
	return out
}

// shownParent is parentOf for an answer, which the names of its fields
// are in: nil for a run of a bot that is not given it ([Server.nameable]).
func (s *Server) shownParent(r *http.Request, c *caller, n document.Node, cache map[string]*document.Node) *document.Node {
	p := s.parentOf(r, c, n, cache)
	if p == nil {
		return nil
	}
	if may, err := s.nameable(r, p.Outside); err != nil || !may {
		cache[n.Parent] = nil
		return nil
	}
	return p
}

func (s *Server) parentOf(r *http.Request, c *caller, n document.Node, cache map[string]*document.Node) *document.Node {
	if n.Parent == "" {
		return nil
	}
	if p, ok := cache[n.Parent]; ok {
		return p
	}
	p, err := s.cowork.Node(r.Context(), c.org, n.Parent)
	if err != nil {
		cache[n.Parent] = nil
		return nil
	}
	cache[n.Parent] = &p
	return &p
}

func (s *Server) writeLegacy(w http.ResponseWriter, r *http.Request, c *caller, status int, n document.Node, withBody bool, x said) {
	told, err := s.tellsOf(r, c.user, n.Outside)
	if err != nil {
		writeError(w, err)
		return
	}
	if !told {
		writeJSON(w, status, x.node(n))
		return
	}
	if n.Body, err = s.asRead(r.Context(), c.user, c.org, n.ID, n.Body); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, status, s.legacyNode(c, n, s.shownParent(r, c, n, map[string]*document.Node{}), s.paths(r, c, []string{n.ID})[n.ID], withBody))
}

func (s *Server) writeLegacyList(w http.ResponseWriter, r *http.Request, c *caller, nodes []document.Node) {
	nodes, err := s.visible(r, c)(r.Context(), nodes)
	if err == nil {
		nodes, err = asGiven(s, r, nodes, markedNode)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.CoworkNodeList{Nodes: s.legacyNodes(r, c, nodes)})
}

// errAmbiguous is a path a title of which two pages share: the
// deprecated node API names a page by its path, which cannot tell them
// apart, so it refuses rather than pick one.
var errAmbiguous = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.ambiguous", "two pages share this name; name the page by its ID", nil)

// legacyDefinitions are the properties a node names as its fields, one
// a name: the parent's first, then the page's own under a name the
// parent has not taken.
func legacyDefinitions(parent *document.Node, own *cowork.Sheet) []cowork.Definition {
	var all []cowork.Definition
	if parent != nil && parent.Sheet != nil {
		all = append(all, parent.Sheet.Properties...)
	}
	if own != nil {
		all = append(all, own.Own...)
	}
	named := map[string]bool{}
	out := make([]cowork.Definition, 0, len(all))
	for _, d := range all {
		if named[d.Name] || slices.Contains(builtinIDs, d.ID) {
			continue
		}
		named[d.Name] = true
		out = append(out, d)
	}
	return out
}

var errField = errorx.NewWithCode(errorx.KindInvalidArgument, "cowork.property", "the page's children have no such field", nil)

// legacyProperties reads the fields of a node by name as the values of
// the properties the parent's sheet and own, the page's, define, a select by the name of
// its option and a date by its start.
func legacyProperties(parent *document.Node, own *cowork.Sheet, in map[string]any) (map[string]json.RawMessage, error) {
	out := map[string]json.RawMessage{}
	if len(in) == 0 {
		return out, nil
	}
	defs := legacyDefinitions(parent, own)
	for name, v := range in {
		var def cowork.Definition
		found := false
		for _, d := range defs {
			if d.Name == name {
				def, found = d, true
				break
			}
		}
		if !found {
			return nil, errField
		}
		if v != nil {
			switch def.Kind {
			case cowork.KindSelect:
				id := ""
				for _, o := range def.Options {
					if s, _ := v.(string); o.Name == s {
						id = o.ID
					}
				}
				v = id
			case cowork.KindDate:
				v = map[string]any{"start": v}
			}
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, errorx.Wrap(err, "a field value", errorx.KindInvalidArgument)
		}
		out[string(def.ID)] = raw
	}
	return out, nil
}

func jsonOf(v any) json.RawMessage {
	raw, _ := json.Marshal(v)
	return raw
}

// legacyTodoValues are the built-in values a todo draft sets: a
// missing field sets nothing, and an empty one clears.
func legacyTodoValues(td *apigen.CoworkTodoDraft) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	if td == nil {
		return out
	}
	set := func(id cowork.PropertyID, v *string, wrap func(string) any) {
		switch {
		case v == nil:
		case *v == "":
			out[string(id)] = jsonOf(nil)
		default:
			out[string(id)] = jsonOf(wrap(*v))
		}
	}
	plain := func(s string) any { return s }
	set(cowork.PropertyAssignee, td.Assignee, plain)
	set(cowork.PropertyAccountable, td.Accountable, plain)
	set(cowork.PropertyDue, td.Due, func(s string) any { return map[string]any{"start": s} })
	if td.Status != nil {
		out[string(cowork.PropertyStatus)] = jsonOf(string(*td.Status))
	} else if len(out) > 0 {
		if _, ok := out[string(cowork.PropertyStatus)]; !ok {
			out[string(cowork.PropertyStatus)] = jsonOf(string(cowork.StatusPlanned))
		}
	}
	return out
}

// defaultTodo fills what a new to-do's draft leaves out: planned where
// it names no status, and accountable the assignee it names, else the
// editor (ADR-0336). A to-do that is made names someone, so it is on
// that person's agenda.
func defaultTodo(props map[string]json.RawMessage, editor string) {
	status := string(cowork.PropertyStatus)
	if _, ok := props[status]; !ok || string(props[status]) == "null" {
		props[status] = jsonOf(string(cowork.StatusPlanned))
	}
	accountable := string(cowork.PropertyAccountable)
	if raw, ok := props[accountable]; ok && string(raw) != "null" {
		return
	}
	who := editor
	if raw, ok := props[string(cowork.PropertyAssignee)]; ok && string(raw) != "null" {
		var assignee string
		if json.Unmarshal(raw, &assignee) == nil && assignee != "" {
			who = assignee
		}
	}
	props[accountable] = jsonOf(who)
}

func legacyScheduleValues(sc *apigen.CoworkSchedule) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	if sc == nil {
		return out
	}
	when := map[string]any{"start": sc.Start.Format(time.RFC3339)}
	if sc.End != nil {
		when["end"] = sc.End.Format(time.RFC3339)
	}
	out[string(cowork.PropertyWhen)] = jsonOf(when)
	if len(sc.Attendees) > 0 {
		out[string(cowork.PropertyAttendees)] = jsonOf(sc.Attendees)
	}
	if sc.Room != nil && *sc.Room != "" {
		out[string(cowork.PropertyRoom)] = jsonOf(*sc.Room)
	}
	return out
}

// legacySheet reads a drawer as a sheet over cur, the sheet the page
// has, or over a new one where it has none. A field is the property of
// cur named alike and of the same kind, so its values stay, and a
// select keeps the options it names; a field with no such property is
// a new one. What a drawer cannot say stays as cur has it: the
// properties of a kind it has no field for, the views, and a template
// the drawer does not name.
func legacySheet(d *apigen.CoworkDrawer, cur *cowork.Sheet) cowork.Sheet {
	sheet := cowork.NewSheet()
	if cur != nil {
		sheet = *cur
		sheet.Properties = nil
	}
	if d == nil {
		if cur != nil {
			sheet.Properties = slices.Clone(cur.Properties)
		}
		return sheet
	}
	var had []cowork.Definition
	if cur != nil {
		had = cur.Properties
	}
	kinds := map[apigen.CoworkFieldKind]cowork.Kind{
		apigen.CoworkFieldText: cowork.KindText, apigen.CoworkFieldNumber: cowork.KindNumber,
		apigen.CoworkFieldCheckbox: cowork.KindCheckbox, apigen.CoworkFieldDate: cowork.KindDate,
		apigen.CoworkFieldPerson: cowork.KindPerson, apigen.CoworkFieldSelect: cowork.KindSelect,
	}
	kept := map[cowork.PropertyID]bool{}
	sheet.Properties = []cowork.Definition{}
	if d.Fields != nil {
		for _, f := range *d.Fields {
			kind := kinds[f.Kind]
			i := slices.IndexFunc(had, func(p cowork.Definition) bool {
				return p.Name == f.Name && p.Kind == kind && !kept[p.ID]
			})
			def := cowork.Definition{ID: cowork.PropertyID(cowork.NewID()), Name: f.Name, Kind: kind}
			if i >= 0 {
				def = had[i]
				kept[def.ID] = true
			}
			if f.Options != nil {
				old := def.Options
				def.Options = nil
				for _, name := range *f.Options {
					o := cowork.Option{ID: cowork.NewID(), Name: name, Color: cowork.ColorGray}
					if j := slices.IndexFunc(old, func(p cowork.Option) bool { return p.Name == name }); j >= 0 {
						o = old[j]
					}
					def.Options = append(def.Options, o)
				}
			}
			sheet.Properties = append(sheet.Properties, def)
		}
	}
	for _, p := range had {
		if _, says := legacyFieldKind[p.Kind]; !says {
			sheet.Properties = append(sheet.Properties, p)
		}
	}
	defs := cowork.Definitions(&sheet)
	views := make([]cowork.View, 0, len(sheet.Views))
	for _, v := range sheet.Views {
		if v.Check(defs) == nil {
			views = append(views, v)
		}
	}
	sheet.Views = views
	if d.View != nil {
		if i := slices.IndexFunc(sheet.Views, func(v cowork.View) bool { return v.Layout == cowork.Layout(*d.View) }); i > 0 {
			sheet.Views = slices.Insert(slices.Delete(slices.Clone(sheet.Views), i, i+1), 0, sheet.Views[i])
		}
	}
	if d.Template != nil {
		sheet.Template = *d.Template
	}
	return sheet
}

// legacyDraft reads a deprecated node draft as a page draft under the
// page parent, whose sheet names the fields of its values.
func legacyDraft(body apigen.CoworkNodeDraft, editor, parentID string, parent *document.Node) (document.NodeDraft, error) {
	d := document.NodeDraft{Parent: parentID, Title: body.Name, Body: body.Body, Kind: document.NodePage}
	props := map[string]json.RawMessage{}
	if body.Properties != nil {
		var err error
		if props, err = legacyProperties(parent, nil, *body.Properties); err != nil {
			return d, err
		}
	}
	if body.Type != nil {
		switch *body.Type {
		case apigen.CoworkDrawerNode:
			sheet := legacySheet(body.Drawer, nil)
			d.Sheet, d.Drawer = &sheet, true
		case apigen.CoworkTodoNode:
			maps.Copy(props, legacyTodoValues(todoOrEmpty(body.Todo)))
			defaultTodo(props, editor)
		case apigen.CoworkScheduleNode:
			maps.Copy(props, legacyScheduleValues(body.Schedule))
		default:
			d.Kind = document.NodeKind(*body.Type)
		}
	}
	d.Properties = props
	return d, nil
}

func todoOrEmpty(td *apigen.CoworkTodoDraft) *apigen.CoworkTodoDraft {
	if td == nil {
		return &apigen.CoworkTodoDraft{}
	}
	return td
}

// parentNode reads the page above a new or moved one; the top has none.
func (s *Server) parentNode(r *http.Request, c *caller, id string) (*document.Node, error) {
	if id == "" {
		return nil, nil
	}
	p, err := s.cowork.Node(r.Context(), c.org, id)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// ListCoworkNodes lists the nodes in a drawer.
func (s *Server) ListCoworkNodes(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListCoworkNodesParams) {
	c, err := s.coworkBotCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	if strings.Join(splitPath(chatQuery(params.Parent)), "/") == strings.TrimPrefix(trashRoot, "/") {
		nodes, err := s.cowork.Trash(r.Context(), c.org)
		if err != nil {
			writeError(w, err)
			return
		}
		s.writeLegacyList(w, r, c, nodes)
		return
	}
	parent, err := s.resolve(r, c, chatQuery(params.Parent))
	if err != nil {
		writeError(w, err)
		return
	}
	if parent != "" {
		if err := s.mayOn(r, c, parent, org.ActionDocumentRead); err != nil {
			writeError(w, err)
			return
		}
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, document.ChildrenPerPage)
	if err != nil {
		writeError(w, err)
		return
	}
	nodes, next, err := s.readableChildren(r, c, parent, document.Without{}, p)
	if err == nil {
		nodes, err = asGiven(s, r, nodes, markedNode)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.CoworkNodeList{Nodes: s.legacyNodes(r, c, nodes), NextPageToken: next})
}

// CreateCoworkNode makes a node, the last under its parent.
func (s *Server) CreateCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.coworkMaker(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkNodeDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	parentID, err := s.resolve(r, c, chatQuery(body.Parent))
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.mayUnder(r, c, parentID, org.ActionDocumentWrite); err != nil {
		writeError(w, err)
		return
	}
	parent, err := s.parentNode(r, c, parentID)
	if err != nil {
		writeError(w, err)
		return
	}
	d, err := legacyDraft(body, c.user.GRN.String(), parentID, parent)
	if err != nil {
		writeError(w, err)
		return
	}
	if kids, err := s.cowork.AllChildren(r.Context(), c.org, parentID); err == nil && len(kids) > 0 {
		d.After = kids[len(kids)-1].ID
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
		writeError(w, cowork.UnderOldName(err))
		return
	}
	if err := s.awaitRaised(r.Context(), raised, c.org.String()); err != nil {
		writeError(w, err)
		return
	}
	s.writeLegacy(w, r, c, http.StatusCreated, n, true, said{title: &d.Title, body: body.Body})
}

// GetCoworkNode reads a node.
func (s *Server) GetCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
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
	s.writeLegacy(w, r, c, http.StatusOK, n, true, said{})
}

// ChangeCoworkNode changes a node's body, fields, todo, schedule or
// drawer.
func (s *Server) ChangeCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkBotCallOn(r, orgSlug, org.ActionDocumentWrite, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkNodeChange
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	ctx, editor := r.Context(), c.user.GRN.String()
	before, err := s.cowork.Node(ctx, c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	parent, err := s.parentNode(r, c, before.Parent)
	if err != nil {
		writeError(w, err)
		return
	}
	patch := map[string]json.RawMessage{}
	if body.Properties != nil {
		if patch, err = legacyProperties(parent, before.Sheet, *body.Properties); err != nil {
			writeError(w, err)
			return
		}
	}
	if body.Todo != nil {
		maps.Copy(patch, legacyTodoValues(body.Todo))
	}
	if body.Schedule != nil {
		maps.Copy(patch, legacyScheduleValues(body.Schedule))
	}
	// A review is shown as waiting, so a todo that is sent back as it
	// was read must not turn the review into waiting.
	if st, ok := patch[string(cowork.PropertyStatus)]; ok && string(st) == `"waiting"` &&
		before.Built()[cowork.PropertyStatus].String() == string(cowork.StatusReview) {
		delete(patch, string(cowork.PropertyStatus))
	}
	version := 0
	if body.Version != nil {
		version = *body.Version
	}
	change := document.LegacyChange{Body: asWritten(c.user, body.Body), Version: version, Patch: patch}
	if before.Kind == document.NodePage {
		if change.Body, err = s.namedText(r, c.org, change.Body); err != nil {
			writeError(w, err)
			return
		}
	}
	if body.Drawer != nil {
		drawer := body.Drawer
		change.Sheet = func(cur *cowork.Sheet) cowork.Sheet { return legacySheet(drawer, cur) }
		if change.Writable, err = s.writableUnder(r, c, id, change.Sheet); err != nil {
			writeError(w, err)
			return
		}
	}
	to := assigneeIn(patch)
	if to == before.Assignee() {
		to = ""
	}
	recorded, raised := s.recording(ctx)
	var n document.Node
	if err := s.giving(r, c, id, to, func(given document.Given) (err error) {
		change.Given = given
		n, err = s.cowork.ChangeLegacy(recorded, c.org, editor, id, change)
		return err
	}); err != nil {
		writeError(w, cowork.UnderOldName(err))
		return
	}
	if err := s.awaitRaised(ctx, raised, c.org.String()); err != nil {
		writeError(w, err)
		return
	}
	s.writeLegacy(w, r, c, http.StatusOK, n, true, said{body: body.Body})
}

// TrashCoworkNode moves a node to the trash.
func (s *Server) TrashCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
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
	s.writeLegacy(w, r, c, http.StatusOK, n, false, said{})
}

// RestoreCoworkNode brings a node back from the trash.
func (s *Server) RestoreCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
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
	s.writeLegacy(w, r, c, http.StatusOK, n, false, said{})
}

// MoveCoworkNode moves or renames a node: under the page the parent
// path names, last among its children, and then under the name.
func (s *Server) MoveCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentWrite, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkNodeMove
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	ctx, raised := s.recording(r.Context())
	editor := c.user.GRN.String()
	n, err := s.cowork.Node(ctx, c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	if body.Parent != nil {
		parentID, err := s.resolve(r, c, *body.Parent)
		if err != nil {
			writeError(w, err)
			return
		}
		move, err := s.mayMove(r, c, id, document.NodeMove{Parent: parentID})
		if err != nil {
			writeError(w, err)
			return
		}
		if kids, err := s.cowork.AllChildren(ctx, c.org, parentID); err == nil && len(kids) > 0 {
			move.After = kids[len(kids)-1].ID
		}
		if n, err = s.cowork.MoveNode(ctx, c.org, editor, id, move); err != nil {
			writeError(w, err)
			return
		}
		if err := s.awaitRaised(r.Context(), raised, c.org.String()); err != nil {
			writeError(w, err)
			return
		}
	}
	if body.Name != nil && *body.Name != n.Title {
		if n, err = s.cowork.ChangeNode(ctx, c.org, editor, id, document.NodeChange{Title: body.Name}); err != nil {
			writeError(w, err)
			return
		}
	}
	s.writeLegacy(w, r, c, http.StatusOK, n, false, said{title: body.Name})
}

func legacyVersion(v document.NodeVersion, path string, withBody bool) apigen.CoworkNodeVersion {
	kind := apigen.CoworkNodeVersionKind(v.Kind)
	if !kind.Valid() {
		kind = apigen.CoworkVersionEdit
	}
	props := apigen.CoworkProperties{}
	out := apigen.CoworkNodeVersion{Version: v.Version, Kind: kind, Path: path, Properties: props, Editor: v.Editor, At: v.At}
	if v.Sheet != nil && !v.OwnSheet {
		out.Drawer = legacyDrawer(*v.Sheet)
	}
	if withBody {
		body := v.Body
		out.Body = &body
	}
	return out
}

// ListCoworkNodeVersions lists a node's versions.
func (s *Server) ListCoworkNodeVersions(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentRead, id)
	if err != nil {
		writeError(w, err)
		return
	}
	versions, err := s.cowork.Versions(r.Context(), c.org, id, "")
	if err != nil {
		writeError(w, err)
		return
	}
	path := s.pathOf(r, c, id)
	out := apigen.CoworkNodeVersionList{Versions: make([]apigen.CoworkNodeVersion, 0, len(versions))}
	for _, v := range versions {
		out.Versions = append(out.Versions, legacyVersion(v, path, false))
	}
	writeJSON(w, http.StatusOK, out)
}

// GetCoworkNodeVersion reads one version of a node.
func (s *Server) GetCoworkNodeVersion(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID, version int) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentRead, id)
	if err != nil {
		writeError(w, err)
		return
	}
	v, err := s.cowork.Version(r.Context(), c.org, id, "", version)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, legacyVersion(v, s.pathOf(r, c, id), true))
}

// pathOf is the path of the page id, "" where it cannot be read.
func (s *Server) pathOf(r *http.Request, c *caller, id string) string {
	trail, ok := s.paths(r, c, []string{id})[id]
	if !ok {
		return ""
	}
	return "/" + strings.Join(trail, "/")
}

// PutCoworkFile keeps a file in a file node.
func (s *Server) PutCoworkFile(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentWrite, id)
	if err != nil {
		writeError(w, err)
		return
	}
	data, release, err := s.readFile(w, r, c)
	if err != nil {
		writeError(w, err)
		return
	}
	defer release()
	n, err := s.cowork.PutFile(r.Context(), c.org, c.user.GRN.String(), id, 0, data)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeLegacy(w, r, c, http.StatusOK, n, false, said{})
}

// SearchCowork searches the organization's Cowork.
func (s *Server) SearchCowork(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.SearchCoworkParams) {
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
	if under, err := s.resolve(r, c, chatQuery(params.Under)); err != nil {
		writeError(w, err)
		return
	} else if under != "" {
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
	s.writeLegacyList(w, r, c, found)
}

// ListCoworkBacklinks lists the nodes that link a node.
func (s *Server) ListCoworkBacklinks(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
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
	s.writeLegacyList(w, r, c, found)
}

// GetCoworkTree answers every node outside the trash and the memory.
func (s *Server) GetCoworkTree(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.coworkBotCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	nodes, err := s.cowork.Tree(r.Context(), c.org, document.Without{})
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeLegacyList(w, r, c, nodes)
}

// ListCoworkPins answers the organization's pinned nodes.
func (s *Server) ListCoworkPins(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	nodes, err := s.cowork.Pins(r.Context(), c.org)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeLegacyList(w, r, c, nodes)
}

// PushCoworkLive merges an editor's Yjs update into a node.
func (s *Server) PushCoworkLive(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.liveCall(r, orgSlug, id, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkLiveUpdate
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if len(body.Update) == 0 {
		writeError(w, document.ErrLiveUpdate)
		return
	}
	pushed, err := s.live.PushLive(r.Context(), c.org, c.user.GRN.String(), id, body.Update)
	if err != nil {
		writeError(w, err)
		return
	}
	told, err := s.tellsOf(r, c.user, pushed.Node.Outside)
	if err != nil {
		writeError(w, err)
		return
	}
	if !told {
		writeJSON(w, http.StatusOK, apigen.CoworkLivePush{Node: said{}.node(pushed.Node), Revision: pushed.Revision})
		return
	}
	node := s.legacyNode(c, pushed.Node, s.shownParent(r, c, pushed.Node, map[string]*document.Node{}), s.paths(r, c, []string{pushed.Node.ID})[pushed.Node.ID], true)
	writeJSON(w, http.StatusOK, apigen.CoworkLivePush{Node: node, Revision: pushed.Revision})
}

// ListMyCoworkSchedule answers the caller's schedules not over yet.
func (s *Server) ListMyCoworkSchedule(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	me, now := c.user.GRN.String(), time.Now()
	found, err := document.Find(r.Context(), s.cowork, c.org, s.visible(r, c),
		func(n document.Node) bool { return document.Names(n, me) }, document.MaxScan)
	if err != nil {
		writeError(w, err)
		return
	}
	entries, err := document.Scheduled(found, me, now, now.AddDate(1, 0, 0))
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeLegacyList(w, r, c, entryNodes(entries, document.MyItems))
}

// ListMyCoworkTodos answers the caller's to-dos not done.
func (s *Server) ListMyCoworkTodos(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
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
	s.writeLegacyList(w, r, c, entryNodes(document.Assigned(found, me), document.MyItems))
}

func entryNodes(entries []document.AgendaEntry, max int) []document.Node {
	out := make([]document.Node, 0, min(len(entries), max))
	for _, e := range entries {
		if len(out) == max {
			break
		}
		out = append(out, e.Node)
	}
	return out
}

// RecordCoworkTodoRun records a run of the registered bot that presents
// its credential on the to-do assigned to it.
func (s *Server) RecordCoworkTodoRun(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, id apigen.CoworkNodeID) {
	if s.cowork == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "Cowork is not configured"))
		return
	}
	held, err := s.botActor(r, orgSlug, bot, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkTodoRunReport
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if err := s.mayAsBot(r, orgGRN(orgSlug), held, id, org.ActionDocumentWrite); err != nil {
		writeError(w, err)
		return
	}
	c := &caller{org: orgGRN(orgSlug), user: held}
	if err := s.admitBot(r.Context(), c); err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.RecordRun(r.Context(), c.org, held.GRN.String(), id, document.Run{
		At: time.Now(), Outcome: document.RunOutcome(body.Outcome), Note: chatQuery(body.Note),
	})
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeLegacy(w, r, c, http.StatusOK, n, false, said{})
}

// StartCoworkMeeting starts a meeting in a room.
func (s *Server) StartCoworkMeeting(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentWrite, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkMeetingDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	draft := document.NodeDraft{Title: body.Name, Body: body.Body}
	if body.Properties != nil {
		draft.Properties = document.Properties{}
		for k, v := range *body.Properties {
			draft.Properties[k] = jsonOf(v)
		}
	}
	d := document.MeetingDraft{Page: draft, NoteTaker: chatQuery(body.NoteTaker)}
	if body.Parent != nil {
		parent, err := s.resolve(r, c, *body.Parent)
		if err != nil {
			writeError(w, err)
			return
		}
		d.Parent = &parent
	}
	s.startMeeting(w, r, c, id, d)
}

// AddCoworkMeetingTodo makes an action item of a meeting.
func (s *Server) AddCoworkMeetingTodo(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID, meeting apigen.CoworkMeetingID) {
	c, err := s.coworkCallOn(r, orgSlug, org.ActionDocumentWrite, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkActionItem
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	todo := document.NodeDraft{Title: body.Name, Body: body.Body}
	if body.Properties != nil {
		todo.Properties = document.Properties{}
		for k, v := range *body.Properties {
			todo.Properties[k] = jsonOf(v)
		}
	}
	a := document.ActionItem{Todo: todo}
	if body.Parent != nil {
		parent, err := s.resolve(r, c, *body.Parent)
		if err != nil {
			writeError(w, err)
			return
		}
		a.Parent = &parent
	}
	n, err := s.addActionItem(r, c, id, meeting, a)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeLegacy(w, r, c, http.StatusCreated, n, true, saidOf(todo))
}

// The deprecated memory operations address a node by its path under the
// bot's home page.

func (s *Server) memoryPath(r *http.Request, c *caller, bot grn.GRN, path string) (string, error) {
	return walk(path, func(parent string) ([]document.Node, error) {
		return s.cowork.Memory(r.Context(), c.org, bot, parent)
	})
}

// ListCoworkMemory lists or searches a bot's own memory.
func (s *Server) ListCoworkMemory(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, params apigen.ListCoworkMemoryParams) {
	c, bot, err := s.memoryCall(r, orgSlug, slug, false)
	if err != nil {
		writeError(w, err)
		return
	}
	var nodes []document.Node
	if q := chatQuery(params.Q); q != "" {
		nodes, err = s.cowork.SearchMemory(r.Context(), c.org, bot, q)
	} else {
		var parent string
		if parent, err = s.memoryPath(r, c, bot, chatQuery(params.Parent)); err == nil {
			nodes, err = s.cowork.Memory(r.Context(), c.org, bot, parent)
		}
	}
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeLegacyList(w, r, c, nodes)
}

// RememberCowork makes a node in a bot's own memory.
func (s *Server) RememberCowork(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug) {
	c, bot, err := s.memoryCall(r, orgSlug, slug, true)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkNodeDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	parent, err := s.memoryPath(r, c, bot, chatQuery(body.Parent))
	if err != nil {
		writeError(w, err)
		return
	}
	d, err := legacyDraft(body, bot.String(), parent, nil)
	if err != nil {
		writeError(w, err)
		return
	}
	n, err := s.remember(r, c, bot, d)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeLegacy(w, r, c, http.StatusCreated, n, true, said{title: &d.Title, body: body.Body})
}

// GetCoworkMemory reads a node of a bot's own memory.
func (s *Server) GetCoworkMemory(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, id apigen.CoworkNodeID) {
	c, bot, err := s.memoryCall(r, orgSlug, slug, false)
	if err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.MemoryNode(r.Context(), c.org, bot, id)
	if err == nil {
		err = s.givenOne(r, n.Outside)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeLegacy(w, r, c, http.StatusOK, n, true, said{})
}

// ChangeCoworkMemory changes a node of a bot's own memory.
func (s *Server) ChangeCoworkMemory(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, id apigen.CoworkNodeID) {
	c, bot, err := s.memoryCall(r, orgSlug, slug, true)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkNodeChange
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	ch := document.NodeChange{Body: body.Body}
	if body.Version != nil {
		ch.Version = *body.Version
	}
	// The memory is read for its kind only where there is a line to add.
	lines, err := s.namedLines(r, c.org)
	if err == nil && len(lines) > 0 && ch.Body != nil {
		var before document.Node
		if before, err = s.cowork.MemoryNode(r.Context(), c.org, bot, id); before.Kind == document.NodePage {
			named := document.WithLines(*ch.Body, lines)
			ch.Body = &named
		}
	}
	if err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.ChangeMemory(r.Context(), c.org, bot, id, ch)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writeLegacy(w, r, c, http.StatusOK, n, true, said{body: body.Body})
}
