package authn

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"math/big"
	"strings"
	"time"

	"github.com/garamsh/garam-server/platform/internal/mail"
	"github.com/garamsh/garam/lib/errorx"
)

// EmailCode is the eight digits a mail carries, and EmailFlow what the
// browser that asked for them holds (garam ADR-0421 decision 5). Neither
// is good without the other. Both render as a mark in every form, as a
// Password does.
type (
	EmailCode string
	EmailFlow string
)

func (EmailCode) String() string               { return redacted }
func (EmailCode) GoString() string             { return redacted }
func (EmailCode) LogValue() slog.Value         { return slog.StringValue(redacted) }
func (EmailCode) MarshalJSON() ([]byte, error) { return []byte(`"` + redacted + `"`), nil }

func (EmailFlow) String() string               { return redacted }
func (EmailFlow) GoString() string             { return redacted }
func (EmailFlow) LogValue() slog.Value         { return slog.StringValue(redacted) }
func (EmailFlow) MarshalJSON() ([]byte, error) { return []byte(`"` + redacted + `"`), nil }

const (
	// EmailCodeTTL is how long a code is good.
	EmailCodeTTL = 10 * time.Minute
	// MaxEmailCodeTries is how many codes may be tried for one flow.
	MaxEmailCodeTries = 5
)

// CodeBound is how many codes may be asked for in any hour and any day.
type CodeBound struct{ Hour, Day int64 }

// What codes are counted by (garam ADR-0421 decision 10 and its errata).
var (
	// CodesPerAddress bounds those to one address, whether or not it has an
	// account, and apart from them those a known browser of it asked for.
	CodesPerAddress = CodeBound{Hour: 5, Day: 10}
	// CodesPerClient and CodesPerNetwork bound those from one
	// Client.Address and one Client.Network. A known browser's count in
	// neither.
	CodesPerClient  = CodeBound{Hour: 10, Day: 30}
	CodesPerNetwork = CodeBound{Hour: 50, Day: 150}
	// CodesPerDeployment bounds all of them, and what is left of its hour
	// and its day past CodesPerStrangers is for known browsers alone.
	CodesPerDeployment = CodeBound{Hour: 300, Day: 2000}
	CodesPerStrangers  = CodeBound{Hour: 240, Day: 1800}
)

// The reasons of the refusals below.
const (
	ReasonCodeRejected  = "code_rejected"
	ReasonAccountExists = "account_exists"
	ReasonAccountAbsent = "account_absent"
	ReasonEmailRequired = "email_required"
)

var (
	// ErrCodeRejected is the one answer to a wrong code, one that lapsed or
	// is spent, another address and an unknown flow.
	ErrCodeRejected = errorx.NewWithReason(errorx.KindUnauthenticated,
		errorx.Reason{Code: ReasonCodeRejected}, "the code is wrong or no longer good")
	// ErrAccountExists and ErrAccountAbsent answer a right code, which stays
	// good: whoever holds the mailbox alone learns either.
	ErrAccountExists = errorx.NewWithReason(errorx.KindAlreadyExists,
		errorx.Reason{Code: ReasonAccountExists}, "an account uses this address already")
	ErrAccountAbsent = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonAccountAbsent}, "no account uses this address")
	// ErrEmailRequired refuses a new account with a username where this
	// garam mails codes.
	ErrEmailRequired = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: ReasonEmailRequired}, "a new account here has an email address, or signs in with a provider")
	// ErrEmailCodeRateLimited refuses a code past one of the bounds.
	ErrEmailCodeRateLimited = errorx.New(errorx.KindResourceExhausted, "too many codes were asked for, try again later")
	// ErrEmailCodeUnconfigured, ErrEmailCodeSuppressed and
	// ErrEmailCodeUnsent refuse a code for what the mail package refuses an
	// invitation for.
	ErrEmailCodeUnconfigured = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: mail.ReasonUnconfigured}, "this garam mails no codes")
	ErrEmailCodeSuppressed = errorx.NewWithReason(errorx.KindFailedPrecondition,
		errorx.Reason{Code: mail.ReasonSuppressed}, "garam cannot send mail to this address; use another one, or contact garam")
	ErrEmailCodeUnsent = errorx.NewWithReason(errorx.KindUnavailable,
		errorx.Reason{Code: mail.ReasonFailed}, "the mail could not be sent, try again")
)

