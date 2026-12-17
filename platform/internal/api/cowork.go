package api

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
)

// WithCowork gives the server the store of the organizations' Cowork
// nodes (ADR-0287). A server without it answers those routes
// unavailable.
func (s *Server) WithCowork(store document.NodeStore) *Server {
	s.cowork = store
	return s
}

// coworkCall is what a Cowork route reads before it acts: the signed-in
// member of the organization, who holds action in it. Cowork is the
// organization's documents, so the document permissions decide it.
func (s *Server) coworkCall(r *http.Request, orgSlug apigen.Org, action string) (*caller, error) {
	return s.coworkAs(r, orgSlug, action, s.currentUser)
}

// coworkBotCall is coworkCall for a route a registered bot also calls
// with its own credential, as itself (ADR-0295).
func (s *Server) coworkBotCall(r *http.Request, orgSlug apigen.Org, action string) (*caller, error) {
	return s.coworkAs(r, orgSlug, action, s.actor)
}

func (s *Server) coworkAs(r *http.Request, orgSlug apigen.Org, action string, who func(*http.Request) (*user.User, error)) (*caller, error) {
	if s.cowork == nil {
		return nil, errorx.New(errorx.KindUnavailable, "Cowork is not configured")
	}
	u, err := who(r)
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

func drawerToAPI(d *document.Drawer) *apigen.CoworkDrawer {
	if d == nil {
		return nil
	}
	fields := make([]apigen.CoworkField, 0, len(d.Fields))
	for _, f := range d.Fields {
		out := apigen.CoworkField{Name: f.Name, Kind: apigen.CoworkFieldKind(f.Kind)}
		if len(f.Options) > 0 {
			opts := f.Options
			out.Options = &opts
		}
		fields = append(fields, out)
	}
	t, v, tpl := apigen.CoworkNodeType(d.DefaultType), apigen.CoworkView(d.View), d.Template
	return &apigen.CoworkDrawer{Fields: &fields, DefaultType: &t, View: &v, Template: &tpl}
}

func drawerFromAPI(d *apigen.CoworkDrawer) *document.Drawer {
	if d == nil {
		return nil
	}
	out := document.Drawer{Fields: []document.Field{}}
	if d.Fields != nil {
		for _, f := range *d.Fields {
			field := document.Field{Name: f.Name, Kind: document.FieldKind(f.Kind)}
			if f.Options != nil {
				field.Options = *f.Options
			}
			out.Fields = append(out.Fields, field)
		}
	}
	if d.DefaultType != nil {
		out.DefaultType = document.NodeType(*d.DefaultType)
	}
	if d.Template != nil {
		out.Template = *d.Template
	}
	if d.View != nil {
		out.View = document.View(*d.View)
	}
	return &out
}

func scheduleToAPI(sc *document.Schedule) *apigen.CoworkSchedule {
	if sc == nil {
		return nil
	}
	out := apigen.CoworkSchedule{Start: sc.Start, End: sc.End, Attendees: sc.Attendees, Room: optional(sc.Room)}
	if out.Attendees == nil {
		out.Attendees = []string{}
	}
	return &out
}

func scheduleFromAPI(sc *apigen.CoworkSchedule) *document.Schedule {
	if sc == nil {
		return nil
	}
	return &document.Schedule{Start: sc.Start, End: sc.End, Attendees: sc.Attendees, Room: chatQuery(sc.Room)}
}

func todoToAPI(td *document.Todo) *apigen.CoworkTodo {
	if td == nil {
		return nil
	}
	runs := make([]apigen.CoworkTodoRun, 0, len(td.Runs))
	for _, r := range td.Runs {
		runs = append(runs, apigen.CoworkTodoRun{Bot: r.Bot, At: r.At, Outcome: apigen.CoworkRunOutcome(r.Outcome), Note: optional(r.Note)})
	}
	return &apigen.CoworkTodo{
		Assignee: optional(td.Assignee), Accountable: td.Accountable, Status: apigen.CoworkTodoStatus(td.Status),
		Due: optional(td.Due), Runs: runs,
	}
}

func todoFromAPI(td *apigen.CoworkTodoDraft) *document.Todo {
	if td == nil {
		return nil
	}
	out := document.Todo{Assignee: chatQuery(td.Assignee), Accountable: chatQuery(td.Accountable), Due: chatQuery(td.Due)}
	if td.Status != nil {
		out.Status = document.TodoStatus(*td.Status)
	}
	return &out
}

// nodeToAPI shows a node; withBody leaves the body out of a list.
func nodeToAPI(n document.Node, withBody bool) apigen.CoworkNode {
	props := apigen.CoworkProperties(n.Properties)
	if props == nil {
		props = apigen.CoworkProperties{}
	}
	out := apigen.CoworkNode{
		Id: n.ID, Path: n.Path, Parent: n.Parent, Name: n.Name, Type: apigen.CoworkNodeType(n.Type),
		Properties: props, Drawer: drawerToAPI(n.Drawer), TrashedFrom: n.TrashedFrom,
		Schedule: scheduleToAPI(n.Schedule), Todo: todoToAPI(n.Todo), Author: n.Author, Editor: n.Editor, Version: n.Version, Size: n.Size,
		CreatedAt: n.CreatedAt, ChangedAt: n.ChangedAt,
	}
	if n.Reserved != "" {
		r := apigen.CoworkNodeReserved(n.Reserved)
		out.Reserved = &r
	}
	if withBody {
		body := n.Body
		out.Body = &body
	}
	if n.File != nil {
		out.File = &apigen.CoworkFile{MediaType: n.File.MediaType, Bytes: n.File.Bytes}
	}
	return out
}

func nodesToAPI(nodes []document.Node) []apigen.CoworkNode {
	out := make([]apigen.CoworkNode, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, nodeToAPI(n, false))
	}
	return out
}

