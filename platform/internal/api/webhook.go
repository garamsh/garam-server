package api

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botrecord"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/webhook"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Webhooks is what the webhooks of a person's automations need (garam
// ADR-0428).
type Webhooks struct {
	Store webhook.Store
	// Rates bounds what is sent to them.
	Rates *webhook.Rates
	// Console is the console's origin, which their addresses are under;
	// nil makes and lists none.
	Console *url.URL
	// Unopened is told of each request refused because garam could not
	// open the webhook's secret, which its sender is not told.
	Unopened func()
}

// WithWebhooks serves the webhooks of people's automations.
func (s *Server) WithWebhooks(w Webhooks) *Server {
	s.webhooks = &w
	return s
}

var (
	errNoWebhooks    = errorx.New(errorx.KindUnavailable, "webhooks are not configured")
	errAutomationID  = errorx.New(errorx.KindInvalidArgument, "an automation's ID is 26 capital letters and digits")
	automationIDForm = regexp.MustCompile(`^[A-Z2-7]{26}$`)
)

// webhookCall is personalCall for a route of the caller's webhooks.
func (s *Server) webhookCall(r *http.Request) (grn.GRN, error) {
	u, err := s.personalCall(r)
	if err != nil {
		return grn.GRN{}, err
	}
	if s.webhooks == nil {
		return grn.GRN{}, errNoWebhooks
	}
	return u.GRN, nil
}

func checkAutomation(id string) error {
	if !automationIDForm.MatchString(id) {
		return errAutomationID
	}
	return nil
}

func (s *Server) webhookToAPI(h webhook.Webhook) apigen.Webhook {
	return apigen.Webhook{
		Address:    s.webhooks.Console.JoinPath("/api/v1/webhooks", h.ID.Address()).String(),
		Automation: h.Automation, Bot: h.Bot.String(), CreatedAt: h.CreatedAt,
	}
}

