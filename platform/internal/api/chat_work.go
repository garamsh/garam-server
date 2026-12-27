package api

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/chat"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var errTooManyWorkStreams = errorx.New(errorx.KindResourceExhausted, "too many work streams are open; close one and open it again")

// workViews is how the routes of a person's works read them: the store,
// and how often a stream reads it, writes a line with nothing in it and
// asks again what its caller may read.
type workViews struct {
	store   chat.WorkViews
	gather  time.Duration
	beat    time.Duration
	recheck time.Duration
	streams streamLimit
}

// WithChatWorks gives the server the works of the organizations' chats
// (ADR-0418). A server without them answers their routes unavailable and
// lists conversations without them.
func (s *Server) WithChatWorks(store chat.WorkViews, gather, beat, recheck time.Duration) *Server {
	s.works = &workViews{store: store, gather: gather, beat: beat, recheck: recheck, streams: newStreamLimit()}
	return s
}

// workChat is the chat call of a route of a person's works.
func (s *Server) workChat(r *http.Request, orgSlug apigen.Org) (*caller, error) {
	c, err := s.chatCall(r, orgSlug, org.ActionChatRead)
	if err != nil {
		return nil, err
	}
	if s.works == nil {
		return nil, errorx.New(errorx.KindUnavailable, "chat works are not configured")
	}
	return c, nil
}

// mayReadSteps refuses a caller who may no longer chat with the bot,
// which every read of a step or an output asks (ADR-0418 decision 5).
func (s *Server) mayReadSteps(r *http.Request, c *caller, botGRN string) error {
	target, err := grn.Parse(botGRN)
	if err != nil {
		return chat.ErrNoTurn
	}
	allowed, err := s.allows(r, c, target, org.ActionBotChat)
	if err != nil {
		return err
	}
	if !allowed {
		return errorx.New(errorx.KindPermissionDenied, "insufficient role")
	}
	return nil
}

