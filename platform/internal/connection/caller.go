package connection

import (
	"context"
	"encoding/json"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Caller reaches a connected service's tools (ADR-0477 decision 2). An
// implementation dials the endpoint's origin alone, follows no
// redirect, declares no capability of a client, ends an operation after
// a minute and after 8 MiB, and tries no request again by itself.
type Caller interface {
	// Tools answers the tools the service has, ErrTokenRefused where it
	// refused the token, and otherwise ErrProviderUnavailable.
	Tools(ctx context.Context, at Endpoint) ([]Tool, error)
	// Call hands one call of tool, made for work, to the service and
	// answers what came of it.
	Call(ctx context.Context, at Endpoint, work Work, tool string, arguments json.RawMessage) Answer
}

// Poster is the Caller of garam's own Slack app. Its tools are garam's, so
// it says of a call what a service's server cannot (ADR-0478 decisions 7
// and 10).
type Poster interface {
	Caller
	// Given refuses a call of what the bot was not given, before Slack is
	// asked anything.
	Given(ctx context.Context, work Work, tool string, arguments json.RawMessage) error
	// Judge refuses a call Slack says the bot may not make now, and answers
	// whether a person is asked for it whatever the bot's value.
	Judge(ctx context.Context, work Work, tool string, arguments json.RawMessage) (asks bool, err error)
}

// Work is what a call is made for.
type Work struct {
	Org, Bot grn.GRN
	// Askers are who asked in the run.
	Askers []grn.GRN
	// Asked is that a person allowed this call.
	Asked bool
	// counted is that the call was counted among the bot's already.
	counted bool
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
// service's words and so outside words, but for Own. Neither is logged.
type Answer struct {
	Outcome CallOutcome
	// Result is the tool's result, of CallDone.
	Result json.RawMessage
	// Words is what the service said of a call it did not do.
	Words string
	// TokenRefused is set where the service refused the token, so
	// nothing ran.
	TokenRefused bool
	// Own is that Result and Words are garam's own, so they are no outside
	// words.
	Own bool
}

// ErrTokenRefused is a service that refused a connection's token.
var ErrTokenRefused = errorx.NewWithCode(errorx.KindFailedPrecondition, "connection.token_refused",
	"the app refused this connection's token", nil)
