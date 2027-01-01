package api

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"time"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/identity"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// The runs of an errand: what the owner's PC asks in its session, and
// what a request made with the run's own token may reach (ADR-0395
// decisions 12, 13 and 17).

// errandRoutes are the routes an errand's token reaches, each by its
// pattern. Every other refuses it, one that is added later among them.
// A route here names its errand in its path or a page, in its path or
// as the parent, and asks for the page through mayAsked.
var errandRoutes = map[string]bool{
	"POST /v1/me/errands/{errand}/keep":                  true,
	"POST /v1/me/errands/{errand}/ask":                   true,
	"POST /v1/me/errands/{errand}/hand-back":             true,
	"GET /v1/orgs/{org}/cowork/pages":                    true,
	"POST /v1/orgs/{org}/cowork/pages":                   true,
	"GET /v1/orgs/{org}/cowork/pages/{page}":             true,
	"POST /v1/orgs/{org}/cowork/pages/{page}/edits":      true,
	"GET /v1/orgs/{org}/cowork/pages/{page}/blocks":      true,
	"GET /v1/orgs/{org}/cowork/pages/{page}/task":        true,
	"GET /v1/orgs/{org}/cowork/pages/{page}/task/moves":  true,
	"POST /v1/orgs/{org}/cowork/pages/{page}/task/moves": true,
	"GET /v1/orgs/{org}/cowork/pages/{page}/questions":   true,
	"GET /v1/orgs/{org}/cowork/nodes/{node}/comments":    true,
	"POST /v1/orgs/{org}/cowork/nodes/{node}/comments":   true,
}

// errandKey is a SHA-256 thumbprint in unpadded base64url.
var errandKey = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// errandOf is the errand a token names, nil for an organization's bot,
// which has none. A personal bot has no token without one. It is where
// the route is one an errand's token reaches and the token's run is the
// one at work. The request counts as a word of the run's key.
func (s *Server) errandOf(r *http.Request, a identity.Accepted) (*user.Errand, error) {
	personal := botrecord.IsPersonal(a.Bot)
	if !personal && a.Errand == "" {
		return nil, nil
	}
	if !personal || a.Errand == "" || !errandRoutes[r.Pattern] && !errandTaskRoutes[r.Pattern] {
		return nil, identity.ErrInsufficientScope
	}
	if id := r.PathValue("errand"); id != "" && id != a.Errand {
		return nil, identity.ErrInsufficientScope
	}
	// A task's errand is asked first: the move gave the errands of pages
	// their tasks' IDs, and the rows of before it say nothing since.
	if on, err := s.taskErrandOf(r, a); on != nil || err != nil {
		return on, err
	}
	if s.cowork == nil || !errandRoutes[r.Pattern] {
		return nil, identity.ErrInsufficientScope
	}
	e, err := s.cowork.HearErrand(r.Context(), document.ErrandWord{
		Owner: a.Owner.String(), Bot: a.Bot.String(), ID: a.Errand, Run: a.Run, Session: a.SessionID, Key: a.KeyThumbprint,
	})
	if err != nil {
		return nil, err
	}
	moved, err := s.tasksMoved(r.Context(), e.Org)
	if err != nil {
		return nil, err
	}
	if moved {
		return nil, document.ErrErrandOver
	}
	return &user.Errand{ID: e.ID, Org: e.Org, Page: e.Page, Bot: a.Bot, Run: a.Run, Session: a.SessionID, Key: a.KeyThumbprint}, nil
}

// mayUnderErrand refuses a request made under an errand on a page it
// does not have, and where a policy forbids its owner errands there.
// The page is kept as read, whatever is then done with it. It refuses
// no other request.
func (s *Server) mayUnderErrand(r *http.Request, c *caller, id string) error {
	if c.user.Errand == nil {
		return nil
	}
	if err := s.mayGoOn(r, c); err != nil {
		return err
	}
	reads, err := s.readOnErrand(r, c, []string{id})
	if err != nil {
		return err
	}
	if !reads[id] {
		return document.ErrErrandPage
	}
	if id == c.user.Errand.Page {
		return nil
	}
	return s.mayErrand(r, c, id)
}

// mayGoOn refuses a run whose owner may read the errand's page no more,
// which ends the errand, and where a policy forbids them errands there.
func (s *Server) mayGoOn(r *http.Request, c *caller) error {
	if c.user.Errand.Task != "" {
		return s.mayOnTaskErrand(r, c, "")
	}
	reads, err := s.errandReadable(r, c.user.GRN, *c.user.Errand)
	if err != nil {
		return err
	}
	if !reads {
		return document.ErrErrandOver
	}
	return s.mayErrand(r, c, c.user.Errand.Page)
}