// ListMyWebhooks answers those of the PC's bots.
func (s *Server) ListMyWebhooks(w http.ResponseWriter, r *http.Request, params apigen.ListMyWebhooksParams) {
	owner, err := s.webhookCall(r)
	if err == nil && s.webhooks.Console == nil {
		err = errNoWebhooks
	}
	if err == nil {
		err = botrecord.CheckPC(params.Pc)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	hooks, err := s.webhooks.Store.List(r.Context(), owner, params.Pc)
	if err != nil {
		writeError(w, err)
		return
	}
	items := make([]apigen.Webhook, 0, len(hooks))
	for _, h := range hooks {
		items = append(items, s.webhookToAPI(h))
	}
	writeJSON(w, http.StatusOK, apigen.WebhookList{Items: items})
}

// PutMyWebhook gives an automation a webhook, or another bot to the one
// it has. The secret is answered to the request that made it alone.
func (s *Server) PutMyWebhook(w http.ResponseWriter, r *http.Request, automation apigen.WebhookAutomation) {
	owner, err := s.webhookCall(r)
	if err == nil && s.webhooks.Console == nil {
		err = errNoWebhooks
	}
	if err == nil {
		err = checkAutomation(automation)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	var body apigen.WebhookPut
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	bot, err := grn.Parse(body.Bot)
	if err != nil {
		writeError(w, errorx.Wrap(err, "bot", errorx.KindInvalidArgument))
		return
	}
	if !botrecord.IsPersonal(bot) {
		writeError(w, webhook.ErrBotNotFound)
		return
	}
	secret := webhook.NewSecret()
	hook, made, err := s.webhooks.Store.Put(r.Context(), owner, bot, automation, secret)
	if err != nil {
		writeError(w, err)
		return
	}
	if !made {
		writeJSON(w, http.StatusOK, apigen.WebhookKept{Webhook: s.webhookToAPI(hook)})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, apigen.WebhookMade{Webhook: s.webhookToAPI(hook), Secret: secret})
}

// ReplaceMyWebhookSecret answers a new secret, and the one before opens
// nothing from then on.
func (s *Server) ReplaceMyWebhookSecret(w http.ResponseWriter, r *http.Request, automation apigen.WebhookAutomation) {
	owner, err := s.webhookCall(r)
	if err == nil {
		err = checkAutomation(automation)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	secret := webhook.NewSecret()
	if err := s.webhooks.Store.ReplaceSecret(r.Context(), owner, automation, secret); err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, apigen.WebhookSecret{Secret: secret})
}

// DeleteMyWebhook deletes an automation's webhook with what waits at
// it.
func (s *Server) DeleteMyWebhook(w http.ResponseWriter, r *http.Request, automation apigen.WebhookAutomation) {
	owner, err := s.webhookCall(r)
	if err == nil {
		err = checkAutomation(automation)
	}
	if err == nil {
		err = s.webhooks.Store.Delete(r.Context(), owner, automation)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListMyWebhookRequests answers the oldest request that waits at each
// webhook of the PC's bots.
func (s *Server) ListMyWebhookRequests(w http.ResponseWriter, r *http.Request, params apigen.ListMyWebhookRequestsParams) {
	owner, err := s.webhookCall(r)
	if err == nil {
		err = botrecord.CheckPC(params.Pc)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	waiting, err := s.webhooks.Store.Waiting(r.Context(), owner, params.Pc)
	if err != nil {
		writeError(w, err)
		return
	}
	items := make([]apigen.WebhookRequest, 0, len(waiting))
	for _, q := range waiting {
		id, err := uuid.Parse(q.ID)
		if err != nil {
			writeError(w, errorx.Wrap(err, "a request's id", errorx.KindInternal))
			return
		}
		items = append(items, apigen.WebhookRequest{
			Id: id, Automation: q.Automation, ReceivedAt: q.ReceivedAt, Event: optional(q.Event), Body: q.Body, Cut: q.Cut,
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, apigen.WebhookRequestList{Items: items})
}

// TakeMyWebhookRequest deletes what a request said, once the PC has it.
func (s *Server) TakeMyWebhookRequest(w http.ResponseWriter, r *http.Request, request openapi_types.UUID) {
	owner, err := s.webhookCall(r)
	if err == nil {
		err = s.webhooks.Store.Take(r.Context(), owner, request.String())
	}
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ReceiveWebhook takes a request somebody outside sent, whom nothing
// but the signature vouches for. Whatever keeps it from being one of
// the webhook's is answered alike.
func (s *Server) ReceiveWebhook(w http.ResponseWriter, r *http.Request, address string, params apigen.ReceiveWebhookParams) {
	if err := s.receive(w, r, address, params); err != nil {
		refuseSender(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) receive(w http.ResponseWriter, r *http.Request, address string, params apigen.ReceiveWebhookParams) error {
	if s.webhooks == nil {
		return errNoWebhooks
	}
	id, formed := webhook.ParseID(address)
	client := s.cfg.Proxies.clientOf(r)
	if wait := s.webhooks.Rates.Take(client.Address, client.Network, id); wait > 0 {
		return &operator.Exceeded{RetryAfter: wait}
	}
	// A byte past the most, which tells a longer body from one as long.
	body, err := io.ReadAll(io.LimitReader(r.Body, webhook.MaxBody+1))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) || len(body) > webhook.MaxBody {
		return errBodyTooLarge
	}
	if err != nil {
		return errorx.Wrap(err, "request body", errorx.KindInvalidArgument)
	}
	var at webhook.Receiver
	if formed {
		at, err = s.webhooks.Store.Receiver(r.Context(), id)
	}
	switch {
	case errors.Is(err, webhook.ErrUnopened):
		// A sender that left ended the opening itself.
		if r.Context().Err() == nil {
			s.webhooks.Unopened()
		}
		if line, ok := w.(causeRecorder); ok {
			line.RecordCause(err)
		}
	case err != nil && !errors.Is(err, webhook.ErrNotFound):
		return err
	}
	signature, right := webhook.Signature(at.Secret, headerOf(params.XHubSignature256), body)
	if !right || at.Closed {
		return webhook.ErrNotFound
	}
	event := webhook.EventOf(headerOf(params.XGitHubEvent))
	if event == webhook.Ping {
		return nil
	}
	kept, cut := webhook.KeptBody(body)
	err = s.webhooks.Store.Keep(r.Context(), id, at.Secret, webhook.Delivery{Signature: signature, Event: event, Body: kept, Cut: cut})
	var full *webhook.Full
	if errors.As(err, &full) {
		return &operator.Exceeded{RetryAfter: full.Retry}
	}
	return err
}

// refuseSender is writeError without the path, which holds the address:
// one refusal is the same to the letter wherever it was sent.
func refuseSender(w http.ResponseWriter, err error) {
	body := problemOf(w, err)
	body.Instance = nil
	writeProblem(w, body.Status, body)
}

// headerOf is an optional header's value, empty where there is none.
func headerOf(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
