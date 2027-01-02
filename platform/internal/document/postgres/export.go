package postgres

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/grn"
)

// What an organization's own file has of Cowork (ADR-0479): its pages as
// they are, with their comments and files, the tasks among them, whom
// they are shared with, and its skills. A bot's memory, a person's own
// copies, a page's history and the words of a chat room are not in it.

var _ orgexport.Part = (*Store)(nil)

// exportedFolders is how deep the folders go. A page deeper stands at
// that level.
const exportedFolders = 8

// WriteExport implements orgexport.Part.
func (s *Store) WriteExport(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	page := func(ctx context.Context, after string) ([]exportedPlace, error) {
		from, err := exportedAfter(after)
		if err != nil {
			return nil, err
		}
		return s.exportedPlaces(ctx, org, from)
	}
	err := orgexport.EachRow(ctx, w, page, func(p exportedPlace) string { return p.id }, func(p exportedPlace) error {
		if p.memory {
			return nil
		}
		return s.exportPage(ctx, org, p, w)
	})
	if err != nil {
		return err
	}
	if err := s.exportShares(ctx, org, w); err != nil {
		return err
	}
	return s.exportSkills(ctx, org, w)
}

// exportedAfter is the ID a page of rows goes on after, the first of all
// where after is empty.
func exportedAfter(after string) (pgtype.UUID, error) {
	if after == "" {
		return pgtype.UUID{Valid: true}, nil
	}
	id, err := uuid.Parse(after)
	return pgtype.UUID{Bytes: id, Valid: true}, err
}

// shut says that err is of a value that does not open under a key that
// did.
func shut(err error) bool { return errors.Is(err, seal.ErrSealed) || errors.Is(err, errMissing) }

// exportedPlace is a page and where it stands in the file.
type exportedPlace struct {
	id string
	// folder is the one its files are in, and trashed that it is the
	// trash's.
	folder  string
	trashed bool
	// listedOnly says that whom the pages above it are shared with do
	// not reach it.
	listedOnly bool
	// scope, scopeOf and authorKeeps are as pageSaid has them.
	scope, scopeOf string
	authorKeeps    bool
	// memory says that it is the bots', which the file has nothing of.
	memory            bool
	commented, tasked bool
}

