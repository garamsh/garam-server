package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The Cowork's routes for bots (ADR-0295): the nodes that link a node,
// each registered bot's own memory, and the mail that wakes a bot a
// node calls on.

// meetingWakesPerSweep bounds the wakes one sweep takes, so a backlog
// is sent over several.
const meetingWakesPerSweep = 100

// errNoMemory is a memory the caller does not reach: another bot's
// written to, or one a person does not hold iam:bot.watch on.
var errNoMemory = errorx.New(errorx.KindNotFound, "no memory of that bot here")

// memoryCall is what a memory route reads before it acts: the bot whose
// memory it is, which is the caller, or for a read a person the policy
// service allows to watch the bot, which the member who registered it
// is through the owner role on it (ADR-0351). Either holds the document
// permission the route names.
func (s *Server) memoryCall(r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, write bool) (*caller, grn.GRN, error) {
	action := org.ActionDocumentRead
	if write {
		action = org.ActionDocumentWrite
	}
	c, err := s.coworkBotCall(r, orgSlug, action)
	if err != nil {
		return nil, grn.GRN{}, err
	}
	bot := registration.NewBotGRN(c.org, slug)
	if c.user.GRN.String() == bot.String() {
		if write {
			err = s.admitBot(r.Context(), c)
		}
		return c, bot, err
	}
	if write {
		return nil, grn.GRN{}, errNoMemory
	}
	watches, err := s.allows(r, c, bot, org.ActionBotWatch)
	if err != nil {
		return nil, grn.GRN{}, err
	}
	if !watches {
		return nil, grn.GRN{}, errNoMemory
	}
	return c, bot, nil
}

// ListCoworkMemoryPages lists the pages under a page of a bot's own
// memory, or its home page's, or searches them.
func (s *Server) ListCoworkMemoryPages(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, params apigen.ListCoworkMemoryPagesParams) {
	c, bot, err := s.memoryCall(r, orgSlug, slug, false)
	if err != nil {
		writeError(w, err)
		return
	}
	var nodes []document.Node
	if q := chatQuery(params.Q); q != "" {
		nodes, err = s.cowork.SearchMemory(r.Context(), c.org, bot, q)
	} else {
		nodes, err = s.cowork.Memory(r.Context(), c.org, bot, chatQuery(params.Parent))
	}
	if err != nil {
		writeError(w, err)
		return
	}
	s.writePages(w, r, c, nodes)
}

// RememberCoworkPage makes a page in a bot's own memory.
func (s *Server) RememberCoworkPage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug) {
	c, bot, err := s.memoryCall(r, orgSlug, slug, true)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkPageDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	d, err := pageDraftFromAPI(body)
	if err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.Remember(r.Context(), c.org, bot, d)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writePage(w, r, c, http.StatusCreated, n)
}

// GetCoworkMemoryPage reads a page of a bot's own memory.
func (s *Server) GetCoworkMemoryPage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, id apigen.CoworkPageID) {
	c, bot, err := s.memoryCall(r, orgSlug, slug, false)
	if err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.MemoryNode(r.Context(), c.org, bot, id)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writePage(w, r, c, http.StatusOK, n)
}

// ChangeCoworkMemoryPage changes a page of a bot's own memory.
func (s *Server) ChangeCoworkMemoryPage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, id apigen.CoworkPageID) {
	c, bot, err := s.memoryCall(r, orgSlug, slug, true)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkPageChange
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.ChangeMemory(r.Context(), c.org, bot, id, pageChangeFromAPI(body))
	if err != nil {
		writeError(w, err)
		return
	}
	s.writePage(w, r, c, http.StatusOK, n)
}

