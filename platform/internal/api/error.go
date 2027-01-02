package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"mime"
	"net/http"
	"runtime/debug"
	"strconv"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/account"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/botplugin"
	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/livechannel"
	"github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/photo"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam-server/platform/internal/product"
	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam-server/platform/internal/task"
	"github.com/garamsh/garam-server/platform/internal/wire"
	"github.com/garamsh/garam/lib/errorx"
)

// RecoverPanics answers a handler that panicked with a 500, which
// net/http does not do on its own (stack-go.md §4). It answers and does
// not log: the stack travels in the cause, and reaches the request line
// through the recorder a handled 5xx already reports on.
//
// Each surface keeps its own rather than sharing one: the answer is
// that surface's Error, written by its writeError, the one place it
// translates an error (stack-go.md §4), and the two never import each
// other (ADR-0017).
func RecoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			// The one panic that asks net/http to drop the connection,
			// which ends an answer already begun as not the whole.
			if v == http.ErrAbortHandler {
				panic(v)
			}
			// A recovered panic carries no kind of its own. It is this
			// process's own defect, which is what KindInternal names.
			writeError(w, errorx.New(errorx.KindInternal,
				fmt.Sprintf("panic: %v\n%s", v, debug.Stack())))
		}()
		next.ServeHTTP(w, r)
	})
}

// BindingError answers a request the generated router refused while
// binding its parameters, before any handler ran. It replaces the
// router's own default, which writes the binding error's text as
// text/plain and repeats what the caller submitted — the inner error of
// an unparseable number is a strconv error, and one quotes the value it
// could not parse.
//
// A missing contract version is answered as an unsupported one, so the
// refusal names the version the route serves.
//
// The composition root supplies this as ErrorHandlerFunc, and nothing
// else answers on this path.
func BindingError(w http.ResponseWriter, _ *http.Request, err error) {
	var header *apigen.RequiredHeaderError
	if errors.As(err, &header) && header.ParamName == operator.ContractVersionHeader {
		contract(w, "")
		return
	}
	writeError(w, errorx.New(errorx.KindInvalidArgument, bindingMessage(err)))
}

// bindingMessage names what the router refused, built from the
// parameter name the generated error carries and the kind of failure it
// is — never from the error's own text, which is where the submitted
// value would travel. A parameter name is the specification's word and
// not the caller's.
func bindingMessage(err error) string {
	var (
		required  *apigen.RequiredParamError
		header    *apigen.RequiredHeaderError
		format    *apigen.InvalidParamFormatError
		tooMany   *apigen.TooManyValuesForParamError
		cookie    *apigen.UnescapedCookieParamError
		unmarshal *apigen.UnmarshalingParamError
	)
	switch {
	case errors.As(err, &required):
		return "query parameter " + required.ParamName + " is required"
	case errors.As(err, &header):
		return "header parameter " + header.ParamName + " is required"
	case errors.As(err, &format):
		return "parameter " + format.ParamName + " is not in the required format"
	case errors.As(err, &tooMany):
		return "parameter " + tooMany.ParamName + " was given more than once"
	case errors.As(err, &cookie):
		return "cookie parameter " + cookie.ParamName + " is not correctly escaped"
	case errors.As(err, &unmarshal):
		return "parameter " + unmarshal.ParamName + " is not valid JSON"
	default:
		return "a request parameter could not be read"
	}
}

// causeRecorder is the request-logging middleware's response writer,
// which records the cause the answer withheld so the line it emits
// for the request carries it (runtime-safety.md §Errors reach a
// handler). The seam is declared here rather than imported because
// the surfaces never import the composition root (ADR-0003); a writer
// without it — a test's recorder is one — keeps the cause to itself.
type causeRecorder interface {
	RecordCause(err error)
}

// requestPather is the same middleware's writer answering the path of
// the request it serves, which a problem body names as its `instance`
// (RFC 9457). The seam is declared here for the reason causeRecorder
// is; a writer without it gives a body with no instance.
type requestPather interface {
	RequestPath() string
}

// problemType is every problem body's `type`: the status is the
// problem, and `kind` and `reason` say which refusal it was. No URL
// is minted for a page that does not exist (ADR-0327).
const problemType = "about:blank"

