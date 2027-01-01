// Package keptsecret keeps what an operation that answers a secret would
// have answered a bot, for a person to take once (ADR-0473 decision 8).
package keptsecret

import (
	"context"
	"encoding/json"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ColumnAnswer is what a kept answer is bound to where it is sealed.
const ColumnAnswer = "kept_secrets.answer"

// Longest is how long a secret is kept at most.
const Longest = 24 * time.Hour

// Operation is the operationId that made a secret.
type Operation string

// The operations that answer a secret once.
const (
	IssueOperatorKey                 Operation = "issueOperatorKey"
	CreateInvitation                 Operation = "createInvitation"
	CreateInstance                   Operation = "createInstance"
	ReissueInstanceRegistrationToken Operation = "reissueInstanceRegistrationToken"
)

// ErrShape is an answer without the secret of its operation.
var ErrShape = errorx.New(errorx.KindInternal, "a kept answer holds no secret of its operation")

// Check holds answer to what takeKeptSecret answers of op, so that none
// is kept, or deleted by a take, without its secret.
func Check(op Operation, answer []byte) error {
	var a struct {
		OperatorKey *struct {
			Key struct {
				Kid string `json:"kid"`
			} `json:"key"`
			PrivateKeyPem string `json:"privateKeyPem"`
		} `json:"operatorKey"`
		Invitation *struct {
			Token string `json:"token"`
		} `json:"invitation"`
		Instance          *struct{} `json:"instance"`
		RegistrationToken *struct {
			RegistrationToken string `json:"registrationToken"`
		} `json:"registrationToken"`
	}
	if err := json.Unmarshal(answer, &a); err != nil {
		return ErrShape
	}
	token := a.RegistrationToken != nil && a.RegistrationToken.RegistrationToken != ""
	var whole bool
	switch op {
	case IssueOperatorKey:
		whole = a.OperatorKey != nil && a.OperatorKey.PrivateKeyPem != "" && a.OperatorKey.Key.Kid != ""
	case CreateInvitation:
		whole = a.Invitation != nil && a.Invitation.Token != ""
	case CreateInstance:
		whole = a.Instance != nil && token
	case ReissueInstanceRegistrationToken:
		whole = token
	}
	if !whole {
		return ErrShape
	}
	return nil
}

// ErrNotFound is a secret that was taken, has expired, waits for another
// person or never was.
var ErrNotFound = errorx.New(errorx.KindNotFound, "no such secret waits for you")

// Secret is one secret that waits, without the secret.
type Secret struct {
	ID        string
	Org       grn.GRN
	For       grn.GRN
	Bot       grn.GRN
	Operation Operation
	// Of names what the secret is of. Not every such thing has a type a
	// GRN is declared for, so it is held as written.
	Of        string
	CreatedAt time.Time
	ExpiresAt time.Time
}

// New is a secret to keep.
type New struct {
	Org       grn.GRN
	For       grn.GRN
	Bot       grn.GRN
	Operation Operation
	Of        string
	// Until is when what the secret opens ends, zero where it does not.
	Until time.Time
	// Answer is what the operation answers, as the JSON takeKeptSecret
	// answers it in.
	Answer []byte
}

// Store keeps the secrets.
type Store interface {
	// Keep keeps a secret until Longest has passed, or Until where that
	// is sooner.
	Keep(ctx context.Context, n New) (Secret, error)
	// Waiting answers what waits for a person in an organization, newest
	// first.
	Waiting(ctx context.Context, org, person grn.GRN) ([]Secret, error)
	// Find answers one that waits for the person, or ErrNotFound.
	Find(ctx context.Context, org, person grn.GRN, id string) (Secret, error)
	// Read answers the kept answer of one that waits for the person and
	// leaves it waiting, or ErrNotFound.
	Read(ctx context.Context, org, person grn.GRN, id string) ([]byte, error)
	// Take answers the kept answer of one that waits for the person and
	// deletes it, so it is answered once, or ErrNotFound.
	Take(ctx context.Context, org, person grn.GRN, id string) ([]byte, error)
	// Forget deletes what has expired.
	Forget(ctx context.Context) error
}

// Sweep has store forget what has expired, now and then every interval,
// until ctx ends.
func Sweep(ctx context.Context, store Store, every time.Duration, warn func(error)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := store.Forget(ctx); err != nil && ctx.Err() == nil {
			warn(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
