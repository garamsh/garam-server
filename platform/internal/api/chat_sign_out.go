package api

import (
	"errors"
	"net/http"
	"net/url"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/authn"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
)

// The longest token and value a spend takes, as the description states.
const (
	chatTokenMax = 512
	chatValueMax = 128
)

// BeginChatSignOut makes the value a sign-out reaches the chat's origin
// with, where the sign-in has a session there (ADR-0460 decision 6).
func (s *Server) BeginChatSignOut(w http.ResponseWriter, r *http.Request) {
	// An account being deleted signs out too, and nothing else of its
	// session is read: a value is made for a browser's session alone.
	current, err := s.currentSession(r)
	switch {
	case errors.Is(err, user.ErrAccountClosing):
	case err != nil:
		writeError(w, err)
		return
	case current.session.Kind != authn.SessionBrowser:
		writeError(w, errorx.New(errorx.KindPermissionDenied, "only a screen on garam's web does this"))
		return
	}
	if s.cfg.ChatSignOutAddress == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	token, _, _ := presentedSession(r)
	value, err := authn.NewToken()
	if err != nil {
		writeError(w, err)
		return
	}
	made, err := s.sessions.MakeChatSignOut(r.Context(), token, value)
	if err != nil {
		writeError(w, err)
		return
	}
	if !made {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, apigen.ChatSignOut{
		Address: s.cfg.ChatSignOutAddress + "?" + url.Values{"value": {value}}.Encode(),
	})
}

// SpendChatSignOut spends a value for the chat session whose token the
// chat server presents. It signs nobody in.
func (s *Server) SpendChatSignOut(w http.ResponseWriter, r *http.Request) {
	var body apigen.ChatSignOutSpend
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if body.Token == "" || len(body.Token) > chatTokenMax ||
		body.Value == "" || len(body.Value) > chatValueMax {
		writeError(w, errorx.New(errorx.KindInvalidArgument, "a token and a value"))
		return
	}
	if err := s.sessions.SpendChatSignOut(r.Context(), body.Token, body.Value); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