// tasksMovingRetry is the seconds a caller waits before asking again
// while an organization's tasks are moved.
const tasksMovingRetry = "60"

// writeError renders an errorx error as the spec's Error body, an RFC
// 9457 problem whose extension members are garam's kind, reason, path
// and resource (ADR-0327). The HTTP status is the wire mapping of the
// error kind (internal/wire); errorx stays transport-agnostic and the
// mapping is shared by every surface.
func writeError(w http.ResponseWriter, err error) {
	if errors.Is(err, errNoRoute) {
		http.NotFound(w, nil)
		return
	}
	body := problemOf(w, err)
	writeProblem(w, body.Status, body)
}

// problemOf is the body writeError answers err with. What the body
// withholds of err is given to w to log.
func problemOf(w http.ResponseWriter, err error) apigen.Error {
	status := wire.StatusOf(errorx.KindOf(err))
	var size *document.FileSizeError
	switch {
	case errors.Is(err, errTasksLeft):
		status = http.StatusGone
	case errors.Is(err, errBodyTooLarge):
		status = http.StatusRequestEntityTooLarge
	case errors.Is(err, product.ErrFileSize), errors.As(err, &size), errors.Is(err, photo.ErrTooLarge):
		status = http.StatusRequestEntityTooLarge
	case errors.Is(err, product.ErrFileType), errors.Is(err, errNotJSON), errors.Is(err, photo.ErrType):
		status = http.StatusUnsupportedMediaType
	case errors.Is(err, bot.ErrDeclaredObjectInvalid), errors.Is(err, botplugin.ErrNotPlugin):
		// A well-formed request whose object the connector refuses.
		status = http.StatusUnprocessableEntity
	}
	var exceeded *operator.Exceeded
	if errors.As(err, &exceeded) {
		w.Header().Set("Retry-After", strconv.Itoa(exceeded.RetryAfterSeconds()))
	}
	if errors.Is(err, authn.ErrAttemptsBusy) {
		w.Header().Set("Retry-After", "1")
	}
	var retry *document.RetryError
	if errors.As(err, &retry) {
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(retry.After.Seconds())))))
	}
	var begun *orgexport.LimitError
	if errors.As(err, &begun) {
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(begun.After.Seconds())))))
	}
	// What a client reads is never the chain's own text unless this
	// project wrote every part of it (wire.MessageOf): a driver error
	// names a table, a constraint and a SQLSTATE, and a decoder quotes
	// the body it could not read.
	detail := wire.MessageOf(err)
	disclosed := wire.IsAuthored(err)
	if status >= http.StatusInternalServerError {
		// Above 500 nothing of the chain reaches the client, authored
		// or not: this project's own message can still carry a GRN,
		// never a row value.
		detail = "internal error"
		disclosed = false
	}
	body := apigen.Error{
		Type:   problemType,
		Title:  http.StatusText(status),
		Status: status,
		Detail: &detail,
		Kind:   errorx.KindOf(err).String(),
	}
	if pather, ok := w.(requestPather); ok {
		// Empty is a writer around one that knows none.
		if instance := pather.RequestPath(); instance != "" {
			body.Instance = &instance
		}
	}
	// Whatever the body withheld reaches the request log instead, at
	// every status rather than above 500 alone: below it the kind's
	// own sentence replaced a chain naming the constraint and the
	// SQLSTATE a conflict was refused on.
	// A reason is a code this project wrote for the client to branch
	// on, so it is disclosed below 500 whatever the chain's text was,
	// and on the one 503 that carries a code: a change stored and not
	// yet applied, and one the service refused for good, are told from
	// a service down by it alone. A bot whose cluster holds no live
	// channel is told from garam down by its own code the same way
	// (garam root ADR-0343). A mail the mail service refused is told
	// from garam down by its own code too, since no invitation stands
	// after it (ADR-0359), and a store of files that does not answer from
	// the rest of the Cowork being down by its own (ADR-0385), and tasks
	// being moved from that too (ADR-0467). No other 503 is built with a
	// reason, and these six name no other.
	reason, ok := errorx.ReasonOf(err)
	notApplied := status == http.StatusServiceUnavailable &&
		(reason.Code == policyfeed.ReasonChangeNotApplied ||
			reason.Code == policyfeed.ReasonChangeRefused)
	notConnected := status == http.StatusServiceUnavailable && reason.Code == livechannel.ReasonNotConnected
	mailFailed := status == http.StatusServiceUnavailable && reason.Code == mail.ReasonFailed
	filesDown := status == http.StatusServiceUnavailable && reason.Code == document.ReasonFilesUnavailable
	tasksMoving := errors.Is(err, task.ErrMoving)
	if tasksMoving {
		w.Header().Set("Retry-After", tasksMovingRetry)
	}
	if ok && (status < http.StatusInternalServerError || notApplied || notConnected || mailFailed || filesDown) {
		body.Reason = &reason.Code
		if reason.Path != "" {
			body.Path = &reason.Path
		}
		// A request that stored what it names says which it stored.
		var stored interface{ Resource() string }
		if notApplied && errors.As(err, &stored) {
			resource := stored.Resource()
			body.Resource = &resource
		}
	}
	// An error of lib's own carries a code instead, which is as much the
	// client's to branch on: garam's pages name theirs in a reason (garam
	// ADR-0377).
	if code, _, coded := errorx.CodeOf(err); !ok && coded && (status < http.StatusInternalServerError || tasksMoving) {
		body.Reason = &code
	}
	if size != nil {
		body.Limit = &size.Limit
	}
	var text *skill.TextError
	if errors.As(err, &text) && text.Line > 0 {
		body.Line = &text.Line
	}
	var alone *account.LastOwnerError
	if errors.As(err, &alone) {
		owned := ownedToAPI(alone.Organizations)
		body.Organizations = &owned
	}
	var elsewhere *authn.ErrAccountElsewhere
	if errors.As(err, &elsewhere) {
		accounts := kindsToAPI(elsewhere.Kinds)
		body.Accounts = &accounts
	}
	var full *document.FilesFullError
	if errors.As(err, &full) {
		left := full.Usage.Left()
		body.Left, body.Returning, body.ReturnsAt = &left, &full.Usage.Returning, full.Usage.ReturnsAt
	}
	if recorder, ok := w.(causeRecorder); ok && !disclosed {
		recorder.RecordCause(err)
	}
	return body
}

