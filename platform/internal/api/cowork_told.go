package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/cowork"
)

// A write answers the page or the task as it stands, which is a read of
// it. A bot whose token was not asked for iam:document.read is answered
// what it sent, the ID and the version alone (ADR-0381 decision 12). A
// field garam's description requires and such an answer may not tell
// holds its empty value, or the first of its kinds.

// tells says whether u is answered what is in a page: everyone but a bot
// whose token does not name reading.
func tells(u *user.User) bool {
	return u.OnBehalfOf.IsZero() || identity.RequireScope(u.Scope, org.ActionDocumentRead) == nil
}

// said is what a write was sent of a page.
type said struct {
	title, body *string
	parent      string
	properties  document.Properties
	sheet       *cowork.Sheet
}

func saidOf(d document.NodeDraft) said {
	return said{title: &d.Title, body: d.Body, parent: d.Parent, properties: d.Properties, sheet: d.Sheet}
}

// page is n with nothing but what was sent of it, its ID and its version.
func (x said) page(n document.Node) apigen.CoworkPage {
	out := apigen.CoworkPage{
		Id: n.ID, Version: n.Version, Kind: apigen.CoworkPageKind(document.NodePage), Title: chatQuery(x.title), Body: x.body,
		Parent: optional(x.parent), Properties: propertyValues(x.properties), Sheet: sheetToAPI(cowork.Sheet{}),
		Access: apigen.CoworkPageAccess{Role: apigen.CoworkShareRole(document.RoleEdit)},
	}
	if x.sheet != nil {
		out.Sheet = sheetToAPI(*x.sheet)
	}
	return out
}

// node is page in the form of the deprecated nodes.
func (x said) node(n document.Node) apigen.CoworkNode {
	name := chatQuery(x.title)
	return apigen.CoworkNode{
		Id: n.ID, Version: n.Version, Type: apigen.CoworkNodeType(document.NodePage), Name: name, Path: "/" + name, Parent: "/",
		Properties: apigen.CoworkProperties{}, Body: x.body,
	}
}

// saidTask is what a write was sent of a task.
type saidTask struct {
	title                     string
	assignee, requestedBy, to string
	note                      string
}

// writeSaidTask answers a write of the task on the page id with what was
// sent of it and the move it made, whose ID the next one names.
func (s *Server) writeSaidTask(w http.ResponseWriter, r *http.Request, c *caller, status int, id string, x saidTask) {
	me := c.user.GRN.String()
	person := func(id string) apigen.CoworkTaskPerson { return coworkPerson(id, "") }
	t := cowork.Task{Status: cowork.StatusPlanned, Assignee: x.assignee, RequestedBy: x.requestedBy}
	out := apigen.CoworkTask{
		Org: c.org.Identifier, Page: id, Title: x.title, Assignee: person(x.assignee), RequestedBy: person(x.requestedBy),
		Moves: []apigen.CoworkTaskMoveKind{}, Last: apigen.CoworkTaskMove{By: person("")},
	}
	moves, err := s.cowork.Moves(r.Context(), c.org, id, "", 1)
	if err != nil {
		writeError(w, err)
		return
	}
	// A move made since by another is not the caller's to be told.
	if len(moves) > 0 && moves[0].By == me {
		m := moves[0]
		t.Status = m.Status
		out.Last = apigen.CoworkTaskMove{
			Id: m.ID, Move: apigen.CoworkTaskMoveMove(m.Kind), By: person(me), At: m.At, Note: optional(x.note), Question: optional(m.Question),
		}
		if x.to != "" {
			to := person(x.to)
			out.Last.To = &to
		}
	}
	out.Status = apigen.CoworkStatus(document.StatusOf(t))
	out.Last.Status, out.Stage = out.Status, apigen.CoworkTaskStage(t.StageFor(me))
	writeJSON(w, status, out)
}