func versionToAPI(v document.NodeVersion, withBody bool) apigen.CoworkNodeVersion {
	props := apigen.CoworkProperties(v.Properties)
	if props == nil {
		props = apigen.CoworkProperties{}
	}
	out := apigen.CoworkNodeVersion{
		Version: v.Version, Kind: apigen.CoworkNodeVersionKind(v.Kind), Path: v.Path, Properties: props,
		Drawer: drawerToAPI(v.Drawer), Schedule: scheduleToAPI(v.Schedule), Todo: todoToAPI(v.Todo),
		Editor: v.Editor, At: v.At,
	}
	if withBody {
		body := v.Body
		out.Body = &body
	}
	return out
}

// ListCoworkNodes lists the nodes in a drawer.
func (s *Server) ListCoworkNodes(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListCoworkNodesParams) {
	c, err := s.coworkBotCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	parent, err := document.CleanPath(chatQuery(params.Parent))
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, document.ChildrenPerPage)
	if err != nil {
		writeError(w, err)
		return
	}
	nodes, err := s.cowork.Children(r.Context(), c.org, parent, p.Filter())
	if err != nil {
		writeError(w, err)
		return
	}
	nodes, next := listfilter.Cut(nodes, p, func(n document.Node) listfilter.Cursor { return listfilter.Cursor{ID: n.Name} })
	out := apigen.CoworkNodeList{Nodes: nodesToAPI(nodes), NextPageToken: next}
	writeJSON(w, http.StatusOK, out)
}

// CreateCoworkNode makes a node.
func (s *Server) CreateCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.coworkBotCall(r, orgSlug, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkNodeDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	d := draftFromAPI(body)
	if d.Type == document.NodeTodo {
		if err := s.botAccountable(r.Context(), c, &d.Todo); err != nil {
			writeError(w, err)
			return
		}
	}
	n, err := s.cowork.CreateNode(r.Context(), c.org, c.user.GRN.String(), d)
	if err != nil {
		writeError(w, err)
		return
	}
	s.wakeCowork(r.Context(), c, n, document.Wakes(nil, n))
	writeJSON(w, http.StatusCreated, nodeToAPI(n, true))
}

// GetCoworkNode reads a node.
func (s *Server) GetCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkBotCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.Node(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nodeToAPI(n, true))
}

// ChangeCoworkNode changes a node's body, properties or drawer.
func (s *Server) ChangeCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkBotCall(r, orgSlug, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkNodeChange
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	// What the node said before is read to wake only whom the change
	// newly calls on; one that cannot be read leaves the change to
	// answer for itself.
	before, beforeErr := s.cowork.Node(r.Context(), c.org, id)
	ch := changeFromAPI(body)
	if ch.Todo != nil {
		if err := s.botAccountable(r.Context(), c, &ch.Todo); err != nil {
			writeError(w, err)
			return
		}
	}
	n, err := s.cowork.ChangeNode(r.Context(), c.org, c.user.GRN.String(), id, ch)
	if err != nil {
		writeError(w, err)
		return
	}
	if beforeErr == nil {
		s.wakeCowork(r.Context(), c, n, document.Wakes(&before, n))
	}
	writeJSON(w, http.StatusOK, nodeToAPI(n, true))
}

// TrashCoworkNode moves a node to the trash.
func (s *Server) TrashCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.TrashNode(r.Context(), c.org, c.user.GRN.String(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nodeToAPI(n, false))
}

// MoveCoworkNode moves or renames a node.
func (s *Server) MoveCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkNodeMove
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.MoveNode(r.Context(), c.org, c.user.GRN.String(), id,
		document.NodeMove{Parent: chatQuery(body.Parent), Name: chatQuery(body.Name)})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nodeToAPI(n, false))
}