// EmailCodeRequest is a code to be mailed.
type EmailCodeRequest struct {
	Flow EmailFlow
	Code EmailCode
	// Address is whom it is mailed to.
	Address mail.Address
	Client  Client
	// Known says a known browser of Address asks.
	Known bool
}

// NewEmailCodeRequest draws a flow and a code for address.
func NewEmailCodeRequest(address mail.Address, client Client, known bool) (EmailCodeRequest, error) {
	flow, err := NewToken()
	if err != nil {
		return EmailCodeRequest{}, err
	}
	n, err := rand.Int(rand.Reader, big.NewInt(100_000_000))
	if err != nil {
		return EmailCodeRequest{}, errorx.Wrap(err, "email code")
	}
	return EmailCodeRequest{Flow: EmailFlow(flow), Code: EmailCode(fmt.Sprintf("%08d", n)),
		Address: address, Client: client, Known: known}, nil
}

// ParseEmailCode reads a code as a person types it, with spaces or
// without.
func ParseEmailCode(typed string) EmailCode {
	return EmailCode(strings.Join(strings.Fields(typed), ""))
}

// Hash is what garam keeps of f.
func (f EmailFlow) Hash() [sha256.Size]byte { return sha256.Sum256([]byte(f)) }

// HashWith is what garam keeps of c: a hash that whoever reads it can try
// no code against, since it takes the flow too, which the browser alone
// holds.
func (c EmailCode) HashWith(f EmailFlow) [sha256.Size]byte {
	return sha256.Sum256([]byte(string(f) + "\x00" + string(c)))
}

// EmailCodeStore persists the codes mailed to addresses, as hashes, for
// the day they are counted in.
type EmailCodeStore interface {
	// Issue keeps the code of r for EmailCodeTTL, or answers
	// ErrEmailCodeRateLimited where one of the bounds is full. Codes asked
	// for at once do not pass a bound together, and one that waited too long
	// for others is ErrAttemptsBusy.
	Issue(ctx context.Context, r EmailCodeRequest) error
	// Abandon ends a code that was not mailed. It stays counted.
	Abandon(ctx context.Context, flow EmailFlow) error
	// Try spends one of flow's tries and answers whether code is the one
	// mailed to address for it, or ErrCodeRejected.
	Try(ctx context.Context, flow EmailFlow, address mail.Address, code EmailCode) error
	// GiveBack returns the try of a right code that changed nothing.
	GiveBack(ctx context.Context, flow EmailFlow) error
	// SignUp makes a, whose way to sign in is address, and the session of
	// open, and spends every code of address, all or nothing. It answers
	// ErrCodeRejected where flow's code was spent meanwhile and
	// ErrSignInTaken where address has an account.
	SignUp(ctx context.Context, flow EmailFlow, address mail.Address, a Account, open Opening) error
	// Reset writes fresh as the password of the user of open, ends every
	// sign-in of theirs, forgets the browsers known for it, makes open's session, spends every code of address and
	// records the change, all or nothing. It answers ErrCodeRejected where
	// flow's code was spent meanwhile, ErrAccountAbsent where the user is
	// gone and what CheckReset does, and has changed nothing then.
	Reset(ctx context.Context, flow EmailFlow, address mail.Address, fresh Verifier, open Opening) error
	// Add is SignInStore.Add for a, whose way is address, and spends every
	// code of address with it. It answers ErrCodeRejected where flow's code
	// was spent meanwhile.
	Add(ctx context.Context, flow EmailFlow, address mail.Address, on *Session, a SignInAddition) error
}
