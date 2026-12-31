package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// The operations that change a page by its blocks and take changes back
// (ADR-0356 decision 13, ADR-0380): every edit lands at once, and the
// versions take a mistake back.

// causeNoted is the kind of a cause whose writer gave a note and named
// no item. The pinned description has no name for it yet.
const causeNoted apigen.CoworkPageCauseKind = "edit"

// memory is the bot whose memory a page is in and its home page there,
// the zero value for a page that is in none.
type memory struct {
	bot  grn.GRN
	home string
}

// coworkPastOn is coworkOn for a route on a page's blocks or its past,
// which a page of a bot's memory has too (garam's ADR-0363 decision
// 10). Such a page is reached by its bot and by the bot's owner
// (ownsMemory), and is unknown to anyone else. A bot's write is counted
// where counted is set.
func (s *Server) coworkPastOn(r *http.Request, orgSlug apigen.Org, action, id string, who func(*http.Request) (*user.User, error), counted bool) (*caller, memory, error) {
	c, err := s.coworkOn(r, orgSlug, action, id, who)
	if err != nil {
		return nil, memory{}, err
	}
	name, home, err := s.cowork.MemoryOf(r.Context(), c.org, id)
	if err != nil {
		return nil, memory{}, err
	}
	in := memory{}
	if home != "" {
		in = memory{bot: registration.NewBotGRN(c.org, name), home: home}
		if c.user.GRN.String() != in.bot.String() {
			owns, err := s.ownsMemory(r, c, in.bot)
			if err != nil {
				return nil, memory{}, err
			}
			if !owns {
				return nil, memory{}, document.ErrUnknownNode
			}
		}
	}
	if counted {
		err = s.admitBot(r.Context(), c)
	}
	return c, in, err
}

// grantTries is how often a call that changes several pages asks who
// may change them, where that changes before it is made.
const grantTries = 3

// pageGiven is [Server.givenOne] of the page id, or of the page of a
// memory, before its blocks or its file are answered.
func (s *Server) pageGiven(r *http.Request, c *caller, id string, in memory) error {
	if forRun(r) == nil {
		return nil
	}
	var n document.Node
	var err error
	if in.home != "" {
		n, err = s.cowork.MemoryNode(r.Context(), c.org, in.bot, id)
	} else {
		n, err = s.cowork.Node(r.Context(), c.org, id)
	}
	if err != nil {
		return err
	}
	return s.givenOne(r, n.Outside)
}

// granted runs do with the pages a revert or a take-back of the page id
// may change that the policy service lets the caller write, each asked
// on its own. do refuses a page that is not among them, and is run
// again where their restrictions changed since they were asked about, and
// with whom the pages are shared for the tasks it gives back.
func (s *Server) granted(r *http.Request, c *caller, id, reach string, under bool, do func(document.Grant) error) error {
	var err error
	for range grantTries {
		var w document.Writes
		if w, err = s.cowork.Writes(r.Context(), c.org, id, reach, under); err != nil {
			return err
		}
		may, err2 := visible(s, r, c, org.ActionDocumentWrite, w.Pages, func(id string) grn.GRN { return docOf(c.org, id) })
		if err2 != nil {
			return err2
		}
		g := document.Grant{Pages: make(map[string]bool, len(may)), Stamp: w.Stamp}
		for _, id := range may {
			g.Pages[id] = true
		}
		err = do(g)
		var unasked *document.UnaskedError
		if errors.As(err, &unasked) {
			if g.Tasks, err = s.givingBack(r, c, unasked.To); err != nil {
				return err
			}
			err = do(g)
		}
		if !errors.Is(err, document.ErrGrant) {
			return err
		}
	}
	return err
}