// RestoreCoworkNode brings a node back from the trash.
func (s *Server) RestoreCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.RestoreNode(r.Context(), c.org, c.user.GRN.String(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nodeToAPI(n, false))
}

// manages says whether the caller holds iam:document.manage. It is a
// question whose denial is no attempt, so it is asked as a probe.
func (s *Server) manages(r *http.Request, c *caller) (bool, error) {
	return s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, c.org, org.ActionDocumentManage)
}

// PurgeCoworkNode deletes for good a node in the trash.
func (s *Server) PurgeCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	manager, err := s.manages(r, c)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.cowork.PurgeNode(r.Context(), c.org, c.user.GRN.String(), id, manager); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListCoworkNodeVersions lists a node's versions.
func (s *Server) ListCoworkNodeVersions(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	versions, err := s.cowork.Versions(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.CoworkNodeVersionList{Versions: make([]apigen.CoworkNodeVersion, 0, len(versions))}
	for _, v := range versions {
		out.Versions = append(out.Versions, versionToAPI(v, false))
	}
	writeJSON(w, http.StatusOK, out)
}

// GetCoworkNodeVersion reads one version of a node.
func (s *Server) GetCoworkNodeVersion(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID, version int) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	v, err := s.cowork.Version(r.Context(), c.org, id, version)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, versionToAPI(v, true))
}

// GetCoworkFile downloads a file node's file. Whatever type it claims,
// it is served as opaque bytes and never rendered.
func (s *Server) GetCoworkFile(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	n, data, err := s.cowork.File(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": n.Name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// PutCoworkFile keeps a file in a file node.
func (s *Server) PutCoworkFile(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, document.MaxFileBytes+1))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, errBodyTooLarge)
			return
		}
		writeError(w, errorx.Wrap(err, "request body", errorx.KindInvalidArgument))
		return
	}
	n, err := s.cowork.PutFile(r.Context(), c.org, c.user.GRN.String(), id, data)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nodeToAPI(n, false))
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
	nodes, err := s.cowork.Search(r.Context(), c.org, chatQuery(params.Under), q)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.CoworkNodeList{Nodes: nodesToAPI(nodes)})
}

// GetCoworkUsage answers how much the organization's Cowork holds.
func (s *Server) GetCoworkUsage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	used, err := s.cowork.Usage(r.Context(), c.org)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.CoworkUsage{Bytes: used, Limit: document.SpaceLimitBytes})
}

// GetCoworkTree answers every node outside the trash and the memory.
func (s *Server) GetCoworkTree(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.coworkBotCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	nodes, err := s.cowork.Tree(r.Context(), c.org)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.CoworkNodeList{Nodes: nodesToAPI(nodes)})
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
	writeJSON(w, http.StatusOK, apigen.CoworkNodeList{Nodes: nodesToAPI(nodes)})
}

// PinCoworkNode pins a node.
func (s *Server) PinCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	s.pinCoworkNode(w, r, orgSlug, id, true)
}

// UnpinCoworkNode unpins a node.
func (s *Server) UnpinCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	s.pinCoworkNode(w, r, orgSlug, id, false)
}

func (s *Server) pinCoworkNode(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID, on bool) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.cowork.Pin(r.Context(), c.org, id, on); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListMyCoworkSchedule answers the caller's schedules not over yet.
func (s *Server) ListMyCoworkSchedule(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	nodes, err := s.cowork.MySchedule(r.Context(), c.org, c.user.GRN.String(), time.Now())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.CoworkNodeList{Nodes: nodesToAPI(nodes)})
}

// ListMyCoworkTodos answers the caller's to-dos not done.
func (s *Server) ListMyCoworkTodos(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.coworkCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	nodes, err := s.cowork.MyTodos(r.Context(), c.org, c.user.GRN.String())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.CoworkNodeList{Nodes: nodesToAPI(nodes)})
}

// RecordCoworkTodoRun records a run of the registered bot that presents
// its credential on the to-do assigned to it. The credential is the
// whole of its authority, as for its chat (ADR-0294).
func (s *Server) RecordCoworkTodoRun(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, bot apigen.RegisteredBotSlug, id apigen.CoworkNodeID) {
	if s.cowork == nil {
		writeError(w, errorx.New(errorx.KindUnavailable, "Cowork is not configured"))
		return
	}
	held, err := s.botCall(r, orgSlug, bot)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkTodoRunReport
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.RecordRun(r.Context(), orgGRN(orgSlug), held.String(), id, document.TodoRun{
		At: time.Now(), Outcome: document.RunOutcome(body.Outcome), Note: chatQuery(body.Note),
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nodeToAPI(n, false))
}