// errandReadable reports whether the owner may still read the errand's
// page, and ends the errand where they may not: nobody could take it
// back or start it, and it would count among their 50.
func (s *Server) errandReadable(r *http.Request, owner grn.GRN, e user.Errand) (bool, error) {
	reads, err := s.reads(r.Context(), owner, docOf(e.Org, e.Page))
	if err != nil || reads {
		return reads, err
	}
	return false, s.cowork.EndErrand(r.Context(), owner.String(), e.ID, document.ErrandUnreadable)
}

// endUnreadable ends each live errand of owner's on a page they may
// read no more, and reports whether it ended any.
func (s *Server) endUnreadable(r *http.Request, owner grn.GRN) (bool, error) {
	live, err := s.cowork.LiveErrands(r.Context(), owner.String())
	ended := false
	for _, e := range live {
		reads, err := s.errandReadable(r, owner, user.Errand{ID: e.ID, Org: e.Org, Page: e.Page})
		if err != nil {
			return ended, err
		}
		ended = ended || !reads
	}
	return ended, err
}

// myErrands is the session of a route on the caller's own errands.
func (s *Server) myErrands(r *http.Request) (signedIn, error) {
	if s.cowork == nil {
		return signedIn{}, errorx.New(errorx.KindUnavailable, "Cowork is not configured")
	}
	current, err := s.currentSession(r)
	if err == nil && !current.user.InPerson() {
		err = errorx.New(errorx.KindPermissionDenied, "errands are a person's own")
	}
	return current, err
}

// myErrand is the session and the errand id of a route on one of the
// caller's errands, of a page or of a task.
func (s *Server) myErrand(r *http.Request, id apigen.ErrandId) (signedIn, *document.Errand, *task.OwnErrand, error) {
	current, err := s.myErrands(r)
	if err != nil {
		return signedIn{}, nil, nil, err
	}
	page, ofTask, err := s.findErrand(r.Context(), current.user.GRN.String(), id.String())
	return current, page, ofTask, err
}

func (s *Server) errandToAPI(r *http.Request, e document.Errand) (apigen.MyErrand, error) {
	out := apigen.MyErrand{
		Id: e.ID, Org: e.Org.Identifier, Page: e.Page, Bot: e.Bot, State: apigen.MyErrandState(e.State), Run: e.Runs,
	}
	closed, err := s.cowork.ErrandClosed(r.Context(), e)
	if err == nil && closed.Why != "" {
		out.Closed = &apigen.ErrandClosed{Why: apigen.ErrandClosedWhy(closed.Why), At: closed.At}
	}
	return out, err
}