// ListChatWorks lists the works of one of the caller's conversations.
func (s *Server) ListChatWorks(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.ListChatWorksParams) {
	c, err := s.workChat(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	p, err := listfilter.ParsePage(params.PageSize, params.PageToken, chat.WorksPageSize)
	if err != nil {
		writeError(w, err)
		return
	}
	works, next, err := s.works.store.Works(r.Context(), c.org, c.user.GRN, params.With, p)
	if err != nil {
		writeError(w, err)
		return
	}
	now := time.Now().UTC()
	out := apigen.ChatWorkList{Now: &now, Works: make([]apigen.ChatWork, 0, len(works)), NextPageToken: next}
	for _, v := range works {
		out.Works = append(out.Works, workToAPI(v, true))
	}
	writeJSON(w, http.StatusOK, out)
}

// GetChatWork reads the work of one of the caller's messages with its
// steps.
func (s *Server) GetChatWork(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, message string) {
	c, err := s.workChat(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	// Whose bot it is comes first, so that another's message is not
	// told from none by what its bot allows.
	found, err := s.works.store.WorkOf(r.Context(), c.org, c.user.GRN, message, map[string]bool{})
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.mayReadSteps(r, c, found.Bot); err != nil {
		writeError(w, err)
		return
	}
	v, err := s.works.store.WorkOf(r.Context(), c.org, c.user.GRN, message, nil)
	if err != nil {
		writeError(w, err)
		return
	}
	now := time.Now().UTC()
	out := detailToAPI(v)
	out.Now = &now
	writeJSON(w, http.StatusOK, out)
}

// StopChatWork stops the work of one of the caller's messages. The right
// to chat with the bot is not asked (ADR-0418 decision 7).
func (s *Server) StopChatWork(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, message string) {
	c, err := s.workChat(r, orgSlug)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.works.store.Stop(r.Context(), c.org, c.user.GRN, message); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// workCaller is who may follow the works of the conversation with bot:
// its person, holding iam:chat.read and iam:bot.chat on the bot.
func (s *Server) workCaller(r *http.Request, orgSlug apigen.Org, with string) (*caller, error) {
	c, err := s.workChat(r, orgSlug)
	if err != nil {
		return nil, err
	}
	if err := s.hasWorkChat(r.Context(), c, with); err != nil {
		return nil, err
	}
	return c, s.mayReadSteps(r, c, with)
}

// hasWorkChat answers ErrNoChat where the caller has no chat with the
// bot.
func (s *Server) hasWorkChat(ctx context.Context, c *caller, with string) error {
	if !chat.IsBot(with) {
		return chat.ErrNoChat
	}
	had, err := s.chats.HasDirectChat(ctx, c.org, c.user.GRN.String(), with)
	if err != nil {
		return err
	}
	if !had {
		return chat.ErrNoChat
	}
	return nil
}

// FollowChatWork sends the works of an opened conversation and then what
// changes of them, for as long as the caller holds the response open,
// which is what counts the turn in hand watched.
func (s *Server) FollowChatWork(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, params apigen.FollowChatWorkParams) {
	c, err := s.workCaller(r, orgSlug, params.With)
	if err != nil {
		writeError(w, err)
		return
	}
	if _, ok := w.(http.Flusher); !ok {
		writeError(w, errorx.New(errorx.KindInternal, "response cannot stream"))
		return
	}
	release, ok := s.works.streams.hold(c.user.GRN, c.org)
	if !ok {
		writeError(w, errTooManyWorkStreams)
		return
	}
	defer release()

	told := followed{}
	first, err := s.changedWorks(r.Context(), c, params.With, told, true)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := openEventStream(w)
	if err != nil {
		return
	}
	now := time.Now().UTC()
	if err := out.event("works", apigen.ChatWorkSnapshot{Now: &now, Works: first}); err != nil {
		return
	}

	gather := time.NewTicker(s.works.gather)
	defer gather.Stop()
	beat := time.NewTicker(s.works.beat)
	defer beat.Stop()
	recheck := time.NewTicker(s.works.recheck)
	defer recheck.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-recheck.C:
			if !s.stillCalls(r, c) {
				return
			}
			if c, err = s.workCaller(r.WithContext(policydecision.AsProbe(r.Context())), orgSlug, params.With); err != nil {
				return
			}
		case <-beat.C:
			if err := out.send(keepAliveComment); err != nil {
				return
			}
		case <-gather.C:
			// A deleted chat ends the stream, as an error does.
			if err := s.hasWorkChat(r.Context(), c, params.With); err != nil {
				return
			}
			changed, err := s.changedWorks(r.Context(), c, params.With, told, false)
			if err != nil {
				return
			}
			now := time.Now().UTC()
			for _, d := range changed {
				d.Now = &now
				if err := out.event("change", d); err != nil {
					return
				}
			}
		}
	}
}

// followed is what a stream has sent of each work, by its message.
type followed map[string]sentWork

type sentWork struct {
	stamp string
	ended bool
	// steps are the stamps of the steps as last read.
	steps map[string]string
	// unsent is that the snapshot sent none of them.
	unsent bool
	// unopened are the steps sent without words that did not open. Each
	// reading tries them again, as no stamp changes when they open.
	unopened map[string]bool
}

// changedWorks reads the conversation's current works, counts the one in
// hand watched, and answers those that differ from what told holds, which
// it then brings up to date. A work is sent with the steps that changed,
// or whole as it ends. snapshot is the stream's first reading: the work
// in hand whole, the others without steps.
func (s *Server) changedWorks(ctx context.Context, c *caller, with string, told followed, snapshot bool) ([]apigen.ChatWorkDetail, error) {
	current, err := s.works.store.CurrentWorks(ctx, c.org, c.user.GRN, []string{with})
	if err != nil {
		return nil, err
	}
	out := []apigen.ChatWorkDetail{}
	seen := make(map[string]bool, len(current[with]))
	for _, v := range current[with] {
		seen[v.Message] = true
		detail, sent, err := s.changedWork(ctx, c, v, told, snapshot)
		if err != nil {
			return nil, err
		}
		told[v.Message] = sent
		if detail != nil {
			out = append(out, *detail)
		}
	}
	for message := range told {
		if !seen[message] {
			delete(told, message)
		}
	}
	return out, nil
}

func (s *Server) changedWork(ctx context.Context, c *caller, v chat.ViewedWork, told followed, snapshot bool) (*apigen.ChatWorkDetail, sentWork, error) {
	prior, sent := told[v.Message]
	store, person := s.works.store, c.user.GRN
	next := sentWork{stamp: v.Stamp, ended: v.State != chat.WorkRunning && v.State != chat.WorkWaiting}
	if v.State == chat.WorkRunning {
		if err := store.Watch(ctx, c.org, person, v.Message); err != nil {
			return nil, next, err
		}
	}
	// A stopped turn's process still sends its last report.
	live := v.State == chat.WorkRunning || v.State == chat.WorkStopped
	ending := next.ended && !snapshot && !(sent && prior.ended)
	var stamps []chat.StepStamp
	if live || ending {
		var err error
		if stamps, err = store.StepStamps(ctx, c.org, person, v.Message); err != nil {
			return nil, next, err
		}
	}
	next.steps = map[string]string{}
	only := map[string]bool{}
	for _, st := range stamps {
		next.steps[st.ID] = st.Stamp
		if ending || prior.steps[st.ID] != st.Stamp {
			only[st.ID] = true
		}
	}
	var removed []string
	if live || ending {
		for id := range prior.steps {
			if _, kept := next.steps[id]; !kept {
				removed = append(removed, id)
			}
		}
		slices.Sort(removed)
	} else {
		next.steps = prior.steps
	}
	switch {
	case snapshot && v.State != chat.WorkRunning:
		// A stopped work in the snapshot has ended, and holds no step
		// there.
		next.unsent = v.State == chat.WorkStopped
		only = map[string]bool{}
	case prior.unsent && prior.stamp == v.Stamp && len(only) == 0 && len(removed) == 0:
		next.unsent = true
	case prior.unsent:
		// What changes it next carries all of them.
		for id := range next.steps {
			only[id] = true
		}
	}
	retry := map[string]bool{}
	for id := range prior.unopened {
		if _, kept := next.steps[id]; kept && !only[id] {
			retry[id] = true
		}
	}
	unchanged := !snapshot && sent && prior.stamp == v.Stamp && len(only) == 0 && len(removed) == 0
	if unchanged && len(retry) == 0 {
		return nil, next, nil
	}
	if len(only) > 0 || len(retry) > 0 {
		wanted := maps.Clone(only)
		maps.Copy(wanted, retry)
		whole, err := store.WorkOf(ctx, c.org, person, v.Message, wanted)
		if err != nil {
			return nil, next, err
		}
		next.unopened = map[string]bool{}
		for _, st := range whole.Work.Steps {
			if st.Unopened {
				next.unopened[st.ID] = true
			}
		}
		// One tried again that still does not open says nothing new.
		v.Work.Steps = slices.DeleteFunc(whole.Work.Steps, func(st chat.Step) bool {
			return st.Unopened && !only[st.ID]
		})
		if unchanged && len(v.Work.Steps) == 0 {
			return nil, next, nil
		}
	}
	detail := detailToAPI(v)
	if len(removed) > 0 {
		detail.Removed = &removed
	}
	return &detail, next, nil
}

// currentWorks answers, by bot, the works of the caller's conversations
// among with that are bots, nothing where the server keeps none.
func (s *Server) currentWorks(ctx context.Context, orgGRN, person grn.GRN, with []string) (map[string][]apigen.ChatWork, error) {
	if s.works == nil {
		return nil, nil
	}
	var bots []string
	for _, w := range with {
		if chat.IsBot(w) {
			bots = append(bots, w)
		}
	}
	current, err := s.works.store.CurrentWorks(ctx, orgGRN, person, bots)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]apigen.ChatWork, len(current))
	for bot, works := range current {
		for _, v := range works {
			// A list holds no step and counts none.
			out[bot] = append(out[bot], workToAPI(v, false))
		}
	}
	return out, nil
}

