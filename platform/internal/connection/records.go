package connection

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// CallState is where a call stands (ADR-0477 decision 7).
type CallState string

// The states of a call.
const (
	CallWaiting  CallState = "waiting"
	CallHanding  CallState = "handing"
	CallDid      CallState = "done"
	CallFailed   CallState = "failed"
	CallUnclear  CallState = "unclear"
	CallDenied   CallState = "denied"
	CallCanceled CallState = "canceled"
	CallLapsed   CallState = "lapsed"
	CallEnded    CallState = "ended"
)

// Reason is why a call was canceled or failed, or is unclear.
type Reason string

// The reasons of a call.
const (
	ReasonStopped         Reason = "stopped"
	ReasonChatDeleted     Reason = "chat_deleted"
	ReasonBotGone         Reason = "bot_gone"
	ReasonAskerGone       Reason = "asker_gone"
	ReasonConnectionGone  Reason = "connection_gone"
	ReasonBlocked         Reason = "blocked"
	ReasonNotHanded       Reason = "not_handed"
	ReasonRefused         Reason = "refused"
	ReasonReconnectNeeded Reason = "reconnect_needed"
	// ReasonPersonOnly is a connection that serves a person's work
	// alone, asked of work no person asked for.
	ReasonPersonOnly    Reason = "person_only"
	ReasonNoAnswer      Reason = "no_answer"
	ReasonServiceFailed Reason = "service_failed"
)

// Press is what the person who answers does with a call (decision 9).
type Press string

// The presses.
const (
	PressAllow     Press = "allow"
	PressDeny      Press = "deny"
	PressSendAgain Press = "send_again"
	PressEnd       Press = "end"
)

const (
	// maxAnswer is how much of a service's answer is kept (decision 13).
	maxAnswer = 256 << 10
	// HandingFor is how long a row stands as handed over before nobody
	// can tell its end: the replica that handed it over is gone.
	HandingFor = 3 * time.Minute
	// AskLapses is how long an ask waits for its answer, and how long a
	// failed or unclear one waits for a press.
	AskLapses = 7 * 24 * time.Hour
	// ContentsKept is how long what a call said is kept once it ended.
	ContentsKept = 30 * 24 * time.Hour
	// CallSweep is how often a process sweeps the calls.
	CallSweep = 30 * time.Second
)

// The columns a call's sealed values are bound to (ADR-0477 decision
// 13), which the store and the resealing name alike.
const (
	ColumnCallAsked    = "connection_calls.asked"
	ColumnCallAnswered = "connection_calls.answered"
)

// The refusals of a call's record.
var (
	ErrNoCall = errorx.NewWithCode(errorx.KindNotFound, "connection.call_not_found",
		"there is no such call", nil)
	ErrRequestReused = errorx.NewWithCode(errorx.KindFailedPrecondition, "connection.request_reused",
		"this requestId was used for another call", nil)
	ErrCallChanged = errorx.NewWithCode(errorx.KindAborted, "connection.call_changed",
		"what this asks has changed: look at it again", nil)
)

// Contents is what was asked, which is sealed where it is kept and
// deleted 30 days after the call ended.
type Contents struct {
	// Arguments are the bot's JSON object, byte for byte.
	Arguments string `json:"arguments"`
	Why       string `json:"why,omitempty"`
	// Account is the account at the service the connection acts as.
	Account string `json:"account,omitempty"`
	// Key keys the digest, so nobody tests a guess against it.
	Key []byte `json:"key"`
}

// Result is what the service answered. All of it is outside words, but
// for Own.
type Result struct {
	Answer string `json:"answer,omitempty"`
	Cut    bool   `json:"cut,omitempty"`
	Words  string `json:"words,omitempty"`
	// Own is that all of it is garam's own words.
	Own bool `json:"own,omitempty"`
}

// outside reports whether it holds words of the service's.
func (r Result) outside() bool { return !r.Own && (r.Answer != "" || r.Words != "") }

// Call is one call of a bot.
type Call struct {
	ID         uuid.UUID
	Org, Bot   grn.GRN
	Connection string
	Provider   string
	// Number is which connecting of the connection it was made of.
	Number int
	Tool   string
	Run    uuid.UUID
	// Turn is the run's chat turn, zero for work of no chat.
	Turn    uuid.UUID
	Request uuid.UUID
	Askers  []grn.GRN
	// Asked is set where a person was asked.
	Asked bool
	// Reads is set for a call that only reads, which has no row.
	Reads     bool
	State     CallState
	Reason    Reason
	Revision  int
	Handovers int
	Digest    string
	// AnsweredBy is who pressed last.
	AnsweredBy grn.GRN
	// Contents is nil once it was deleted, and for a reader who is told
	// no argument.
	Contents *Contents
	Result   Result
	AskedAt  time.Time
	EndedAt  time.Time
	// ForPerson is what was judged of the run, which is read again as the
	// row is written. It is not stored, and neither is Anyway, that a
	// person was asked though the bot's value is allow.
	ForPerson bool
	Anyway    bool
}