// exportedPlaces answers the pages after the one named, by ID.
func (s *Store) exportedPlaces(ctx context.Context, org grn.GRN, after pgtype.UUID) ([]exportedPlace, error) {
	q := s.reads()
	rows, err := q.ExportPages(ctx, db.ExportPagesParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
	if err != nil {
		return nil, pgxerr.Classify(err, "list the pages for the organization's file", nil, nil)
	}
	ids := make([]pgtype.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	above, err := q.ExportPlaces(ctx, db.ExportPlacesParams{OrgGrn: org.String(), Ids: ids})
	if err != nil {
		return nil, pgxerr.Classify(err, "read where the pages are for the organization's file", nil, nil)
	}
	at := make(map[pgtype.UUID]db.ExportPlacesRow, len(above))
	for _, r := range above {
		at[r.ID] = r
	}
	names := map[pgtype.UUID]string{}
	name := func(r db.ExportPlacesRow) (string, error) {
		if held, ok := names[r.ID]; ok {
			return held, nil
		}
		id := uuidString(r.ID)
		title, err := q.openText(ctx, ofOrg(org), id, r.KeyVersion, seal.Place{Column: colNodeTitle}, r.Title, r.TitleSealed)
		if err != nil && !shut(err) {
			return "", err
		}
		names[r.ID] = orgexport.Name(title, id, "")
		return names[r.ID], nil
	}
	out := make([]exportedPlace, len(rows))
	for i, r := range rows {
		p := exportedPlace{id: uuidString(r.ID), commented: r.Commented, tasked: r.Tasked}
		// One deleted between the two reads is found gone when it is read.
		of := at[r.ID]
		p.trashed, p.listedOnly, p.memory = of.Trashed, of.ListedOnly, isMemory(of)
		p.scope, p.scopeOf, p.authorKeeps = of.Scope, scopeOf(of, at), of.AuthorKeeps
		var folders []string
		for up, ok := at[of.ParentID]; ok; up, ok = at[up.ParentID] {
			p.memory = p.memory || isMemory(up)
			// What is in the trash is under what went there with it.
			if up.Trashed != p.trashed {
				continue
			}
			folder, err := name(up)
			if err != nil {
				return nil, err
			}
			folders = append(folders, folder)
		}
		slices.Reverse(folders)
		root := orgexport.FolderDocuments
		if p.trashed {
			root = orgexport.FolderTrash
		}
		p.folder = strings.Join(append([]string{root}, folders[:min(len(folders), exportedFolders)]...), "/")
		out[i] = p
	}
	return out, nil
}

// scopeOf is the page whose scope decides who reads the page r, empty
// where it is open to everyone for want of one.
func scopeOf(r db.ExportPlacesRow, at map[pgtype.UUID]db.ExportPlacesRow) string {
	for up, ok := r, true; ok; up, ok = at[up.ParentID] {
		if up.Scope != "" {
			return uuidString(up.ID)
		}
	}
	return ""
}

func isMemory(r db.ExportPlacesRow) bool {
	return document.Reserved(r.Reserved) == document.ReservedMemory
}

// pageSaid is what the file has of a page beside its text.
type pageSaid struct {
	ID     string `json:"id"`
	Parent string `json:"parent,omitempty"`
	// Position orders it among the pages under its parent, as text.
	Position  string     `json:"position"`
	Kind      string     `json:"kind"`
	Title     string     `json:"title"`
	Author    string     `json:"author"`
	Editor    string     `json:"editor"`
	CreatedAt time.Time  `json:"createdAt"`
	ChangedAt time.Time  `json:"changedAt"`
	TrashedAt *time.Time `json:"trashedAt,omitempty"`
	// ListedOnly says that whom the pages above are shared with do not
	// reach it.
	ListedOnly bool `json:"listedOnly,omitempty"`
	// Scope is whom the page itself is open to, empty for one that follows
	// the page above, and ScopeOf the page whose scope decides. Who it is
	// shared with is in the file of the shares.
	Scope   string `json:"scope,omitempty"`
	ScopeOf string `json:"scopeOf,omitempty"`
	// AuthorKeeps says that who wrote the page reads it where the scope
	// does not hold them.
	AuthorKeeps bool                `json:"authorKeeps,omitempty"`
	Values      document.Properties `json:"values"`
	Sheet       *cowork.Sheet       `json:"sheet,omitempty"`
	Links       []string            `json:"links"`
	File        *fileSaid           `json:"file,omitempty"`
	// Text is the page's where it has no file of its own for it.
	Text string `json:"text,omitempty"`
}

type fileSaid struct {
	Name      string `json:"name"`
	MediaType string `json:"mediaType"`
	Size      int64  `json:"size"`
}

// exportPage writes the page at p with everything beside it.
func (s *Store) exportPage(ctx context.Context, org grn.GRN, p exportedPlace, w orgexport.Writer) error {
	n, there, err := s.exportedNode(ctx, org, p, w)
	if err != nil || !there {
		return err
	}
	if n.ID != "" {
		if err := s.exportText(ctx, org, p, n, w); err != nil {
			return err
		}
	}
	name := func(extension string) string { return p.folder + "/" + orgexport.Name(n.Title, p.id, extension) }
	if p.commented {
		if err := s.exportComments(ctx, org, p, name(".comments.json"), w); err != nil {
			return err
		}
	}
	if p.tasked {
		return s.exportTask(ctx, org, p, n, w)
	}
	return nil
}

// exportedNode reads the page at p, and says whether it is still there.
// One that does not open is passed and answered empty.
func (s *Store) exportedNode(ctx context.Context, org grn.GRN, p exportedPlace, w orgexport.Writer) (document.Node, bool, error) {
	var n document.Node
	err := w.Read(ctx, func(ctx context.Context) (err error) {
		n, err = readHeld(ctx, s.reads(), org, mustID(p.id))
		return err
	})
	switch {
	case errors.Is(err, document.ErrUnknownNode):
		return document.Node{}, false, nil
	case shut(err):
		w.Pass(orgexport.Item{Kind: orgexport.KindDocument, ID: p.id})
		return document.Node{}, true, nil
	}
	return n, true, err
}

// exportText writes what the page n itself says: its text, its file, and
// its values.
func (s *Store) exportText(ctx context.Context, org grn.GRN, p exportedPlace, n document.Node, w orgexport.Writer) error {
	said := pageSaid{
		ID: n.ID, Parent: n.Parent, Position: n.Position, Kind: string(n.Kind), Title: n.Title, Author: n.Author, Editor: n.Editor,
		CreatedAt: n.CreatedAt, ChangedAt: n.ChangedAt, TrashedAt: n.TrashedAt, ListedOnly: p.listedOnly,
		Scope: p.scope, ScopeOf: p.scopeOf, AuthorKeeps: p.authorKeeps, Values: n.Properties, Sheet: n.Sheet, Links: n.Links,
	}
	var text []byte
	extension := ".md"
	switch n.Kind {
	case document.NodePage:
		var err error
		if text, _, _, err = document.Export(n.Title, n.Body, document.ExportMarkdown); err != nil {
			return err
		}
	case document.NodeCanvas:
		text, extension = []byte(n.Body), ".canvas"
	default:
		said.Text = n.Body
	}
	if text != nil {
		to, err := w.Create(p.folder+"/"+orgexport.Name(n.Title, n.ID, extension), false)
		if err != nil {
			return err
		}
		if _, err := to.Write(text); err != nil {
			return err
		}
	}
	if n.File != nil {
		file, err := s.exportFile(ctx, org, p, n, w)
		if err != nil {
			return err
		}
		said.File = file
	}
	return orgexport.WriteObject(w, p.folder+"/"+orgexport.Name(n.Title, n.ID, ".page.json"), said)
}

// exportFile writes the file of the page n as it was uploaded, and
// answers nil where it does not open.
func (s *Store) exportFile(ctx context.Context, org grn.GRN, p exportedPlace, n document.Node, w orgexport.Writer) (*fileSaid, error) {
	pass := func() (*fileSaid, error) {
		w.Pass(orgexport.Item{Kind: orgexport.KindFile, ID: n.ID})
		return nil, nil
	}
	var f document.File
	err := w.Read(ctx, func(ctx context.Context) (err error) {
		f, err = s.fileAt(ctx, org, n, 0)
		return err
	})
	if shut(err) || errors.Is(err, document.ErrNoFile) {
		return pass()
	}
	if err != nil {
		return nil, err
	}
	// A file is in whole or not at all, so every piece of it is opened
	// before the first is written. The pieces opened last are kept, so
	// that most files are read from the store once.
	err = eachPiece(ctx, f, w, func([]byte) error { return nil })
	if shut(err) || errors.Is(err, cowork.ErrPieceDamaged) {
		return pass()
	}
	if err != nil {
		return nil, err
	}
	to, err := w.Create(p.folder+"/"+orgexport.FileName(f.Name, n.ID), !strings.HasPrefix(f.MediaType, "text/"))
	if err != nil {
		return nil, err
	}
	err = eachPiece(ctx, f, w, func(data []byte) error {
		_, err := to.Write(data)
		return err
	})
	return &fileSaid{Name: f.Name, MediaType: f.MediaType, Size: f.Size}, err
}

// eachPiece gives do the bytes of f, a piece at a time.
func eachPiece(ctx context.Context, f document.File, w orgexport.Writer, do func([]byte) error) error {
	for from := int64(0); from < f.Size; from += cowork.PieceSize {
		var held [][]byte
		err := w.Read(ctx, func(ctx context.Context) error {
			held = nil
			for data, err := range f.Read(ctx, from, min(from+cowork.PieceSize, f.Size)-1) {
				if err != nil {
					return err
				}
				held = append(held, data)
			}
			return nil
		})
		if err != nil {
			return err
		}
		for _, data := range held {
			if err := do(data); err != nil {
				return err
			}
		}
	}
	return nil
}

// exportComments writes the comments on the page at p, the first first,
// and passes one that does not open.
func (s *Store) exportComments(ctx context.Context, org grn.GRN, p exportedPlace, name string, w orgexport.Writer) error {
	list, err := orgexport.NewList(w, name)
	if err != nil {
		return err
	}
	pid := mustID(p.id)
	on := grn.New(org.Identifier, "document", p.id)
	if p.tasked {
		on.ServiceType = "task"
	}
	for after := int64(0); ; {
		var some []document.KeptComment
		var shut []string
		var next int64
		var more bool
		err := w.Read(ctx, func(ctx context.Context) (err error) {
			some, shut, next, more, err = s.keptComments(ctx, org, pid, after, orgexport.PageSize)
			return err
		})
		if err != nil {
			return err
		}
		for _, id := range shut {
			w.Pass(orgexport.Item{Kind: orgexport.KindComment, ID: id, On: on})
		}
		for _, c := range some {
			if err := list.Add(c); err != nil {
				return err
			}
		}
		if !more {
			return list.Close()
		}
		after = next
	}
}

// keptComments answers the comments on the page pid after the one whose
// number is after, at most most of them, the first first, the IDs of
// those that do not open, and the number of the last one read where more
// may follow.
func (s *Store) keptComments(ctx context.Context, org grn.GRN, pid pgtype.UUID, after int64, most int) (
	some []document.KeptComment, shutIDs []string, next int64, more bool, err error,
) {
	q := s.reads()
	rows, err := q.ExportComments(ctx, db.ExportCommentsParams{NodeID: pid, After: pgtype.Int8{Int64: after, Valid: true}, Most: int32(most)})
	if err != nil {
		return nil, nil, 0, false, pgxerr.Classify(err, "read the comments on a page as they are kept", nil, nil)
	}
	next = after
	for _, r := range rows {
		next = r.Seq.Int64
		c, place, err := q.openComment(ctx, ofOrg(org), pid, saidRow{
			ID: r.ID, ThreadID: r.ThreadID, Seq: r.Seq, AuthorGrn: r.AuthorGrn, Body: r.Body, BodySealed: r.BodySealed, Place: r.Place,
			KeyVersion: r.KeyVersion, CreatedAt: r.CreatedAt, EditedAt: r.EditedAt, Deleted: r.Deleted,
			ResolvedBy: r.ResolvedBy, ResolvedAt: r.ResolvedAt,
		})
		if shut(err) {
			shutIDs = append(shutIDs, uuidString(r.ID))
			continue
		}
		if err != nil {
			return nil, nil, 0, false, err
		}
		said := document.KeptComment{
			ID: c.ID, Thread: c.Thread, By: c.Author, At: c.At, EditedAt: c.EditedAt, Body: c.Body, On: place, Deleted: c.Deleted,
		}
		if c.Resolved != nil {
			said.ResolvedBy, said.ResolvedAt = c.Resolved.By, &c.Resolved.At
		}
		some = append(some, said)
	}
	return some, shutIDs, next, len(rows) == most, nil
}

func (s *Store) exportShares(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	return orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/document-shares.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		from, err := exportedAfter(after)
		if err != nil {
			return nil, err
		}
		rows, err := s.reads().ExportShares(ctx, db.ExportSharesParams{OrgGrn: org.String(), After: from, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, "read the shares for the organization's file", nil, nil)
	})
}