func workToAPI(v chat.ViewedWork, counted bool) apigen.ChatWork {
	out := apigen.ChatWork{
		Message: v.Message, Answer: optional(v.Answer), Name: optional(v.Work.Name),
		State: apigen.ChatWorkState(v.State), StartedAt: v.Work.StartedAt.UTC(),
		EndedAt: utc(v.Work.EndedAt), NewsAt: utc(v.Work.NewsAt),
	}
	if p := v.Work.Progress; p != nil && p.Count > 0 {
		out.Progress = &struct {
			Count int `json:"count"`
			Done  int `json:"done"`
		}{Count: p.Count, Done: p.Done}
	}
	if counted {
		out.StepCount = &v.Work.StepCount
	}
	return out
}

func detailToAPI(v chat.ViewedWork) apigen.ChatWorkDetail {
	out := apigen.ChatWorkDetail{Work: workToAPI(v, true), Steps: make([]apigen.ChatStep, 0, len(v.Work.Steps))}
	for _, st := range v.Work.Steps {
		w := st.Words
		step := apigen.ChatStep{
			Id: st.ID, Parent: optional(st.Parent), State: apigen.ChatStepState(st.State),
			StartedAt: st.StartedAt.UTC(), EndedAt: utc(st.EndedAt),
			Kind: optional(w.Kind), Server: optional(w.Server), Name: optional(w.Name), Tool: optional(w.Tool),
			Label: optional(w.Label), Title: optional(w.Title), Subject: optional(w.Subject), Command: optional(w.Command),
			Output: st.Output, OutputWithheld: optional(st.Withheld), ExitCode: st.ExitCode,
		}
		if cut := st.Cut; cut != nil {
			step.OutputCut = &struct {
				At    *int  `json:"at,omitempty"`
				Bytes int64 `json:"bytes"`
			}{At: &cut.At, Bytes: cut.Bytes}
		}
		out.Steps = append(out.Steps, step)
	}
	return out
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