// work is what c is made for.
func (c Call) work() Work { return Work{Org: c.Org, Bot: c.Bot, Askers: c.Askers, Asked: c.Asked} }

// CallRun is the run a call is made in.
type CallRun struct {
	ID uuid.UUID
	// Turn is zero for work of no chat.
	Turn   uuid.UUID
	Askers []grn.GRN
	// ForPerson is that a person asked for the run
	// (botrun.Kind.ForPerson).
	ForPerson bool
}

// Pressing is what a press makes of the row it was shown.
type Pressing struct {
	State  CallState
	Reason Reason
	// By is who pressed.
	By grn.GRN
}

// CallStore keeps the calls.
type CallStore interface {
	openAsks
	// Run answers the run of the bot, and botrun's ErrOver where it was told
	// to stop or has ended. With last, one that ended by itself is no
	// refusal (ADR-0478 decision 10).
	Run(ctx context.Context, org, bot grn.GRN, run uuid.UUID, last bool) (CallRun, error)
	// ForPerson reports whether a person asked for the run, whether it
	// still stands or not, and false where it is kept no longer.
	ForPerson(ctx context.Context, org, bot grn.GRN, run uuid.UUID) (bool, error)
	// Owner is the owner of a registered bot, and zero for another.
	Owner(ctx context.Context, org, bot grn.GRN) (grn.GRN, error)
	// ByRequest answers the row the bot's key made, whatever connection
	// it was of, and false where none did.
	ByRequest(ctx context.Context, org, bot grn.GRN, request uuid.UUID) (Call, bool, error)
	// Add writes the row c, handed over or waiting, while its run
	// stands. A waiting one is written with the row of the Inbox of
	// answerer, in one transaction, and within MaxOpenAsks. Where the
	// key already made a row, that row is answered and made is false.
	// It is ErrJudgedStale where the bot's value or who answers is no
	// longer what c was judged by. The row answered is the one written,
	// read back from nowhere.
	Add(ctx context.Context, c Call, answerer grn.GRN) (_ Call, made bool, _ error)
	// Get answers the call, or ErrNoCall.
	Get(ctx context.Context, org grn.GRN, id uuid.UUID) (Call, error)
	// Calls is Get of each of ids, without those that are not there.
	Calls(ctx context.Context, org grn.GRN, ids []uuid.UUID) (map[uuid.UUID]Call, error)
	// Press moves c where it still stands at c's revision, and, to hand
	// it over, the bot still has the connection. False is that neither
	// held and nothing was written.
	Press(ctx context.Context, c Call, to Pressing) (bool, error)
	// Settle writes c's state, reason and result where the row is still
	// handed over as the handing c was read at, and nothing was pressed.
	Settle(ctx context.Context, c Call) (bool, error)
	// Refusal answers why c's work cannot go on, and empty where it can:
	// that no person stopped its run, its chat stands, and the bot, its
	// owner and each who asked are active.
	Refusal(ctx context.Context, c Call, owner grn.GRN) (Reason, error)
	// Read records a call that only reads, or one refused after it was
	// decided.
	Read(ctx context.Context, c Call) error
	// Refused records a call that was refused before it was decided,
	// once for its ID.
	Refused(ctx context.Context, c Call) error
	// RunBegunFor reports whether the run was begun for the call, once it
	// was answered (ADR-0477 decision 10).
	RunBegunFor(ctx context.Context, run, call uuid.UUID) (bool, error)
	// InboxRows are owner's rows of calls, as l asks for them.
	InboxRows(ctx context.Context, org, owner grn.GRN, l InboxListing) ([]InboxRow, error)
	// OpenRows are owner's rows of the calls that offer a press.
	OpenRows(ctx context.Context, org, owner grn.GRN) ([]InboxRow, error)
	// Cards are the asked calls of person's chats, as l asks for them.
	Cards(ctx context.Context, org, person grn.GRN, l CardListing) ([]CardTurn, error)
	// Name is the nickname of a member, and empty for anybody else.
	Name(ctx context.Context, org, person grn.GRN) (string, error)
	// Sweep ends what stood too long and deletes what was kept long
	// enough.
	Sweep(ctx context.Context) error
}

// digest is the keyed digest of what a person is shown: the service, the
// account, the connecting, the tool and the arguments.
func digest(c Call) string {
	h := hmac.New(sha256.New, c.Contents.Key)
	for _, part := range []string{c.Provider, c.Contents.Account, c.Connection, c.Tool, c.Contents.Arguments} {
		var n [8]byte
		binary.BigEndian.PutUint64(n[:], uint64(len(part)))
		h.Write(n[:])
		h.Write([]byte(part))
	}
	var n [8]byte
	binary.BigEndian.PutUint64(n[:], uint64(c.Number)) //nolint:gosec // a count
	h.Write(n[:])
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

// sameRequest reports whether a call sent again is the one c was made
// by. Arguments that were deleted match nothing.
func sameRequest(c Call, connection, tool string, arguments json.RawMessage) bool {
	return c.Connection == connection && c.Tool == tool && c.Contents != nil &&
		c.Contents.Arguments == string(arguments)
}
