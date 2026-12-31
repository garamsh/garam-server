package connection

import (
	"context"
	"encoding/json"

	"github.com/garamsh/garam/lib/errorx"
)

// Caller reaches a connected service's tools (ADR-0477 decision 2). An
// implementation dials the endpoint's origin alone, follows no
// redirect, declares no capability of a client, ends an operation after
// a minute and after 8 MiB, and tries no request again by itself.
type Caller interface {
	// Tools answers the tools the service has, ErrTokenRefused where it
	// refused the token, and otherwise ErrProviderUnavailable.
	Tools(ctx context.Context, at Endpoint) ([]Tool, error)
	// Call hands one call of tool to the service and answers what came
	// of it.
	Call(ctx context.Context, at Endpoint, tool string, arguments json.RawMessage) Answer
}

// Endpoint is a service's server with the token it is called with.
type Endpoint struct {
	URL    string
	Token  string
	Header Header
}

// Tool is one tool of a connected service.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema"`
	// Reads is set only where the service answered readOnlyHint as true.
	Reads bool `json:"reads,omitempty"`
}

// CallOutcome is what became of a call.
type CallOutcome int

// The outcomes of a call (ADR-0477 decision 7).
const (
	// CallNotKnown is a call nobody can tell the end of. It is the zero
	// value, so an answer that says nothing claims nothing.
	CallNotKnown CallOutcome = iota
	// CallDone is a call the service did.
	CallDone
	// CallNeverRun is a call the service answered that it did not run.
	CallNeverRun
	// CallNeverHandedOver is a call that did not reach the service.
	CallNeverHandedOver
)

// Answer is what came of a call. Both members that hold bytes are the
// service's words and so outside words, and neither is logged.
type Answer struct {
	Outcome CallOutcome
	// Result is the tool's result, of CallDone.
	Result json.RawMessage
	// Words is what the service said of a call it did not do.
	Words string
	// TokenRefused is set where the service refused the token, so
	// nothing ran.
	TokenRefused bool
}

// ErrTokenRefused is a service that refused a connection's token.
var ErrTokenRefused = errorx.NewWithCode(errorx.KindFailedPrecondition, "connection.token_refused",
	"the app refused this connection's token", nil)
