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

// errNoMemory is a memory the caller does not reach: another bot's, a
// bot that is not registered, or a member's who does not own it.
var errNoMemory = errorx.New(errorx.KindNotFound, "no memory of that bot here")

// ListCoworkBacklinks lists the nodes that link a node.
func (s *Server) ListCoworkBacklinks(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, id apigen.CoworkNodeID) {
	c, err := s.coworkBotCall(r, orgSlug, org.ActionDocumentRead)
	if err != nil {
		writeError(w, err)
		return
	}
	nodes, err := s.cowork.Backlinks(r.Context(), c.org, id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.CoworkNodeList{Nodes: nodesToAPI(nodes)})
}

// memoryCall is what a memory route reads before it acts: the bot whose
// memory it is, which is the caller, or for a read the member who owns
// it. Either holds the document permission the route names.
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
		return c, bot, nil
	}
	if write || s.registrations == nil {
		return nil, grn.GRN{}, errNoMemory
	}
	held, err := s.registrations.Get(r.Context(), bot)
	if errorx.IsKind(err, errorx.KindNotFound) {
		return nil, grn.GRN{}, errNoMemory
	}
	if err != nil {
		return nil, grn.GRN{}, err
	}
	if held.Owner.String() != c.user.GRN.String() || held.Organization.String() != c.org.String() {
		return nil, grn.GRN{}, errNoMemory
	}
	return c, bot, nil
}

// ListCoworkMemory lists or searches a bot's own memory.
func (s *Server) ListCoworkMemory(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, params apigen.ListCoworkMemoryParams) {
	c, bot, err := s.memoryCall(r, orgSlug, slug, false)
	if err != nil {
		writeError(w, err)
		return
	}
	nodes, err := s.cowork.Memory(r.Context(), c.org, bot, chatQuery(params.Parent), chatQuery(params.Q))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.CoworkNodeList{Nodes: nodesToAPI(nodes)})
}

// RememberCowork makes a node in a bot's own memory.
func (s *Server) RememberCowork(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug) {
	c, bot, err := s.memoryCall(r, orgSlug, slug, true)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkNodeDraft
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.Remember(r.Context(), c.org, bot, draftFromAPI(body))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, nodeToAPI(n, true))
}

// GetCoworkMemory reads a node of a bot's own memory.
func (s *Server) GetCoworkMemory(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, id apigen.CoworkNodeID) {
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
	writeJSON(w, http.StatusOK, nodeToAPI(n, true))
}

// ChangeCoworkMemory changes a node of a bot's own memory.
func (s *Server) ChangeCoworkMemory(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, slug apigen.RegisteredBotSlug, id apigen.CoworkNodeID) {
	c, bot, err := s.memoryCall(r, orgSlug, slug, true)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.CoworkNodeChange
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	n, err := s.cowork.ChangeMemory(r.Context(), c.org, bot, id, changeFromAPI(body))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nodeToAPI(n, true))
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
func wakeText(n document.Node, why document.WakeReason) string {
	switch why {
	case document.WakeMentioned:
		return fmt.Sprintf("You are mentioned in %q (%s), Cowork node %s.", n.Name, n.Path, n.ID)
	case document.WakeStarts:
		return fmt.Sprintf("The meeting %q (%s), Cowork node %s, starts now.", n.Name, n.Path, n.ID)
	}
	return fmt.Sprintf("The %s %q (%s), Cowork node %s, names you.", n.Type, n.Name, n.Path, n.ID)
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
	if _, err := s.registrations.Send(ctx, bot, from, wakeText(n, wake.Reason)); err != nil {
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
		if err != nil || document.InTrash(n.Path) {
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

// draftFromAPI reads a node draft.
func draftFromAPI(body apigen.CoworkNodeDraft) document.NodeDraft {
	d := document.NodeDraft{
		Parent: chatQuery(body.Parent), Name: body.Name, Body: body.Body, Drawer: drawerFromAPI(body.Drawer),
		Schedule: scheduleFromAPI(body.Schedule), Todo: todoFromAPI(body.Todo),
	}
	if body.Type != nil {
		d.Type = document.NodeType(*body.Type)
	}
	if body.Properties != nil {
		d.Properties = document.Properties(*body.Properties)
	}
	return d
}

// changeFromAPI reads a node change; properties present and empty are
// none.
func changeFromAPI(body apigen.CoworkNodeChange) document.NodeChange {
	ch := document.NodeChange{
		Body: body.Body, Drawer: drawerFromAPI(body.Drawer), Schedule: scheduleFromAPI(body.Schedule), Todo: todoFromAPI(body.Todo),
	}
	if body.Version != nil {
		ch.Version = *body.Version
	}
	if body.Properties != nil {
		ch.Properties = document.Properties(*body.Properties)
		if ch.Properties == nil {
			ch.Properties = document.Properties{}
		}
	}
	return ch
}

// botAccountable makes the owner of a registered bot that writes a
// to-do naming no one accountable the member who answers for it, since
// a bot never does (ADR-0294, ADR-0295). A member's write is left as
// it is.
func (s *Server) botAccountable(ctx context.Context, c *caller, t **document.Todo) error {
	if !isRegisteredBot(c.user) || *t != nil && (*t).Accountable != "" {
		return nil
	}
	if s.registrations == nil {
		return document.ErrAccountable
	}
	held, err := s.registrations.Get(ctx, c.user.GRN)
	if err != nil {
		return err
	}
	todo := document.Todo{}
	if *t != nil {
		todo = **t
	}
	todo.Accountable = held.Owner.String()
	*t = &todo
	return nil
}