// writeErrand answers an errand as it stands now.
func (s *Server) writeErrand(w http.ResponseWriter, r *http.Request, owner, id string) {
	e, err := s.cowork.Errand(r.Context(), owner, id)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.errandToAPI(r, e)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// waitingErrand is an errand as the list answers it, and since when it
// waits.
type waitingErrand struct {
	since time.Time
	as    apigen.MyErrand
}

// ListMyErrands lists the errands a PC of the caller's is to do or has
// in hand. None is over, so none is asked whether it is closed. One
// on a page the caller may not read, or that the policy service does
// not answer for, is left out and stands: a list ends nothing.
func (s *Server) ListMyErrands(w http.ResponseWriter, r *http.Request, params apigen.ListMyErrandsParams) {
	current, err := s.myErrands(r)
	if err != nil {
		writeError(w, err)
		return
	}
	errands, err := s.cowork.ErrandsOf(r.Context(), current.user.GRN.String(), params.Pc, current.session.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	waiting, err := s.taskErrandsOf(r, current.user.GRN.String(), params.Pc, current.session.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	for _, e := range errands {
		moved, err := s.tasksMoved(r.Context(), e.Org)
		if err != nil {
			writeError(w, err)
			return
		}
		if moved {
			continue
		}
		reads, err := s.reads(r.Context(), current.user.GRN, docOf(e.Org, e.Page))
		if err != nil {
			slog.WarnContext(r.Context(), "an errand is left out of its PC's list",
				slog.String("errand", e.ID), slog.String("error", err.Error()))
		}
		if !reads {
			continue
		}
		waiting = append(waiting, waitingErrand{e.Since, apigen.MyErrand{
			Id: e.ID, Org: e.Org.Identifier, Page: e.Page, Bot: e.Bot, State: apigen.MyErrandState(e.State), Run: e.Runs,
		}})
	}
	// The longest waiting first, whichever kind each is.
	slices.SortStableFunc(waiting, func(a, b waitingErrand) int { return a.since.Compare(b.since) })
	out := apigen.MyErrandList{Errands: []apigen.MyErrand{}}
	for _, e := range waiting {
		out.Errands = append(out.Errands, e.as)
	}
	writeJSON(w, http.StatusOK, out)
}

// GetMyErrand reads one of the caller's errands.
func (s *Server) GetMyErrand(w http.ResponseWriter, r *http.Request, id apigen.ErrandId) {
	current, e, ofTask, err := s.myErrand(r, id)
	if err != nil {
		writeError(w, err)
		return
	}
	if ofTask != nil {
		s.writeTaskErrand(w, r, current.user.GRN.String(), ofTask.ID)
		return
	}
	s.writeErrand(w, r, current.user.GRN.String(), e.ID)
}

// errandTake is a take with what its PC says of outside words.
type errandTake struct {
	apigen.ErrandTake
	Outside *bool `json:"outside"`
}

// keptSays reads what a run's word says of outside words: that they are
// in it from now on, or nothing. Nothing takes the mark back.
func keptSays(r *http.Request) (bool, error) {
	var body struct {
		Outside *bool `json:"outside"`
	}
	if err := decodeJSON(r, &body); err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	if body.Outside != nil && !*body.Outside {
		return false, errorx.New(errorx.KindInvalidArgument, "a run says of outside words that they are in it, or nothing")
	}
	return body.Outside != nil, nil
}

// TakeMyErrand begins a run of an errand on the caller's PC.
func (s *Server) TakeMyErrand(w http.ResponseWriter, r *http.Request, id apigen.ErrandId) {
	current, e, ofTask, err := s.myErrand(r, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body errandTake
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if !errandKey.MatchString(body.Key) {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "a run's key is an RFC 7638 thumbprint"))
		return
	}
	if ofTask != nil {
		s.takeTaskErrand(w, r, current, *ofTask, body)
		return
	}
	c, err := s.errandOwner(r, e.Org.Identifier, e.Page)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.mayGiveErrand(r, c, e.Page); err != nil {
		writeError(w, err)
		return
	}
	read, err := s.cowork.ErrandRead(r.Context(), e.Org, e.Page, e.Bot)
	if err != nil {
		writeError(w, err)
		return
	}
	asked, err := s.readersCovered(r, e.Org, e.Page, read)
	if err != nil {
		writeError(w, err)
		return
	}
	run, err := s.cowork.TakeErrand(r.Context(), current.user.GRN.String(), *e,
		document.ErrandTaker{PC: body.Pc, Session: current.session.ID, Key: body.Key, Asked: asked})
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.errandToAPI(r, run.Errand)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.ErrandRun{
		Errand: out, Run: run.Errand.Runs, Conversation: run.Conversation, Fresh: run.Fresh,
	})
}

// KeepMyErrandRun says that a run goes on. That the token's run is the
// one at work, and the word itself, delegated has read and written.
func (s *Server) KeepMyErrandRun(w http.ResponseWriter, r *http.Request, _ apigen.ErrandId) {
	c, err := s.runCaller(r)
	if err != nil {
		writeError(w, err)
		return
	}
	marks, err := keptSays(r)
	if err != nil {
		writeError(w, err)
		return
	}
	// A page's errand is marked whatever is said of it.
	if c.user.Errand.Task != "" {
		if err = s.mayOnTaskErrand(r, c, ""); err == nil && marks {
			err = s.tasks.MarkErrand(r.Context(), c.user.GRN.String(), c.user.Errand.ID)
		}
	} else {
		err = s.mayGoOn(r, c)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// EndMyErrandRun says that a run failed or was cut off.
func (s *Server) EndMyErrandRun(w http.ResponseWriter, r *http.Request, id apigen.ErrandId) {
	current, e, ofTask, err := s.myErrand(r, id)
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.ErrandRunEnd
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if body.Run < 1 || body.Why != apigen.ErrandRunFailed && body.Why != apigen.ErrandRunCutOff {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "an end names a run and failed or cut_off"))
		return
	}
	owner := current.user.GRN.String()
	if ofTask != nil {
		if err := s.tasks.StopErrand(r.Context(), owner, ofTask.ID, current.session.ID, body.Run, task.ErrandStop(body.Why)); err != nil {
			writeError(w, meErrandError(err))
			return
		}
		s.writeTaskErrand(w, r, owner, ofTask.ID)
		return
	}
	if err := s.cowork.StopErrand(r.Context(), owner, e.ID, current.session.ID, body.Run, document.ErrandStop(body.Why)); err != nil {
		writeError(w, err)
		return
	}
	s.writeErrand(w, r, owner, e.ID)
}
