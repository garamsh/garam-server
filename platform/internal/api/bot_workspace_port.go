package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/livechannel"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/preview"
	"github.com/garamsh/garam-server/platform/internal/user"
	v1alpha2 "github.com/garamsh/garam/bot/api/cluster-connection/v1alpha2"
	"github.com/garamsh/garam/lib/errorx"
)

// WithLiveCalls gives the server what sends a workspace call on the
// live channel of the record a bot is placed on (garam root ADR-0338,
// ADR-0347). A server without it answers the workspace routes 503
// bot_not_connected, as no cluster holds a channel to it.
func (s *Server) WithLiveCalls(calls preview.Sender) *Server {
	s.liveCalls = calls
	return s
}

// WithPreview gives the server the preview host setting and the
// sessions a preview is opened in (garam root ADR-0343). A server
// without them answers no preview address.
func (s *Server) WithPreview(host string, sessions *preview.Sessions) *Server {
	s.previewHost = host
	s.previewSessions = sessions
	return s
}

// maxPortsAnswer bounds the node's port list garam reads.
const maxPortsAnswer = 1 << 20

// ListBotWorkspacePorts answers the guest ports open on a bot's
// workspace, each with its preview address where this garam serves
// previews. It is decided as iam:bot.read on the bot (garam root
// ADR-0343 decision 4).
func (s *Server) ListBotWorkspacePorts(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botID apigen.BotDeclaration, workspace apigen.BotWorkspace) {
	_, record, ws, err := s.workspaceCall(r, orgSlug, botID, workspace, org.ActionBotRead)
	if err != nil {
		writeError(w, err)
		return
	}
	ports, sandbox, err := s.listPorts(r, record, ws)
	if err != nil {
		writeError(w, err)
		return
	}
	out := apigen.BotWorkspacePorts{Ports: make([]apigen.BotWorkspacePort, 0, len(ports))}
	for _, port := range ports {
		out.Ports = append(out.Ports, s.portToAPI(port, sandbox))
	}
	writeJSON(w, http.StatusOK, out)
}

