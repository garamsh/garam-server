package api

import (
	"net/http"
	"strings"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
)

// The operations that change a page by its blocks and take changes back
// (ADR-0356 decision 13, ADR-0380): every edit lands at once, and the
// versions take a mistake back.

// causeNoted is the kind of a cause whose writer gave a note and named
// no item. The pinned description has no name for it yet.
const causeNoted apigen.CoworkPageCauseKind = "edit"

func causeToAPI(c document.Change) apigen.CoworkPageCause {
	out := apigen.CoworkPageCause{
		By: c.By, Kind: apigen.CoworkPageCauseKind(c.Why.Kind), Note: optional(c.Why.Note), Page: optional(c.Why.Page),
		Principal: optional(c.Why.Principal),
	}
	if c.Why.Kind == "" {
		out.Kind = causeNoted
	}
	if c.Why.Version > 0 {
		out.Version = &c.Why.Version
	}
	if !c.Why.At.IsZero() {
		out.At = &c.Why.At
	}
	return out
}

// ListCoworkPageBlocks lists a page's blocks with their IDs.
func (s *Server) ListCoworkPageBlocks(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, err := s.coworkBotCallOn(r, orgSlug, org.ActionDocumentRead, id)
	if err != nil {
		writeError(w, err)
		return
	}
	version, blocks, err := s.cowork.Blocks(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.CoworkPageBlocks{Version: version, Blocks: make([]apigen.CoworkBlock, 0, len(blocks))}
	for _, b := range blocks {
		out.Blocks = append(out.Blocks, apigen.CoworkBlock{Id: b.ID, Text: b.Text})
	}
	writeJSON(w, http.StatusOK, out)
}

// pageEdit reads an edit. The item it names as its cause is one the
// caller may read: a history does not say of a page that it is there to
// someone who was not told.
func (s *Server) pageEdit(r *http.Request, c *caller, body apigen.CoworkPageEdit) (document.PageEdit, error) {
	if body.Version < 1 {
		return document.PageEdit{}, document.ErrVersion
	}
	note, err := document.Note(chatQuery(body.Note))
	if err != nil {
		return document.PageEdit{}, err
	}
	edit := document.PageEdit{Why: document.Cause{Note: note}, Blocks: make([]document.BlockEdit, 0, len(body.Blocks))}
	if cause := chatQuery(body.Cause); cause != "" {
		if err := s.mayOn(r, c, cause, org.ActionDocumentRead); err != nil {
			return document.PageEdit{}, err
		}
		item, err := s.cowork.Node(r.Context(), c.org, cause)
		if err != nil {
			return document.PageEdit{}, err
		}
		edit.Why.Kind, edit.Why.Page = document.CauseItem, item.ID
	}
	for _, b := range body.Blocks {
		edit.Blocks = append(edit.Blocks, document.BlockEdit{
			Block: chatQuery(b.Block), After: chatQuery(b.After), Was: b.Was, Text: b.Text,
		})
	}
	return edit, edit.Check()
}

// EditCoworkPage changes a page's blocks. What a bot sends within two
// seconds is one write, and each edit is answered on its own.
func (s *Server) EditCoworkPage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	// The store counts a bot's edits as it writes them, so those it
	// writes together count once.
	c, err := s.coworkOn(r, orgSlug, org.ActionDocumentWrite, id, s.actor)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkPageEdit
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	edit, err := s.pageEdit(r, c, body)
	if err != nil {
		writeError(w, err)
		return
	}
	before, err := s.cowork.Node(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var answer document.EditAnswer
	if editor := c.user.GRN.String(); isRegisteredBot(c.user) {
		answer, err = s.coworkEdits.Edit(r.Context(), c.org, editor, before.ID, edit)
	} else {
		var answers []document.EditAnswer
		if answers, _, err = s.cowork.EditBlocks(r.Context(), c.org, editor, before.ID, false, []document.PageEdit{edit}); err == nil {
			answer, err = answers[0], answers[0].Err
		}
	}
	if err != nil {
		writeError(w, err)
		return
	}
	if !answer.Applied() {
		reason := apigen.CoworkPageEditAnswerReason(answer.Reason)
		out := apigen.CoworkPageEditAnswer{Outcome: apigen.CoworkPageEditRetry, Reason: &reason, Blocks: &answer.Blocks}
		if !answer.RetryAt.IsZero() {
			out.RetryAt = &answer.RetryAt
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	s.wakeEdited(r, c, before, edit)
	writeJSON(w, http.StatusOK, apigen.CoworkPageEditAnswer{Outcome: apigen.CoworkPageEditApplied, Version: &answer.Version})
}

// wakeEdited wakes the bots an edit newly mentions: those its own texts
// name and the page did not, whatever was written beside it.
func (s *Server) wakeEdited(r *http.Request, c *caller, before document.Node, edit document.PageEdit) {
	var texts []string
	for _, b := range edit.Blocks {
		if b.Text != nil {
			texts = append(texts, *b.Text)
		}
	}
	after := before
	after.Body, after.Editor = strings.Join(texts, "\n"), c.user.GRN.String()
	s.wakeCowork(r.Context(), c, after, document.Wakes(&before, after))
}

// RevertCoworkPage takes a page, or it and the pages under it, back to a
// version or a moment.
func (s *Server) RevertCoworkPage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, err := s.coworkBotCallOn(r, orgSlug, org.ActionDocumentWrite, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkPageRevert
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	to := document.Revert{Under: body.Under != nil && *body.Under, Note: chatQuery(body.Note)}
	if body.Version != nil {
		if to.Version = *body.Version; to.Version < 1 {
			writeError(w, document.ErrVersion)
			return
		}
	}
	if body.At != nil {
		to.At = *body.At
	}
	if to.Under {
		if _, err := s.mayDeleteUnder(r, c, id, org.ActionDocumentWrite); err != nil {
			writeError(w, err)
			return
		}
	}
	reverted, err := s.cowork.Revert(r.Context(), c.org, c.user.GRN.String(), id, to)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.CoworkPageRevertAnswer{Pages: make([]apigen.CoworkPageReverted, 0, len(reverted))}
	for _, p := range reverted {
		page := apigen.CoworkPageReverted{Page: p.Page, Outcome: apigen.CoworkPageRevertedOutcome(p.Outcome)}
		if p.Version > 0 {
			page.Version = &p.Version
		}
		out.Pages = append(out.Pages, page)
	}
	writeJSON(w, http.StatusOK, out)
}

// TakeBackCoworkPageChanges takes back one person's or one bot's changes
// to a page since a version.
func (s *Server) TakeBackCoworkPageChanges(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, err := s.coworkBotCallOn(r, orgSlug, org.ActionDocumentWrite, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkPageTakeBack
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	version, kept, err := s.cowork.TakeBack(r.Context(), c.org, c.user.GRN.String(), id, document.TakeBack{
		Principal: body.Principal, Since: body.Since, Note: chatQuery(body.Note),
	})
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.CoworkPageTakeBackAnswer{Kept: kept}
	if version > 0 {
		out.Version = &version
	}
	writeJSON(w, http.StatusOK, out)
}

// NameCoworkPageVersion names a version of a page.
func (s *Server) NameCoworkPageVersion(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID, version int) {
	c, err := s.coworkBotCallOn(r, orgSlug, org.ActionDocumentWrite, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkVersionName
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	v, err := s.cowork.NameVersion(r.Context(), c.org, id, version, body.Name)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, versionToPageAPI(v, false))
}