// ForgetCoworkMemory deletes a node of a bot's own memory for good.
func (s *Server) ForgetCoworkMemory(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, id apigen.CoworkNodeID) {
	c, bot, err := s.memoryCall(r, orgSlug, slug, true)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.cowork.Forget(r.Context(), c.org, bot, id); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// wakeText is what the mail that wakes a bot says, naming the node so
// the bot's tools read it.
func wakeText(n document.Node, why document.WakeReason, titled bool) string {
	if !titled {
		// The bot may not read the page, and its title is not its to
		// read: the mail names the page and the bot's tools are refused
		// it as they are any other.
		switch why {
		case document.WakeMentioned:
			return fmt.Sprintf("You are mentioned in Cowork page %s.", n.ID)
		case document.WakeStarts:
			return fmt.Sprintf("The meeting, Cowork page %s, starts now.", n.ID)
		}
		return fmt.Sprintf("The %s, Cowork page %s, names you.", n.Kind, n.ID)
	}
	switch why {
	case document.WakeMentioned:
		return fmt.Sprintf("You are mentioned in %q, Cowork page %s.", n.Title, n.ID)
	case document.WakeStarts:
		return fmt.Sprintf("The meeting %q, Cowork page %s, starts now.", n.Title, n.ID)
	}
	return fmt.Sprintf("The %s %q, Cowork page %s, names you.", n.Kind, n.Title, n.ID)
}

// wakeCowork mails each registered bot of the organization a written
// node calls on, other than the one that wrote it, why, from whoever
// wrote it: the bot's tools read the node with its credential, so the
// mail only wakes it, as an item's move does (ADR-0275). The write
// stands whether the mail is sent or not.
func (s *Server) wakeCowork(ctx context.Context, c *caller, n document.Node, wakes []document.Wake) {
	for _, wake := range wakes {
		s.wakeBot(ctx, c.org, c.user.GRN, n, wake)
	}
}

// wakeBot mails the bot wake names, where it is a registered bot of org
// other than from.
func (s *Server) wakeBot(ctx context.Context, orgGRN, from grn.GRN, n document.Node, wake document.Wake) {
	if s.registrations == nil {
		return
	}
	bot, err := grn.Parse(wake.Who)
	if err != nil || bot.ServiceType != registration.ServiceType || bot.Organization != orgGRN.Identifier ||
		bot.String() == from.String() {
		return
	}
	titled, err := s.reads(ctx, bot, docOf(orgGRN, n.ID))
	if err != nil {
		slog.WarnContext(ctx, "a bot a Cowork node calls on was not woken",
			slog.String("node", n.ID), slog.String("bot", bot.String()), slog.String("error", err.Error()))
		return
	}
	if _, err := s.registrations.Send(ctx, bot, from, wakeText(n, wake.Reason, titled)); err != nil {
		slog.WarnContext(ctx, "a bot a Cowork node calls on was not woken",
			slog.String("node", n.ID), slog.String("bot", bot.String()), slog.String("error", err.Error()))
	}
}

// WakeMeetings wakes, every every until ctx ends, each registered bot a
// meeting names when the meeting starts (ADR-0295). A wake is taken
// once by whichever process takes it, and is sent only where the
// meeting still starts then and still names the bot.
func (s *Server) WakeMeetings(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.wakeMeetings(ctx)
		}
	}
}

func (s *Server) wakeMeetings(ctx context.Context) {
	if s.cowork == nil {
		return
	}
	due, err := s.cowork.TakeWakes(ctx, meetingWakesPerSweep)
	if err != nil {
		slog.WarnContext(ctx, "the meetings' wakes were not taken", slog.String("error", err.Error()))
		return
	}
	for _, w := range due {
		n, err := s.cowork.Node(ctx, w.Org, w.Node)
		if err != nil || n.TrashedAt != nil {
			continue
		}
		at, ok := document.Starts(n)
		if !ok || !at.Equal(w.At) || !slices.Contains(document.CalledOn(n), w.Who) {
			continue
		}
		from, err := grn.Parse(n.Editor)
		if err != nil {
			continue
		}
		s.wakeBot(ctx, w.Org, from, n, document.Wake{Who: w.Who, Reason: document.WakeStarts})
	}
}