// OpenBotWorkspacePort exposes a guest port of a bot's workspace. It is
// decided as iam:bot.configure on the bot (garam root ADR-0343 decision
// 4).
func (s *Server) OpenBotWorkspacePort(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botID apigen.BotDeclaration, workspace apigen.BotWorkspace, port apigen.GuestPort) {
	_, record, ws, err := s.workspaceCall(r, orgSlug, botID, workspace, org.ActionBotConfigure)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := validPort(port); err != nil {
		writeError(w, err)
		return
	}
	resp, err := s.sendCall(r, record, http.MethodPut, ws.URL("ports/"+strconv.Itoa(port), nil).String())
	if err != nil {
		writeError(w, err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if err := nodeAnswer(resp); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.portToAPI(port, resp.Header.Get(v1alpha2.SandboxHeader)))
}

// CloseBotWorkspacePort closes a guest port of a bot's workspace. It is
// decided as iam:bot.configure on the bot.
func (s *Server) CloseBotWorkspacePort(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botID apigen.BotDeclaration, workspace apigen.BotWorkspace, port apigen.GuestPort) {
	_, record, ws, err := s.workspaceCall(r, orgSlug, botID, workspace, org.ActionBotConfigure)
	if err != nil {
		writeError(w, err)
		return
	}
	if err := validPort(port); err != nil {
		writeError(w, err)
		return
	}
	resp, err := s.sendCall(r, record, http.MethodDelete, ws.URL("ports/"+strconv.Itoa(port), nil).String())
	if err != nil {
		writeError(w, err)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if err := nodeAnswer(resp); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// OpenBotWorkspacePortPreview answers the preview address of an open
// guest port with a one-time code that starts the caller's session at
// that host (garam root ADR-0343 decision 2). It is decided as
// iam:bot.read on the bot, the decision the preview host asks again
// while the session is used.
func (s *Server) OpenBotWorkspacePortPreview(w http.ResponseWriter, r *http.Request, orgSlug apigen.Org, botID apigen.BotDeclaration, workspace apigen.BotWorkspace, port apigen.GuestPort) {
	u, record, ws, err := s.workspaceCall(r, orgSlug, botID, workspace, org.ActionBotRead)
	if err != nil && !errors.Is(err, livechannel.ErrNotConnected) {
		writeError(w, err)
		return
	}
	if s.previewHost == "" || s.previewSessions == nil {
		writeError(w, preview.ErrUnconfigured)
		return
	}
	if err != nil {
		writeError(w, err)
		return
	}
	if err := validPort(port); err != nil {
		writeError(w, err)
		return
	}
	ports, uid, err := s.listPorts(r, record, ws)
	if err != nil {
		writeError(w, err)
		return
	}
	sandbox, ok := preview.SandboxKey(uid)
	if !ok {
		writeError(w, errorx.New(errorx.KindFailedPrecondition, "the bot's cluster does not name its workspace's Sandbox"))
		return
	}
	open := false
	for _, p := range ports {
		open = open || p == port
	}
	if !open {
		writeError(w, errorx.New(errorx.KindNotFound, "the port is not open"))
		return
	}
	t := preview.Target{Sandbox: sandbox, Port: port}
	code, err := s.previewSessions.Start(r.Context(), preview.Session{
		User: u.GRN, Org: orgGRN(orgSlug), Bot: botID, Workspace: workspace, Target: t,
	})
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, apigen.BotWorkspacePortPreview{
		Url: preview.Address(s.previewHost, t) + preview.SessionPath[1:] + "?code=" + code,
	})
}

// PreviewCheck is the preview host's check of a session (garam root
// ADR-0343 decision 2): that its person is still a member allowed
// iam:bot.read on the bot, and the record the bot is placed on now.
func (s *Server) PreviewCheck(r *http.Request, ps preview.Session) (string, error) {
	if s.availability == nil {
		return "", errorx.New(errorx.KindUnavailable, "bot availability is not configured")
	}
	u, err := s.users.Get(r.Context(), ps.User)
	if err != nil {
		return "", err
	}
	if err := s.authorizeOn(r, ps.Org, bot.BotGRN(ps.Org.Identifier, ps.Bot), u, org.ActionBotRead); err != nil {
		return "", err
	}
	place, err := s.availability.Place(r.Context(), bot.BotGRN(ps.Org.Identifier, ps.Bot))
	if err != nil {
		return "", err
	}
	return place.String(), nil
}

// workspaceCall authorizes the caller for action on the bot and answers
// the caller, the record the bot is placed on and the workspace a call
// names.
func (s *Server) workspaceCall(r *http.Request, orgSlug apigen.Org, botID apigen.BotDeclaration, workspace apigen.BotWorkspace, action string) (*user.User, string, v1alpha2.Workspace, error) {
	if s.availability == nil {
		return nil, "", v1alpha2.Workspace{}, errorx.New(errorx.KindUnavailable, "bot availability is not configured")
	}
	ws := v1alpha2.Workspace{Bot: botID, Attachment: workspace}
	if !ws.Valid() {
		return nil, "", v1alpha2.Workspace{}, errorx.New(errorx.KindInvalidArgument, "the bot or workspace is not a name")
	}
	u, err := s.currentUser(r)
	if err != nil {
		return nil, "", v1alpha2.Workspace{}, err
	}
	target := bot.BotGRN(orgSlug, botID)
	if err := s.authorizeOn(r, orgGRN(orgSlug), target, u, action); err != nil {
		return nil, "", v1alpha2.Workspace{}, err
	}
	place, err := s.availability.Place(r.Context(), target)
	if err != nil {
		return nil, "", v1alpha2.Workspace{}, err
	}
	if s.liveCalls == nil {
		// A garam that holds no live channel holds none of this bot's
		// cluster either.
		return nil, "", v1alpha2.Workspace{}, livechannel.ErrNotConnected
	}
	return u, place.String(), ws, nil
}

// sendCall sends a bodiless call on record's channel.
func (s *Server) sendCall(r *http.Request, record, method, target string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(r.Context(), method, target, http.NoBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	return s.liveCalls.Send(r.Context(), record, req)
}

// listPorts answers the ports open on ws, lowest first, and the UID of
// its Sandbox, empty where the connector named none (v1alpha2 CH-14).
func (s *Server) listPorts(r *http.Request, record string, ws v1alpha2.Workspace) ([]int, string, error) {
	resp, err := s.sendCall(r, record, http.MethodGet, ws.URL("ports", nil).String())
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if err := nodeAnswer(resp); err != nil {
		return nil, "", err
	}
	var body struct {
		Ports []struct {
			Port int `json:"port"`
		} `json:"ports"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxPortsAnswer)).Decode(&body); err != nil {
		return nil, "", errorx.Wrap(err, "the workspace's port list", errorx.KindUnavailable)
	}
	ports := make([]int, 0, len(body.Ports))
	for _, p := range body.Ports {
		ports = append(ports, p.Port)
	}
	slices.Sort(ports)
	return ports, resp.Header.Get(v1alpha2.SandboxHeader), nil
}

// portToAPI is a guest port as the API answers it, with its preview
// address where this garam serves previews and the connector named the
// workspace's Sandbox.
func (s *Server) portToAPI(port int, uid string) apigen.BotWorkspacePort {
	out := apigen.BotWorkspacePort{Port: port}
	if sandbox, ok := preview.SandboxKey(uid); ok && s.previewHost != "" {
		address := preview.Address(s.previewHost, preview.Target{Sandbox: sandbox, Port: port})
		out.Url = &address
	}
	return out
}

// validPort refuses a port no guest listens on.
func validPort(port int) error {
	if port < 1 || port > 65535 {
		return errorx.New(errorx.KindInvalidArgument, "the port is not between 1 and 65535")
	}
	return nil
}

// nodeAnswer is nil for a node's or the connector's success, and the
// refusal it maps to otherwise. Neither the node's nor the connector's
// own text reaches the caller (v1alpha2 CH-10).
func nodeAnswer(resp *http.Response) error {
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return nil
	case resp.StatusCode == http.StatusNotFound:
		return errorx.New(errorx.KindNotFound, "the workspace or its port was not found")
	case resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity:
		return errorx.New(errorx.KindInvalidArgument, "the workspace refused the request")
	case resp.StatusCode == http.StatusConflict:
		return errorx.New(errorx.KindFailedPrecondition, "the workspace refused the request in its state")
	}
	return errorx.New(errorx.KindUnavailable, "the workspace cannot be reached now")
}
