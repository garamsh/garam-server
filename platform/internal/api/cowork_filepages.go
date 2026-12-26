package api

import (
	"net/http"

	"github.com/garamsh/garam/lib/cowork"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/google/uuid"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
)

// The bounds of one call of the files list: the files of one page, and
// how many batches of that many it opens and asks the policy service
// about before it answers with what it has and a token to read on.
const (
	maxFilePages = cowork.PageSize
	fileRounds   = 3
)

// listFilePages answers one page of the organization's files the caller
// may read, the latest changed first.
func (s *Server) listFilePages(w http.ResponseWriter, r *http.Request, c *caller, params apigen.ListCoworkPagesParams) {
	if chatQuery(params.Parent) != "" || set(params.Trashed) || set(params.Recent) || set(params.WithoutFiles) {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "files takes no parent, trashed, recent or withoutFiles"))
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, maxFilePages)
	if err != nil {
		writeError(w, err)
		return
	}
	after, err := fileCursor(p.After)
	if err != nil {
		writeError(w, err)
		return
	}
	nodes, next, err := s.readableFiles(r, c, after, p.Size)
	if err != nil {
		writeError(w, err)
		return
	}
	a, err := s.accessOf(r, c, nodes)
	if err != nil {
		writeError(w, err)
		return
	}
	titles, err := s.parentTitles(r.Context(), r, c, nodes)
	if err != nil {
		writeError(w, err)
		return
	}
	out := pageList(nodes, a, next)
	setParentTitles(out.Pages, titles)
	writeJSON(w, http.StatusOK, out)
}

func set(flag *bool) bool { return flag != nil && *flag }

// fileCursor is where a page of the files list ended.
func fileCursor(c listfilter.Cursor) (document.Cursor, error) {
	if c.IsZero() {
		return document.Cursor{}, nil
	}
	at, err := c.Time()
	if _, bad := uuid.Parse(c.ID); err != nil || bad != nil {
		return document.Cursor{}, listfilter.ErrToken
	}
	return document.Cursor{At: at, ID: c.ID}, nil
}

// readableFiles answers at most size files after the cursor that the
// caller may read, and the token that reads on, nil at the end. A token
// follows the last file opened, so a list of files the caller may not
// read is read on past them, and one changed meanwhile, being newer
// than the token, is not met again.
func (s *Server) readableFiles(r *http.Request, c *caller, after document.Cursor, size int) ([]document.Node, *string, error) {
	visible := s.visible(r, c)
	var kept []document.Node
	token := func(n document.Node) *string {
		t := listfilter.At(n.ChangedAt, n.ID).Token()
		return &t
	}
	for round := 1; ; round++ {
		// One more than is opened tells whether another follows.
		batch, err := s.cowork.Files(r.Context(), c.org, after, size+1)
		if err != nil {
			return nil, nil, err
		}
		more := len(batch) > size
		batch = batch[:min(len(batch), size)]
		shown, err := visible(r.Context(), batch)
		if err != nil {
			return nil, nil, err
		}
		kept = append(kept, shown...)
		if len(kept) > size {
			return kept[:size], token(kept[size-1]), nil
		}
		if !more {
			return kept, nil, nil
		}
		last := batch[len(batch)-1]
		if len(kept) == size || round == fileRounds {
			return kept, token(last), nil
		}
		after = document.Cursor{At: last.ChangedAt, ID: last.ID}
	}
}

// setParentTitles puts on each page the title of the page above it,
// where titles holds one.
func setParentTitles(pages []apigen.CoworkPage, titles map[string]string) {
	for i := range pages {
		if parent := pages[i].Parent; parent != nil {
			if title, ok := titles[*parent]; ok {
				pages[i].ParentTitle = &title
			}
		}
	}
}
