package api

import (
	"context"
	"net/http"
	"slices"
	"strconv"

	"github.com/garamsh/garam-server/platform/internal/asking"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/outside"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
)

// Outside words in what a bot's run is answered (garam ADR-0481 decision
// 17, ADR-0475 decision 5). A run that a person began is marked before it
// is answered any, and one nobody wrote the turn of is not given them.

// leftOutHeader says how many of a list were left out for the mark.
const leftOutHeader = "Garam-Outside-Left-Out"

var (
	errOutsideWords = errorx.NewWithReason(errorx.KindPermissionDenied, errorx.Reason{Code: "bot.outside_words"},
		"it came from outside the organization and waits: a run nobody wrote the turn of is not given it, and a chat with a person may read it")
	// errNotTheirs answers a run others asked in that asks for what is the
	// bot's own, as though there were nothing.
	errNotTheirs = errorx.New(errorx.KindNotFound, "nothing of the bot's own is there for who asked in its run")
	errNoRuns    = errorx.New(errorx.KindUnavailable, "the runs of bots are not configured")
	errRunUnread = errorx.New(errorx.KindInternal, "a bot's run is not served without WithOutsideWords")
	errUnmarked  = errorx.New(errorx.KindInternal, "the route does not say whether outside words are in its answer")
)

// answering is what is known of the answer to a request: the run of a
// bot it is for, and whether its handler said what it gives.
type answering struct {
	header  http.Header
	run     botrun.Standing
	leftOut int
	said    bool
}

type answeringKey struct{}

func answeringOf(ctx context.Context) *answering {
	at, _ := ctx.Value(answeringKey{}).(*answering)
	return at
}

// forRun is the answering of a request for a run of a bot, nil for any
// other.
func forRun(r *http.Request) *answering {
	if at := answeringOf(r.Context()); at != nil && at.run.ID != "" {
		return at
	}
	return nil
}

// WithOutsideWords gives each request a place for who writes in it, for
// who asked in its run and for the run it answers, and holds an answer to a run back where the route
// did not say what it gives.
func WithOutsideWords(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		at := &answering{header: w.Header()}
		ctx := context.WithValue(asking.With(outside.WithWriter(r.Context())), answeringKey{}, at)
		next.ServeHTTP(&saidWriter{ResponseWriter: w, at: at}, r.WithContext(ctx))
	})
}

// saidWriter answers an internal error in place of a run's answer that
// nobody said the mark of, so a route that forgets to gives nothing.
type saidWriter struct {
	http.ResponseWriter
	at    *answering
	began bool
	held  bool
}