// hideCauses leaves out of versions the pages their changes were for
// that the caller may not read: a history does not say of a page that
// it is there.
func (s *Server) hideCauses(r *http.Request, c *caller, versions []document.NodeVersion) error {
	var pages []string
	for _, v := range versions {
		for _, change := range v.Causes {
			if p := change.Why.Page; p != "" && !slices.Contains(pages, p) {
				pages = append(pages, p)
			}
		}
	}
	if len(pages) == 0 {
		return nil
	}
	reads, err := visible(s, r, c, org.ActionDocumentRead, pages, func(id string) grn.GRN { return docOf(c.org, id) })
	if err != nil {
		return err
	}
	for _, v := range versions {
		for i := range v.Causes {
			if why := &v.Causes[i].Why; !slices.Contains(reads, why.Page) {
				why.Page = ""
			}
		}
	}
	return nil
}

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
	c, in, err := s.coworkPastOn(r, orgSlug, org.ActionDocumentRead, id, s.actor, false)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.pageGiven(r, c, id, in); err != nil {
		writeError(w, err)
		return
	}
	version, blocks, err := s.cowork.Blocks(r.Context(), c.org, id, in.home)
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
	c, in, err := s.coworkPastOn(r, orgSlug, org.ActionDocumentWrite, id, s.actor, false)
	if err != nil {
		writeError(w, err)
		return
	}
	// An edit writes blocks alone, and one that names a value a task's
	// moves write is refused as any other write of it is.
	var body struct {
		apigen.CoworkPageEdit
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if err := document.CheckNamed(body.Properties); err != nil {
		writeError(w, err)
		return
	}
	edit, err := s.pageEdit(r, c, body.CoworkPageEdit)
	if err == nil {
		err = s.admitErrand(r.Context(), c)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	var before document.Node
	if in.home != "" {
		before, err = s.cowork.MemoryNode(r.Context(), c.org, in.bot, id)
	} else {
		before, err = s.cowork.Node(r.Context(), c.org, id)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	var answer document.EditAnswer
	if editor := c.user.GRN.String(); isRegisteredBot(c.user) {
		answer, err = s.coworkEdits.Edit(r.Context(), c.org, editor, before.ID, in.home, edit)
	} else {
		var answers []document.EditAnswer
		if err = s.writes(r, c, before.ID, func(to document.NodeStore, who string) (err error) {
			answers, _, err = to.EditBlocks(r.Context(), c.org, who, before.ID, in.home, false, []document.PageEdit{edit})
			return err
		}); err == nil {
			answer, err = answers[0], answers[0].Err
		}
	}
	if err != nil {
		writeError(w, err)
		return
	}
	if !answer.Applied() {
		out := apigen.CoworkPageEditAnswer{Outcome: apigen.CoworkPageEditRetry}
		if answer.Reason != document.RetryFull {
			// The pinned description has no reason for one past what
			// waits: retryAt alone says when to send it again.
			reason := apigen.CoworkPageEditAnswerReason(answer.Reason)
			out.Reason, out.Blocks = &reason, &answer.Blocks
		}
		if !answer.RetryAt.IsZero() {
			out.RetryAt = &answer.RetryAt
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	writeJSON(w, http.StatusOK, apigen.CoworkPageEditAnswer{Outcome: apigen.CoworkPageEditApplied, Version: &answer.Version})
}

// RevertCoworkPage takes a page, or it and the pages under it, back to
// a version or a moment.
func (s *Server) RevertCoworkPage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, in, err := s.coworkPastOn(r, orgSlug, org.ActionDocumentWrite, id, s.actor, true)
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
	var reverted []document.Reverted
	ctx, raised := s.recording(r.Context())
	if err := s.granted(r, c, id, in.home, to.Under, func(g document.Grant) (err error) {
		to.Grant = g
		reverted, err = s.cowork.Revert(ctx, c.org, c.user.GRN.String(), id, in.home, to)
		return err
	}); err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitRaised(r.Context(), raised, c.org.String()); err != nil {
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

// TakeBackCoworkPageChanges takes back one person's or one bot's
// changes to a page since a version.
func (s *Server) TakeBackCoworkPageChanges(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkPageID) {
	c, in, err := s.coworkPastOn(r, orgSlug, org.ActionDocumentWrite, id, s.actor, true)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkPageTakeBack
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	var version int
	var kept []string
	ctx, raised := s.recording(r.Context())
	if err := s.granted(r, c, id, in.home, false, func(g document.Grant) (err error) {
		version, kept, err = s.cowork.TakeBack(ctx, c.org, c.user.GRN.String(), id, in.home, document.TakeBack{
			Principal: body.Principal, Since: body.Since, Note: chatQuery(body.Note), Grant: g,
		})
		return err
	}); err != nil {
		writeError(w, err)
		return
	}
	if err := s.awaitRaised(r.Context(), raised, c.org.String()); err != nil {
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
	c, in, err := s.coworkPastOn(r, orgSlug, org.ActionDocumentWrite, id, s.actor, true)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkVersionName
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	v, err := s.cowork.NameVersion(r.Context(), c.org, id, in.home, version, body.Name)
	if err == nil && !tells(c.user) {
		v = document.NodeVersion{Version: v.Version, Kind: v.Kind, Name: body.Name, Authors: []string{}}
	}
	if err == nil {
		err = s.hideCauses(r, c, []document.NodeVersion{v})
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, versionToPageAPI(v, false))
}
