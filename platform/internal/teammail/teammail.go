// Package teammail keeps the mail of an organization's teams and says
// who receives each piece of it: the contact a team names, the one of
// the nearest team above that has one, or the owners and administrators
// (ADR-0394 decisions 8 to 10, ADR-0412).
package teammail

import (
	"cmp"
	"context"
	"time"

	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// ColumnBody is what a sealed body is bound to, which the stores that
// write it and the resealing name.
const ColumnBody = "team_mail.body"

// Bounds of a team's mail. A body's are those of a bot's mail.
const (
	// MaxWaiting is how many pieces wait at one team, and MaxOfWriter
	// how many of those one writer wrote.
	MaxWaiting  = 1000
	MaxOfWriter = 100
	// MaxPage bounds one read.
	MaxPage = 100
	// MaxScanned is how many pieces one read looks through for those the
	// reader receives, scanned at a time.
	MaxScanned = 1000
	scanned    = 200
	// attempts is how many times a write begins again where who receives
	// changed under it, or was not asked about yet.
	attempts = 8
)

// Sentinel errors.
var (
	ErrTeamNotFound = errorx.New(errorx.KindNotFound, "team not found")
	ErrNotFound     = registration.ErrMailNotFound
	// ErrSelf refuses a piece nobody but its writer would receive.
	ErrSelf     = registration.ErrOwnMail
	ErrHeld     = errorx.NewWithCode(errorx.KindAlreadyExists, "mail.held", "somebody else holds this mail", nil)
	ErrAnswered = errorx.NewWithCode(errorx.KindAlreadyExists, "mail.answered", "the mail is answered already", nil)
	ErrTeamFull = errorx.NewWithCode(errorx.KindResourceExhausted, "mail.team_full",
		"as much mail waits at the team as may", nil)
	ErrSenderFull = errorx.NewWithCode(errorx.KindResourceExhausted, "mail.sender_full",
		"as much mail of yours waits at the team as may", nil)
	ErrWriterRefused = errorx.NewWithCode(errorx.KindPermissionDenied, "mail.writer_refused",
		"you may not write to the bot that wrote this", nil)
	ErrInReplyTo = errorx.New(errorx.KindInvalidArgument, "inReplyTo is an answer of this team's to you")
	errUnsettled = errorx.New(errorx.KindUnavailable, "who receives the team's mail kept changing")
)

// Party is a person or a bot as a policy question names it.
type Party struct {
	GRN string
	// Owner is whom a bot acts for, a member or the organization, and a
	// person's own GRN. It is empty for one who is of the organization no
	// longer.
	Owner string
	// Seat is the address of the seat a member's bot is in, or was in
	// last, and empty for anybody else.
	Seat string
}

// Address is where p is written to: a member's bot at its seat, and
// anybody else at their own GRN.
func (p Party) Address() string { return cmp.Or(p.Seat, p.GRN) }

func (p Party) gone() bool { return p.Owner == "" }

// IsBot reports whether p is a bot.
func (p Party) IsBot() bool {
	g, err := grn.Parse(p.GRN)
	return err == nil && g.ServiceType == registration.ServiceType
}

// Pair is a writer and a bot that would receive what they wrote.
type Pair struct{ Writer, Bot Party }

// Ask answers of each pair whether the writer may send mail to the bot,
// which between two bots is asked both ways. An error is that nothing
// was decided.
type Ask func(ctx context.Context, pairs []Pair) ([]bool, error)

// Received is who received a piece when it was stored.
type Received string

// The kinds of those who receive.
const (
	ByTeam   Received = "team"
	ByAbove  Received = "above"
	ByAdmins Received = "admins"
)

// Piece is one piece of mail to a team that nobody answered.
type Piece struct {
	ID       string
	Org      grn.GRN
	Team     string
	TeamName string
	Writer   Party
	// WriterName is empty where there is none to show.
	WriterName string
	Body       string
	InReplyTo  string
	CreatedAt  time.Time

	Received Received
	// Via and ViaContact are the team above and its contact who received
	// it, for ByAbove, and ViaReceives says that one still can.
	Via         string
	ViaContact  Party
	ViaReceives bool

	// Holder is the address of whoever took it, empty for nobody, and
	// HolderBot the bot in the seat where that is a seat's.
	Holder     string
	HolderBot  string
	HolderName string
	HeldAt     time.Time
	AnsweredAt time.Time
	// Outside is whether outside words are in it, true where garam
	// cannot tell.
	Outside bool
}

// Answer is what a team answered, or garam for one that was deleted.
type Answer struct {
	ID       string
	Org      grn.GRN
	Team     string
	TeamName string
	// By is zero where garam wrote it, and where the account of who did
	// was deleted.
	By      Party
	ByName  string
	ByGaram bool
	// For is who wrote the piece it answers.
	For       string
	InReplyTo string
	Body      string
	CreatedAt time.Time
	// Outside is as [Piece]'s.
	Outside bool
}

// Draft is a piece to be stored.
type Draft struct {
	Team      string
	Writer    Party
	Body      string
	InReplyTo string
}

// Place is a team as the chart has it.
type Place struct {
	Name string
	// Parent is empty at the top.
	Parent string
	// Contact is whom the team names, zero where that one cannot receive
	// now or it names nobody.
	Contact Party
}

// Chart is where the teams of an organization stand, whom each names,
// and who its owners and administrators are.
type Chart struct {
	Teams  map[string]Place
	Admins []string
}

// Selection says which pieces to read: all of the organization's, or
// those of Teams and those the contact at Via received.
type Selection struct {
	Every bool
	Teams []string
	Via   string
}

// Settle decides, in the transaction that writes, from the chart as it
// is then. Its error leaves nothing written.
type (
	Settle     func(Chart) (Receiver, error)
	SettleHeld func(Chart, Piece) error
)

// Said is the body of a piece, and whether outside words are in it.
type Said struct {
	Body    string
	Outside bool
}

// Store keeps the mail. What writes holds the organization's lock in
// its shared form, which a change of a contact, a team or who is in one
// takes whole.
type Store interface {
	// Address is where a bot is written to: a member's bot at its seat.
	Address(ctx context.Context, bot string) (string, error)
	Chart(ctx context.Context, org grn.GRN) (Chart, error)
	// Send stores the draft for whom settle says, or answers
	// ErrTeamFull, ErrSenderFull or ErrInReplyTo.
	Send(ctx context.Context, org grn.GRN, d Draft, settle Settle) (Piece, error)
	// Waiting answers the pieces sel names, the oldest first, without
	// their bodies.
	Waiting(ctx context.Context, org grn.GRN, sel Selection, f listfilter.Filter) ([]Piece, error)
	// Bodies answers the body of each piece of ids there is, and whether
	// outside words are in it.
	Bodies(ctx context.Context, org grn.GRN, ids []string) (map[string]Said, error)
	// Piece answers one, answered or not, or ErrNotFound.
	Piece(ctx context.Context, org grn.GRN, id string) (Piece, error)
	// Take has holder hold the piece where settle allows it.
	Take(ctx context.Context, org grn.GRN, id, holder string, settle SettleHeld) (Piece, error)
	// Reply takes the piece as Take does and stores by's answer to it.
	Reply(ctx context.Context, org grn.GRN, id, holder string, by Party, body string, settle SettleHeld) (Answer, error)
	// Replies answers what was answered to person in the organizations
	// they are a member of and not suspended in, the newest first.
	Replies(ctx context.Context, person grn.GRN, f listfilter.Filter) ([]Answer, error)
	// AnswersWaiting answers what was answered to bot that it has not
	// taken, the oldest first, and TakeAnswer marks one taken, or is
	// ErrNotFound.
	AnswersWaiting(ctx context.Context, org, bot grn.GRN, f listfilter.Filter) ([]Answer, error)
	TakeAnswer(ctx context.Context, org, bot grn.GRN, id string) error
}
