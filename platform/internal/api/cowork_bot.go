package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/asking"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/outside"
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
// written to, or one of a bot that is not the person's.
var errNoMemory = errorx.New(errorx.KindNotFound, "no memory of that bot here")

// ownsMemory says whether c is the person whose bot's memory it is,
// asking themself, which the end of a registration does not change. The
// memory is that person's and no policy is asked, so that no permit an
// organization writes opens it (ADR-0393 decision 10). A bot that is
// not registered has nobody.
func (s *Server) ownsMemory(r *http.Request, c *caller, bot grn.GRN) (bool, error) {
	if s.registrations == nil || !c.user.InPerson() {
		return false, nil
	}
	owner, err := s.registrations.MemoryOwner(r.Context(), bot)
	switch {
	case errorx.IsKind(err, errorx.KindNotFound):
		return false, nil
	case err != nil:
		return false, err
	}
	return owner.String() == c.user.GRN.String(), nil
}

// remembering has a run of the bot reach its own memory without the
// policy questions of who asked in it: the route's on the organization,
// and those of the pages that are in that memory.
func (s *Server) remembering(r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, action string) {
	if s.cowork == nil {
		return
	}
	of := orgGRN(orgSlug)
	held := map[grn.GRN]bool{}
	var mu sync.Mutex
	asking.Remembering(r.Context(), asking.Memory{
		Bot: registration.NewBotGRN(of, slug), Org: of, Action: action,
		Holds: func(ctx context.Context, page grn.GRN) (bool, error) {
			if page != docOf(of, page.Identifier) {
				return false, nil
			}
			mu.Lock()
			defer mu.Unlock()
			if in, read := held[page]; read {
				return in, nil
			}
			bot, _, err := s.cowork.MemoryOf(ctx, of, page.Identifier)
			if err != nil && !errorx.IsKind(err, errorx.KindNotFound) {
				return false, err
			}
			held[page] = err == nil && bot == slug
			return held[page], nil
		},
	})
}

// memoryCall is what a memory route reads before it acts: the bot whose
// memory it is, which is the caller, or for a read the bot's owner.
// Either holds the document permission the route names. What a bot read in
// Slack is kept three days at most, so a run of a call from there writes no
// memory (ADR-0478 decision 12).
func (s *Server) memoryCall(r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, write bool) (*caller, grn.GRN, error) {
	action := org.ActionDocumentRead
	if write {
		action = org.ActionDocumentWrite
	}
	s.remembering(r, orgSlug, slug, action)
	c, err := s.coworkBotCall(r, orgSlug, action)
	if err != nil {
		return nil, grn.GRN{}, err
	}
	if at := forRun(r); write && at != nil && at.run.Kind == botrun.KindSlack {
		return nil, grn.GRN{}, errRunRestricted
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
	owns, err := s.ownsMemory(r, c, bot)
	if err != nil {
		return nil, grn.GRN{}, err
	}
	if !owns {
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
	n, err := s.remember(r, c, bot, d)
	if err != nil {
		writeError(w, err)
		return
	}
	s.writePage(w, r, c, http.StatusCreated, n, saidOf(d))
}

// remember makes a page of bot's memory. What was made is answered as a
// read of it, so it waits until the policy service knows the page.
func (s *Server) remember(r *http.Request, c *caller, bot grn.GRN, d document.NodeDraft) (document.Node, error) {
	if err := s.namedDraft(r, c.org, &d); err != nil {
		return document.Node{}, err
	}
	ctx, raised := s.recording(r.Context())
	n, err := s.cowork.Remember(ctx, c.org, bot, d)
	if err != nil {
		return document.Node{}, err
	}
	return n, s.awaitRaised(r.Context(), raised, c.org.String())
}

// GetCoworkMemoryPage reads a page of a bot's own memory.
func (s *Server) GetCoworkMemoryPage(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, id apigen.CoworkPageID) {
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
	s.writePage(w, r, c, http.StatusOK, n, said{})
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
	sent := said{title: body.Title, body: body.Body}
	if body.Body, err = s.namedText(r, c.org, body.Body); err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.ChangeMemory(r.Context(), c.org, bot, id, pageChangeFromAPI(body))
	if err != nil {
		writeError(w, err)
		return
	}
	s.writePage(w, r, c, http.StatusOK, n, sent)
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

// wakeForMeeting mails the bot who that a meeting, the page n, starts,
// where who is a registered bot of org: nothing else in Cowork wakes a
// bot (garam ADR-0377 decision 14). The mail names the page by its ID
// alone, since it is kept in plaintext in the message queue, where a
// title is not to stand (ADR-0379).
func (s *Server) wakeForMeeting(ctx context.Context, orgGRN, from grn.GRN, n document.Node, who string) {
	if s.registrations == nil {
		return
	}
	bot, err := grn.Parse(who)
	if err != nil || bot.ServiceType != registration.ServiceType || bot.Organization != orgGRN.Identifier ||
		bot.String() == from.String() {
		return
	}
	if _, err := s.registrations.Send(outside.ByGaram(ctx), bot, from, fmt.Sprintf("The meeting, Cowork page %s, starts now.", n.ID)); err != nil {
		slog.WarnContext(ctx, "a bot a meeting calls on was not woken",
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
	// Whether each organization has Cowork off is read before its wakes
	// are taken, so that one that cannot be read loses none.
	off := map[grn.GRN]bool{}
	due, err := s.cowork.TakeWakes(ctx, meetingWakesPerSweep, func(ctx context.Context, org grn.GRN) (err error) {
		off[org], err = s.coworkOff(ctx, org)
		return err
	})
	if err != nil {
		slog.WarnContext(ctx, "the meetings' wakes were not taken", slog.String("error", err.Error()))
		return
	}
	for _, w := range due {
		// A meeting that comes due while Cowork is off calls nobody,
		// then or later: its wake is taken all the same.
		if off[w.Org] {
			continue
		}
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
		s.wakeForMeeting(ctx, w.Org, from, n, w.Who)
	}
}
