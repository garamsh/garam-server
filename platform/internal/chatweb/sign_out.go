package chatweb

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
)

// signOut takes a sign-out done on another screen (ADR-0460 decision
// 6). The value is spent with the token this browser's cookie holds,
// and only where the API says it was made for that session is anything
// deleted here: whoever else sends a browser to this address changes
// nothing. The browser then goes to the configured sign-in address and
// to none a request gave.
func (s *server) signOut(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.spent(r) {
		signOutBrowser(w.Header())
	}
	http.Redirect(w, r, s.cfg.SignInURL.String(), http.StatusSeeOther)
}

// signOutBrowser has the answer of h delete what this browser holds of
// the chat: its storage, where the keys and the copy are, and the
// session's cookie (ADR-0460).
func signOutBrowser(h http.Header) {
	// Not "cookies", which would clear those of the whole registrable
	// domain.
	h.Set("Clear-Site-Data", `"storage"`)
	h.Add("Set-Cookie", expired(sessionCookie).String())
}

// spent spends the value of r for the session of r's cookie.
func (s *server) spent(r *http.Request) bool {
	held, err := r.Cookie(sessionCookie)
	value := r.URL.Query().Get("value")
	if err != nil || held.Value == "" || value == "" {
		return false
	}
	body, err := json.Marshal(map[string]string{"token": held.Value, "value": value})
	if err != nil {
		return false
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost,
		s.cfg.API.JoinPath("/v1/auth/chat-sign-out/spend").String(), bytes.NewReader(body))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	status, err := s.call(req, nil)
	if err != nil {
		slog.WarnContext(r.Context(), "sign-out value not spent", slog.Int("status", status))
		return false
	}
	return status == http.StatusNoContent
}