// writeProblem encodes a problem body as `application/problem+json`
// (RFC 9457 §3), the media type every refusal of this listener carries.
func writeProblem(w http.ResponseWriter, status int, body any) {
	writeBody(w, status, "application/problem+json", body)
}

// writeJSON encodes v as JSON with the given status. A status of 204
// writes no body.
func writeJSON(w http.ResponseWriter, status int, v any) {
	writeBody(w, status, "application/json", v)
}

func writeBody(w http.ResponseWriter, status int, contentType string, v any) {
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	// A failed write after WriteHeader cannot be reported to the
	// client; the server logs at the transport layer.
	_ = json.NewEncoder(w).Encode(v)
}

// errBodyTooLarge is a request body past the bound the listener puts
// on it (http.MaxBytesHandler at the composition root).
// writeError answers it 413 rather than its kind's 400.
var errBodyTooLarge = errorx.New(errorx.KindInvalidArgument, "the request body is larger than a request may carry")

// errNotJSON refuses a body that is not declared to be JSON, and is
// answered 415 rather than its kind's 400.
var errNotJSON = errorx.New(errorx.KindInvalidArgument, "the request body must be application/json")

// decodeCredentials is decodeJSON for a request that signs in or makes
// an account without a session: one a page of another site made, and one
// that is not JSON, which a form of such a page can send, are refused.
func decodeCredentials(r *http.Request, v any) error {
	if fromOtherSite(r) {
		return errOtherSite
	}
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		return errNotJSON
	}
	return decodeJSON(r, v)
}

// decodeJSON parses a JSON request body into v.
func decodeJSON(r *http.Request, v any) error {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return errBodyTooLarge
		}
		return errorx.Wrap(err, "request body", errorx.KindInvalidArgument)
	}
	return nil
}
