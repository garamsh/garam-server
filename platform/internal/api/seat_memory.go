package api

import (
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

const (
	// maxMemories is how many pages of memory, with their text, one read
	// answers.
	maxMemories = 20
	// maxMoved is how many pages a PC names at once as taken over.
	maxMoved = 100
)

// myMemories answers the bots whose memory is the signed-in person's, a
// member of their organizations still or not. No policy is asked
// (ADR-0393 decision 10).
func (s *Server) myMemories(r *http.Request) ([]registration.Remembering, error) {
	u, err := s.currentUser(r)
	if err != nil {
		return nil, err
	}
	if s.registrations == nil || s.cowork == nil {
		return nil, errorx.New(errorx.KindUnavailable, "the memory of bots is not configured")
	}
	return s.registrations.Memories(r.Context(), u.GRN)
}

// ListMyBotMemories answers the pages of the memory of the signed-in
// person's bots.
func (s *Server) ListMyBotMemories(w http.ResponseWriter, r *http.Request, params apigen.ListMyBotMemoriesParams) {
	mine, err := s.myMemories(r)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, maxMemories)
	if err != nil {
		writeError(w, err)
		return
	}
	var bots []grn.GRN
	of := map[grn.GRN]registration.Remembering{}
	for _, m := range mine {
		if params.Bot == nil || *params.Bot == m.Bot.String() {
			bots, of[m.Bot] = append(bots, m.Bot), m
		}
	}
	out := apigen.MyBotMemoryList{Pages: []apigen.MyBotMemory{}}
	if len(bots) == 0 {
		writeJSON(w, http.StatusOK, out)
		return
	}
	f := p.Filter()
	pages, err := s.cowork.Remembered(r.Context(), bots, f.After, f.Limit)
	if err != nil {
		writeError(w, err)
		return
	}
	pages, out.NextPageToken = listfilter.Cut(pages, p, func(m document.Remembered) listfilter.Cursor { return listfilter.At(m.CreatedAt, m.ID) })
	for _, m := range pages {
		out.Pages = append(out.Pages, apigen.MyBotMemory{
			Id: m.ID, Organization: contactName(seat.Named{GRN: of[m.Bot].Organization, Name: of[m.Bot].OrganizationName}),
			Bot:  contactName(seat.Named{GRN: m.Bot, Name: of[m.Bot].Name}),
			Path: m.Path, Title: m.Title, Body: m.Body, Version: m.Version, ChangedAt: m.ChangedAt,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// DeleteMyBotMemory deletes for good a page of the memory of a bot of the
// signed-in person's, with what is under it.
func (s *Server) DeleteMyBotMemory(w http.ResponseWriter, r *http.Request, id apigen.CoworkPageID) {
	mine, err := s.myMemories(r)
	if err != nil {
		writeError(w, err)
		return
	}
	bots := make([]grn.GRN, len(mine))
	for i, m := range mine {
		bots[i] = m.Bot
	}
	if err := s.cowork.ForgetOf(r.Context(), bots, id); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ForgetMovedMemory deletes what of a bot's memory its PC has taken over,
// for the bot alone.
func (s *Server) ForgetMovedMemory(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug) {
	c, bot, err := s.memoryCall(r, orgSlug, slug, true)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.MovedMemory
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if n := len(body.Pages); n == 0 || n > maxMoved {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "1 to 100 pages are named at once"))
		return
	}
	moved := make([]document.MovedPage, len(body.Pages))
	for i, p := range body.Pages {
		moved[i] = document.MovedPage{ID: p.Id, Version: p.Version}
	}
	kept, err := s.cowork.ForgetMoved(r.Context(), c.org, bot, moved)
	if err != nil {
		writeError(w, err)
		return
	}
	if kept == nil {
		kept = []string{}
	}
	writeJSON(w, http.StatusOK, apigen.MovedMemoryKept{Kept: kept})
}
