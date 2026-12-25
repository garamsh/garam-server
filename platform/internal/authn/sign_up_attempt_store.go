package authn

import (
	"context"
	"time"

	"github.com/garamsh/garam/lib/errorx"
)

// ErrSignUpRateLimited is returned when a sign-up without an invitation
// is recorded past MaxLiveSignUps for the deployment,
// MaxSignUpsPerNetwork for its client's network or MaxSignUpsPerClient
// for its client's address.
var ErrSignUpRateLimited = errorx.New(errorx.KindResourceExhausted, "sign-up rate exceeded")

// SignUpWindow is how long a recorded sign-up holds its slot in both
// bounds (ADR-0353).
const SignUpWindow = 10 * time.Minute

// MaxLiveSignUps bounds the sign-ups without an invitation one
// deployment takes per SignUpWindow. It is the sign-ups' own bound, so
// a caller filling it sheds sign-ups and no password sign-in
// (ADR-0353).
const MaxLiveSignUps = 1024

// MaxSignUpsPerClient bounds the sign-ups one client address takes per
// SignUpWindow, so one address cannot fill MaxLiveSignUps for everyone
// (ADR-0353).
const MaxSignUpsPerClient = 5

// MaxSignUpsPerNetwork bounds those of one Client.Network, whose holder
// has many addresses (ADR-0415).
const MaxSignUpsPerNetwork = 25

// SignUpAttemptStore bounds the password sign-ups that present no
// invitation. A sign-up is recorded before its verifier is derived or
// its user written, and keeps its slot for SignUpWindow whatever it
// answers, so what is bounded is the accounts and hashes an
// unauthenticated caller can make (ADR-0353).
type SignUpAttemptStore interface {
	// Record marks a sign-up from client live for SignUpWindow, or
	// returns ErrSignUpRateLimited when MaxLiveSignUps are live in the
	// deployment, MaxSignUpsPerNetwork for client's network or
	// MaxSignUpsPerClient for its address. One that waited too long for
	// others is ErrAttemptsBusy.
	Record(ctx context.Context, attempt string, client Client) error
}
