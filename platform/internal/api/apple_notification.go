package api

import (
	"log/slog"
	"net/http"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam/lib/errorx"
)

const (
	// maxAppleNotice bounds the JWT of a notice, and maxAppleNoticeBody the
	// body that carries it.
	maxAppleNotice     = 8 << 10
	maxAppleNoticeBody = maxAppleNotice + 1<<10
)

// WithAppleNotices takes Apple's notices of a person's Apple Account.
// Without it the route is not found.
func (s *Server) WithAppleNotices(notices *authn.AppleNotices) *Server {
	s.appleNotices = notices
	return s
}

// ReceiveAppleNotification takes one of Apple's notices: the end of a
// person's consent ends the sign-ins that came by Apple before it, and any
// other is logged. What it answers does not say whether garam knows the
// person.
func (s *Server) ReceiveAppleNotification(w http.ResponseWriter, r *http.Request) {
	if s.appleNotices == nil || s.signIns == nil {
		writeError(w, errorx.New(errorx.KindNotFound, "this garam does not sign in with Apple"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAppleNoticeBody)
	var body apigen.AppleNotification
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if body.Payload == "" || len(body.Payload) > maxAppleNotice {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "the payload is empty or too long"))
		return
	}
	notice, err := s.appleNotices.Read(r.Context(), body.Payload)
	if err != nil {
		slog.WarnContext(r.Context(), "apple notice refused", slog.String("error", err.Error()))
		writeError(w, authn.ErrAppleNoticeRejected)
		return
	}
	if notice.EndsSignIns() {
		if err := s.signIns.EndSignIns(r.Context(), notice.Of, notice.At); err != nil {
			writeError(w, err)
			return
		}
	}
	slog.InfoContext(r.Context(), "apple notice taken", slog.String("event", notice.Event), slog.Time("at", notice.At))
	w.WriteHeader(http.StatusOK)
}
