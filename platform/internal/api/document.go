package api

import (
	"net/http"

	"github.com/garamsh/garam/lib/errorx"
	apigen "github.com/garamsh/garam/platform/api"
	"github.com/garamsh/garam/platform/internal/document"
	"github.com/garamsh/garam/platform/internal/org"
	"github.com/garamsh/garam/platform/internal/policydecision"
)

// WithDocuments gives the server the store of the organizations'
// documents (ADR-0277). A server without it answers those routes
// unavailable.
func (s *Server) WithDocuments(store document.Store) *Server {
	s.documents = store
	return s
}

// documentCall is what a document route reads before it acts: the
// signed-in member of the organization, who holds action in it.
func (s *Server) documentCall(r *http.Request, orgSlug apigen.Org, action string) (*caller, error) {
	if s.documents == nil {
		return nil, errorx.New(errorx.KindUnavailable, "documents are not configured")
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

// manages says whether the caller holds iam:document.manage. It is a
// question whose denial is no attempt, so it is asked as a probe.
func (s *Server) manages(r *http.Request, c *caller) (bool, error) {
	return s.allows(r.WithContext(policydecision.AsProbe(r.Context())), c, c.org, org.ActionDocumentManage)
}

func documentSummaryToAPI(d document.Summary) apigen.DocumentSummary {
	out := apigen.DocumentSummary{
		Id: d.ID, Title: d.Title, Description: d.Description, Format: apigen.DocumentFormat(d.Format),
		Access: apigen.DocumentAccess(d.Access), Author: d.Author, Editor: d.Editor, Version: d.Version,
		CreatedAt: d.CreatedAt, ChangedAt: d.ChangedAt,
	}
	if d.Folder != "" {
		out.Folder = &d.Folder
	}
	return out
}

// documentToAPI shows d to the caller, who is mine when they wrote it or
// manage documents.
func documentToAPI(d document.Document, c *caller, manager bool) apigen.Document {
	mine := d.Author == c.user.GRN.String() || manager
	s := documentSummaryToAPI(d.Summary)
	return apigen.Document{
		Id: s.Id, Title: s.Title, Description: s.Description, Format: s.Format, Folder: s.Folder,
		Access: s.Access, Author: s.Author, Editor: s.Editor, Version: s.Version, CreatedAt: s.CreatedAt,
		ChangedAt: s.ChangedAt, Content: d.Content,
		CanEdit: mine || d.Access == document.AccessEdit, CanShare: mine,
	}
}

// ListDocumentFolders lists the organization's folders.
func (s *Server) ListDocumentFolders(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.documentCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	folders, top, err := s.documents.Folders(r.Context(), c.org)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.DocumentFolderList{Folders: make([]apigen.DocumentFolder, 0, len(folders)), Top: top}
	for _, f := range folders {
		out.Folders = append(out.Folders, apigen.DocumentFolder{Id: f.ID, Name: f.Name, Documents: f.Documents})
	}
	writeJSON(w, http.StatusOK, out)
}

// CreateDocumentFolder makes a folder.
func (s *Server) CreateDocumentFolder(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.documentCall(r, orgSlug, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.DocumentFolderDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	name, err := document.FolderName(body.Name)
	if err != nil {
		writeError(w, err)
		return
	}
	f, err := s.documents.CreateFolder(r.Context(), c.org, c.user.GRN.String(), name)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, apigen.DocumentFolder{Id: f.ID, Name: f.Name, Documents: f.Documents})
}

// ListDocuments lists the organization's documents.
func (s *Server) ListDocuments(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListDocumentsParams) {
	c, err := s.documentCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	page, err := s.documents.List(r.Context(), c.org, chatQuery(params.Folder), chatQuery(params.Before))
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.DocumentList{Documents: make([]apigen.DocumentSummary, 0, len(page.Documents))}
	if page.Next != "" {
		out.Next = &page.Next
	}
	for _, d := range page.Documents {
		out.Documents = append(out.Documents, documentSummaryToAPI(d))
	}
	writeJSON(w, http.StatusOK, out)
}

// CreateDocument writes a new document.
func (s *Server) CreateDocument(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.documentCall(r, orgSlug, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.DocumentDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	d := document.Draft{Title: body.Title, Content: body.Content, Format: document.Format(body.Format)}
	if body.Description != nil {
		d.Description = *body.Description
	}
	if body.Folder != nil {
		d.Folder = *body.Folder
	}
	if body.Access != nil {
		d.Access = document.Access(*body.Access)
	}
	d, err = d.Valid()
	if err != nil {
		writeError(w, err)
		return
	}
	made, err := s.documents.Create(r.Context(), c.org, c.user.GRN.String(), d)
	if err != nil {
		writeError(w, err)
		return
	}
	manager, err := s.manages(r, c)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, documentToAPI(made, c, manager))
}

// GetDocument reads a document.
func (s *Server) GetDocument(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.DocumentID) {
	c, err := s.documentCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	d, err := s.documents.Get(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	manager, err := s.manages(r, c)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, documentToAPI(d, c, manager))
}

// ChangeDocument changes a document.
func (s *Server) ChangeDocument(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.DocumentID) {
	c, err := s.documentCall(r, orgSlug, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.DocumentChange
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	ch := document.Change{Content: body.Content, Description: body.Description, Folder: body.Folder}
	if body.Version != nil {
		ch.Version = *body.Version
	}
	if body.Title != nil {
		title, err := document.Title(*body.Title)
		if err != nil {
			writeError(w, err)
			return
		}
		ch.Title = &title
	}
	if body.Description != nil {
		if err := document.Description(*body.Description); err != nil {
			writeError(w, err)
			return
		}
	}
	if body.Access != nil {
		a := document.Access(*body.Access)
		if err := a.Valid(); err != nil {
			writeError(w, err)
			return
		}
		ch.Access = &a
	}
	manager, err := s.manages(r, c)
	if err != nil {
		writeError(w, err)
		return
	}
	d, err := s.documents.Change(r.Context(), c.org, c.user.GRN.String(), id, ch, manager)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, documentToAPI(d, c, manager))
}

// MoveOwnDocuments files the documents the caller made in a folder.
func (s *Server) MoveOwnDocuments(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org) {
	c, err := s.documentCall(r, orgSlug, org.ActionDocumentWrite)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.DocumentMove
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	moved, err := s.documents.MoveOwn(r.Context(), c.org, c.user.GRN.String(), chatQuery(body.Folder))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.DocumentMoved{Moved: moved})
}
