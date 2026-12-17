package bot

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"regexp"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// TokenExecutionContractVersion names the contract the execution
// routes serve, carried in the Garam-Contract-Version header:
// activation and introspection take the bot's token minted for the
// caller, and a recovery signs nothing (ADR-0100, ADR-0118).
const TokenExecutionContractVersion = "execution-fence.v2"

// Execution sentinels (ADR-0078). A refusal of a protected write names
// which part of the fence refused it; none says which process holds
// the bot now.
var (
	// ErrExecutionTokenRequired refuses a write without a token for a
	// bot whose execution is fenced.
	ErrExecutionTokenRequired = errorx.New(errorx.KindUnauthenticated, "execution token required")
	// ErrExecutionTokenStale refuses a token that is not the current
	// activation's: an older generation's, a deactivated one, or one a
	// remint replaced.
	ErrExecutionTokenStale = errorx.New(errorx.KindPermissionDenied, "execution token is not current")
	// ErrCredentialFenced refuses a bot access token outside its validity at
	// this instant, or outside the bot's current assignment or
	// lineage.
	ErrCredentialFenced = errorx.New(errorx.KindFailedPrecondition, "credential is not current")
	// ErrActivationStale refuses an activation naming another
	// activation than the bot's most recent one as what it replaces.
	ErrActivationStale = errorx.New(errorx.KindAborted, "activation does not replace the most recent one")
	// ErrActivationConflict refuses a request identifier already used
	// with a different request.
	ErrActivationConflict = errorx.New(errorx.KindAlreadyExists, "activation request identifier reused with a different request")
	// ErrActivationEnded refuses a retry of an activation that has
	// ended: an ended activation is never revived.
	ErrActivationEnded = errorx.New(errorx.KindFailedPrecondition, "activation has ended")
	// ErrGenerationUsed refuses a generation already activated in the
	// bot's current lineage.
	ErrGenerationUsed = errorx.New(errorx.KindAlreadyExists, "generation was already activated in this lineage")
	// ErrActivationNotFound answers an activation identifier the bot
	// never had.
	ErrActivationNotFound = errorx.New(errorx.KindNotFound, "activation not found")
	// ErrAuthorityExpired refuses an act whose grant or handoff expired
	// before the fence was taken, however recently it was checked.
	ErrAuthorityExpired = errorx.New(errorx.KindPermissionDenied, "authority expired")
	// ErrIssuedByLifecycle refuses a token for a bot whose execution
	// holds no lineage yet: its lifecycle authority opens one, and its
	// tokens are minted inside it (ADR-0078, ADR-0100).
	ErrIssuedByLifecycle = errorx.New(errorx.KindFailedPrecondition, "bot access tokens are minted inside the lineage its lifecycle authority opened")
	// ErrUnsupportedTokenExecutionContract refuses a request carrying
	// no contract version, or another.
	ErrUnsupportedTokenExecutionContract = errorx.New(errorx.KindInvalidArgument,
		"unsupported Garam-Contract-Version: a request presenting a token is served under "+TokenExecutionContractVersion)
	// ErrTokenNotProven refuses a forwarded token that does not prove
	// the bot it is presented for: not a token's shape, unknown,
	// minted for another bot, or minted to be shown to another
	// audience (ADR-0100).
	ErrTokenNotProven = errorx.New(errorx.KindInvalidArgument, "the token does not prove the bot it is presented for")
	// ErrRecoveryConflict refuses a recovery request identifier reused
	// with another body or reference, or a reference that already
	// recovered.
	ErrRecoveryConflict = errorx.New(errorx.KindAlreadyExists, "recovery conflicts with an earlier one")
	// ErrNotALifecycleAuthority refuses a caller that is not an
	// operator on a lifecycle route.
	ErrNotALifecycleAuthority = errorx.New(errorx.KindPermissionDenied, "caller holds no lifecycle authority")
)

var generationPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Generation names one process start of a bot: 128 random bits in
// lowercase hex, minted by the runtime. It is neither the epoch nor a
// Pod (ADR-0078).
type Generation string

// ParseGeneration accepts exactly the runtime's form.
func ParseGeneration(s string) (Generation, error) {
	if !generationPattern.MatchString(s) {
		return "", errorx.New(errorx.KindInvalidArgument, "generation must be 32 lowercase hex characters")
	}
	return Generation(s), nil
}

var requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]{1,128}$`)

// RequestID is what makes a lifecycle request retryable: the same
// identifier with the same request answers what the first one did.
type RequestID string

// ParseRequestID accepts 1 to 128 unreserved URL characters.
func ParseRequestID(s string) (RequestID, error) {
	if !requestIDPattern.MatchString(s) {
		return "", errorx.New(errorx.KindInvalidArgument, "request identifier must be 1-128 unreserved characters")
	}
	return RequestID(s), nil
}

// ActivationID names one activation. It never changes, so it is what
// a later activation names as the one it replaces.
type ActivationID uuid.UUID

func (id ActivationID) String() string { return uuid.UUID(id).String() }

// ParseActivationID reads an activation identifier off the wire.
func ParseActivationID(s string) (ActivationID, error) {
	u, err := uuid.Parse(s)
	if err != nil {
		return ActivationID{}, errorx.Wrap(err, "activation id", errorx.KindInvalidArgument)
	}
	return ActivationID(u), nil
}

// Lineage names the credentials a recovery issued from. The legacy
// cohort, every certificate issued before a bot's first recovery,
// has none, and is a nil *Lineage wherever one is optional.
type Lineage uuid.UUID

func (l Lineage) String() string { return uuid.UUID(l).String() }

// NewLineage mints the lineage a recovery moves a bot to.
func NewLineage() Lineage { return Lineage(uuid.New()) }

// Token is the secret an activation hands the runtime. Only its hash
// is stored.
type Token [32]byte

// TokenHash is what a store keeps of a Token and compares against.
type TokenHash [32]byte

// NewToken draws a token from the system's random source.
func NewToken() (Token, error) {
	var t Token
	if _, err := rand.Read(t[:]); err != nil {
		return Token{}, errorx.Wrap(err, "execution token")
	}
	return t, nil
}

// ParseToken reads a token in the unpadded base64url form String
// writes.
func ParseToken(s string) (Token, error) {
	var t Token
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) != len(t) {
		return Token{}, errorx.New(errorx.KindInvalidArgument, "execution token is malformed")
	}
	copy(t[:], b)
	return t, nil
}

func (t Token) String() string { return base64.RawURLEncoding.EncodeToString(t[:]) }

// Hash returns what a store keeps of the token.
func (t Token) Hash() TokenHash { return sha256.Sum256(t[:]) }

// Credential is a bot access token as the fence reads it: which one, and
// when it is valid. It is taken from a token the listener or a mint's
// record resolved, never from a field a caller wrote.
type Credential struct {
	Serial    string
	NotBefore time.Time
	NotAfter  time.Time
}

// Fencing is what a protected write of a bot presents to the
// execution fence (ADR-0080): the bot access token its request
// authenticated with and the execution token it carries, if any. The
// domain owning the write runs the fence first in its own transaction.
type Fencing struct {
	Bot        grn.GRN
	Credential Credential
	Token      *TokenHash
}

// TokenBytes is the token hash as the fence's SQL surface reads it,
// nil where the write carries no token.
func (f Fencing) TokenBytes() []byte {
	if f.Token == nil {
		return nil
	}
	return f.Token[:]
}

// ExecutionAdmission is what the fence answered a protected write.
type ExecutionAdmission string

const (
	AdmissionAdmitted         ExecutionAdmission = "admitted"
	AdmissionUnknownBot       ExecutionAdmission = "unknown_bot"
	AdmissionTokenRequired    ExecutionAdmission = "token_required"
	AdmissionTokenStale       ExecutionAdmission = "token_stale"
	AdmissionCredentialFenced ExecutionAdmission = "credential_fenced"
)

// Err returns nil for an admitted write and the refusal otherwise. An
// answer the fence does not give is an internal error rather than an
// admission.
func (a ExecutionAdmission) Err() error {
	switch a {
	case AdmissionAdmitted:
		return nil
	case AdmissionUnknownBot:
		return ErrBotNotFound
	case AdmissionTokenRequired:
		return ErrExecutionTokenRequired
	case AdmissionTokenStale:
		return ErrExecutionTokenStale
	case AdmissionCredentialFenced:
		return ErrCredentialFenced
	}
	return errorx.New(errorx.KindInternal, "unknown admission answer")
}

// EndReason says what ended an activation.
type EndReason string

const (
	EndSuperseded  EndReason = "superseded"
	EndDeactivated EndReason = "deactivated"
	EndRecovered   EndReason = "recovered"
	EndReassigned  EndReason = "reassigned"
)

// Activation is one generation of a bot admitted to act, under the
// lineage it was checked in.
type Activation struct {
	ID           ActivationID
	Bot          grn.GRN
	Generation   Generation
	Epoch        int
	Lineage      *Lineage
	TokenVersion int64
	// Ended is nil while the activation is current.
	Ended *EndReason
}

// Lifecycle is what a lifecycle authority established before the
// fence is taken (ADR-0078): which assignee it covered, and until when
// its grant holds. The store rechecks both under the lock.
type Lifecycle struct {
	Assignee       grn.GRN
	GrantExpiresAt time.Time
}

// ActivationRequest is an activation the authority admitted, as the
// store applies it. Replaces is nil only for a bot never activated.
type ActivationRequest struct {
	Bot          grn.GRN
	RequestID    RequestID
	Generation   Generation
	Epoch        int
	Replaces     *ActivationID
	Audience     grn.GRN
	GrantID      string
	OperationRef *string
	Authority    Lifecycle
	Credential   Credential
	TokenHash    TokenHash
}

// Execution is a bot's execution as it stands: its lineage, the
// activation admitting writes now if any, and the most recent one.
type Execution struct {
	Bot     grn.GRN
	Lineage *Lineage
	Current *CurrentActivation
	Latest  *ActivationID
}

// Snapshot is what one read of a bot's execution answers for a
// presented certificate: facts that were current together.
type Snapshot struct {
	// Assignee is nil for a bot with no assignment.
	Assignee          *grn.GRN
	Epoch             int
	CredentialCurrent bool
	Current           *CurrentActivation
}

// CurrentActivation is the activation whose token admits writes now.
type CurrentActivation struct {
	ID         ActivationID
	Generation Generation
}

// RecoveryRequest is a recovery the authority admitted: the new
// lineage, in which the assignee mints the bot's access tokens (ADR-0100).
type RecoveryRequest struct {
	Bot            grn.GRN
	RequestID      RequestID
	Epoch          int
	Authority      Lifecycle
	TokenExpiresAt time.Time
	OperationRef   string
	BodySHA256     [32]byte
	Lineage        Lineage
}

// Recovery is what a recovery recorded, the first time and on a retry.
type Recovery struct {
	Lineage Lineage
}

// RecoveredCredential is what a recovery answers: the new lineage.
type RecoveredCredential struct {
	Lineage Lineage
}