func (w *saidWriter) WriteHeader(status int) {
	if w.began {
		return
	}
	w.began = true
	if w.at.run.ID != "" && !w.at.said && status < http.StatusBadRequest && status != http.StatusNoContent {
		writeError(w.ResponseWriter, errUnmarked)
		w.held = true
		return
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *saidWriter) Write(b []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	if w.held {
		return len(b), nil
	}
	return w.ResponseWriter.Write(b)
}

// Flush, Unwrap, RecordCause and RequestPath hand on what the writer
// under it does.
func (w *saidWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *saidWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *saidWriter) RecordCause(err error) {
	if to, ok := w.ResponseWriter.(interface{ RecordCause(error) }); ok {
		to.RecordCause(err)
	}
}

func (w *saidWriter) RequestPath() string {
	if from, ok := w.ResponseWriter.(interface{ RequestPath() string }); ok {
		return from.RequestPath()
	}
	return ""
}

// enterRun has the request be the run's: what it writes takes the run's
// mark, and what the route gives is held to the table of operations.
func (s *Server) enterRun(r *http.Request, run botrun.Standing) error {
	if run.ID == "" {
		return nil
	}
	at := answeringOf(r.Context())
	if at == nil {
		return errRunUnread
	}
	at.run = run
	if bound, ok := asking.Bounded(r.Context()); ok && bound.Outsider && heldOperations[r.Pattern] == heldByOwner {
		return errNotTheirs
	}
	outside.ByRun(r.Context(), run.ID)
	switch botOperations[r.Pattern] {
	case givesNone:
		at.said = true
	case givesRows:
	default:
		return s.givenOne(r, true)
	}
	return nil
}

// marks raises the mark of the run at answers, before it is answered.
func (s *Server) marks(r *http.Request, at *answering) error {
	if at.run.Outside {
		return nil
	}
	if s.runs == nil {
		return errNoRuns
	}
	if err := s.runs.Mark(r.Context(), at.run.ID); err != nil {
		return err
	}
	at.run.Outside = true
	return nil
}

// givenOne is asked before one thing is answered that marked says bears
// the mark: a run nobody wrote the turn of is refused it, and any other
// is marked.
func (s *Server) givenOne(r *http.Request, marked bool) error {
	at := forRun(r)
	if at == nil {
		return nil
	}
	if marked {
		if at.run.Kind.ByItself() {
			return errOutsideWords
		}
		if err := s.marks(r, at); err != nil {
			return err
		}
	}
	at.said = true
	return nil
}

// asGiven is those of rows that are answered, before they are: a run nobody
// wrote the turn of is given none that marked says bears the mark, which
// the answer counts, and any other is marked by one.
func asGiven[T any](s *Server, r *http.Request, rows []T, marked func(T) bool) ([]T, error) {
	at := forRun(r)
	if at == nil {
		return rows, nil
	}
	if at.run.Kind.ByItself() {
		kept := slices.DeleteFunc(slices.Clone(rows), marked)
		at.leaveOut(len(rows) - len(kept))
		at.said = true
		return kept, nil
	}
	if slices.ContainsFunc(rows, marked) {
		if err := s.marks(r, at); err != nil {
			return nil, err
		}
	}
	at.said = true
	return rows, nil
}

func (at *answering) leaveOut(n int) {
	if n == 0 {
		return
	}
	at.leftOut += n
	at.header.Set(leftOutHeader, strconv.Itoa(at.leftOut))
}

// notMarked is those of nodes a run nobody wrote the turn of may be
// answered, which counts the others as left out, and all of them for
// anybody else. It marks no run: not all that is listed is answered, and
// [Server.accessOf] is asked of what is.
func notMarked(r *http.Request, nodes []document.Node) []document.Node {
	if !withholds(r) {
		return nodes
	}
	kept := slices.DeleteFunc(slices.Clone(nodes), markedNode)
	answeringOf(r.Context()).leaveOut(len(nodes) - len(kept))
	return kept
}

func markedNode(n document.Node) bool { return n.Outside }

// nameable reports whether what one page or task is called, and what a
// page calls its fields, may stand beside an answer: for a run nobody
// wrote the turn of not where it is marked, and any other run is marked
// by it.
func (s *Server) nameable(r *http.Request, marked bool) (bool, error) {
	at := forRun(r)
	if at == nil || !marked {
		return true, nil
	}
	if at.run.Kind.ByItself() {
		return false, nil
	}
	return true, s.marks(r, at)
}

// named is which of the pages ids are nameable. Their marks are read
// here, so what they are called is read before.
func (s *Server) named(r *http.Request, c *caller, ids []string) ([]string, error) {
	if forRun(r) == nil || len(ids) == 0 {
		return ids, nil
	}
	marks, err := s.cowork.MarkedPages(r.Context(), c.org, ids)
	if err != nil {
		return nil, err
	}
	kept := make([]string, 0, len(ids))
	for _, id := range ids {
		marked, there := marks[id]
		if !there {
			continue
		}
		may, err := s.nameable(r, marked)
		if err != nil {
			return nil, err
		}
		if may {
			kept = append(kept, id)
		}
	}
	return kept, nil
}

// unkept is marked for words that garam keeps no mark of: all are.
func unkept[T any](T) bool { return true }

// saysOwn says that the answer holds nothing but what the caller sent and
// garam's own.
func saysOwn(r *http.Request) {
	if at := forRun(r); at != nil {
		at.said = true
	}
}

// withholds reports whether the request is of a run that is given nothing
// marked.
func withholds(r *http.Request) bool {
	at := forRun(r)
	return at != nil && at.run.Kind.ByItself()
}

// ownAlone reports whether a write whose words garam keeps no mark of is
// answered with what was sent alone, and says so of the answer: to who is
// told no more ([tells]), and to a run that is not marked.
func (s *Server) ownAlone(r *http.Request, u *user.User) bool {
	at := forRun(r)
	if at == nil {
		return !tells(u)
	}
	at.said = true
	return !tells(u) || !at.run.Outside || at.run.Kind.ByItself()
}

// tellsOf is [tells] of an answer to a write that marked says bears the
// mark. A run nobody wrote the turn of is answered what it sent, and any
// other is marked first.
func (s *Server) tellsOf(r *http.Request, u *user.User, marked bool) (bool, error) {
	if !tells(u) || marked && withholds(r) {
		saysOwn(r)
		return false, nil
	}
	return true, s.givenOne(r, marked)
}
