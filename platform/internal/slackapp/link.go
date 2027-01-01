package slackapp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Why an account was not linked, as the member is told.
const (
	ReasonLinked         = "slack_linked"
	ReasonOtherWorkspace = "slack_other_workspace"
	ReasonDenied         = "slack_denied"
	ReasonAccountTaken   = "slack_account_taken"
	ReasonLinkExpired    = "slack_link_expired"
	ReasonNoAnswer       = "slack_no_answer"
)

// A try that failed. Each goes to the member as its reason, and none says
// whose an account is.
var (
	// ErrLinked refuses a start where the member has linked an account.
	ErrLinked = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonLinked},
		"you have linked a Slack account already, which you end first")
	ErrOtherWorkspace = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonOtherWorkspace},
		"the account is of a workspace the organization did not connect")
	ErrDenied = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonDenied},
		"Slack or the person did not allow it")
	ErrAccountTaken = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonAccountTaken},
		"another member has linked that Slack account")
	ErrLinkExpired = errorx.NewWithReason(errorx.KindFailedPrecondition, errorx.Reason{Code: ReasonLinkExpired},
		"linking was not started in this browser, was already finished, or took longer than ten minutes")
	ErrNoAnswer = errorx.NewWithReason(errorx.KindUnavailable, errorx.Reason{Code: ReasonNoAnswer},
		"Slack did not answer, or what it answered did not hold")
)

// WhyNot is the reason a member is told for err, which a try ended with.
// It is false of garam's own failure, which has none.
func WhyNot(err error) (string, bool) {
	for _, why := range []error{ErrOtherWorkspace, ErrDenied, ErrAccountTaken, ErrLinkExpired, ErrNoAnswer} {
		if errors.Is(err, why) {
			reason, _ := errorx.ReasonOf(why)
			return reason.Code, true
		}
	}
	return "", false
}

const (
	// LinkTTL is how long a member has at Slack's sign-in.
	LinkTTL = 10 * time.Minute
	// TryKept is how long after its start a try is told of.
	TryKept = time.Hour
	// AnswerKept is how long what Slack answered is taken for what it
	// answers now (ADR-0478 decision 15).
	AnswerKept = time.Minute
)

// Link is a member's own account in their organization's workspace.
type Link struct {
	// SlackUser is Slack's ID of it, which leaves garam nowhere.
	SlackUser string
	At        time.Time
	// Name is what Slack named it at NamedAt, which is zero where it is kept
	// no more.
	Name    string
	NamedAt time.Time
}

// Try is one start of a link by a member.
type Try struct {
	ID        string
	Org       grn.GRN
	User      grn.GRN
	StartedAt time.Time
	// Ended is empty while it waits, ReasonLinked where it linked an
	// account, and otherwise why it did not.
	Ended string
}

// Start is a try as it is begun: what its return has to bring back, as
// digests, and the session it has to come back in.
type Start struct {
	Org, User grn.GRN
	Session   string
	State     []byte
	Nonce     []byte
	At        time.Time
}

// LinkStore keeps which member an account of Slack's is, and the last try
// of each.
type LinkStore interface {
	// WorkspaceOf answers the organization's workspace, or ErrNotConnected.
	WorkspaceOf(ctx context.Context, org grn.GRN) (Workspace, error)
	// LinkOf answers the member's link, or false where they have none.
	LinkOf(ctx context.Context, org, user grn.GRN) (Link, bool, error)
	// KeepName keeps what Slack named an account at, and forgets the names
	// kept for longer than AnswerKept.
	KeepName(ctx context.Context, w Workspace, slackUser, name string, at time.Time) error
	// LastTry answers the member's last try begun after since.
	LastTry(ctx context.Context, org, user grn.GRN, since time.Time) (Try, bool, error)
	// Begin keeps a try in place of the member's last one, whose return
	// links nobody from then on.
	Begin(ctx context.Context, s Start) error
	// Spend answers the try state names, begun in that session after since,
	// and the digest of its nonce. It answers each once, and ErrLinkExpired
	// for any other state, which it changes nothing for.
	Spend(ctx context.Context, state []byte, session string, since time.Time) (Try, []byte, error)
	// Link links slackUser of the workspace to the member of t and ends t
	// so. It is ErrAccountTaken where another member has that account, and
	// ErrLinkExpired where the workspace is the organization's no more, who
	// began t is no active member any more, or has linked another account
	// since.
	Link(ctx context.Context, t Try, w Workspace, slackUser string, at time.Time) error
	// Fail ends a try for a reason.
	Fail(ctx context.Context, t Try, reason string) error
	// Unlink ends the member's link, where there is one.
	Unlink(ctx context.Context, org, user grn.GRN) error
}

// LinksConfig is what Links are made with.
type LinksConfig struct {
	Store  LinkStore
	SignIn SignIn
	// Token answers the app's own token in a workspace.
	Token func(ctx context.Context, w Workspace) (string, error)
	// Ended is told that Slack ended the app in a workspace, which garam
	// learns as it asks Slack something there.
	Ended  func(ctx context.Context, w Workspace) error
	Logger *slog.Logger
	Now    func() time.Time
}

// Links link a member to their own account in Slack by Slack's sign-in
// (ADR-0478 decision 5).
type Links struct {
	store  LinkStore
	signIn signIn
	token  func(ctx context.Context, w Workspace) (string, error)
	ended  func(ctx context.Context, w Workspace) error
	logger *slog.Logger
	now    func() time.Time
}

// NewLinks makes Links.
func NewLinks(cfg LinksConfig) *Links {
	l := &Links{store: cfg.Store, token: cfg.Token, ended: cfg.Ended, logger: cfg.Logger, now: cfg.Now}
	if l.logger == nil {
		l.logger = slog.New(slog.DiscardHandler)
	}
	if l.now == nil {
		l.now = time.Now
	}
	l.signIn = newSignIn(cfg.SignIn, l.now)
	return l
}

// Mine is what a member is told of their own account.
type Mine struct {
	Connected bool
	Linked    *Linked
	LastTry   *Try
}

// Linked is an account as Slack names it now; Name is empty where Slack
// does not answer.
type Linked struct {
	Name string
	At   time.Time
}

// Mine reads user's own link in org, and how their last try went.
func (l *Links) Mine(ctx context.Context, org, user grn.GRN) (Mine, error) {
	w, err := l.store.WorkspaceOf(ctx, org)
	if errors.Is(err, ErrNotConnected) {
		return Mine{}, nil
	}
	if err != nil {
		return Mine{}, err
	}
	out := Mine{Connected: true}
	now := l.now()
	t, tried, err := l.store.LastTry(ctx, org, user, now.Add(-TryKept))
	if err != nil {
		return Mine{}, err
	}
	if tried {
		if t.Ended == "" && !now.Before(t.StartedAt.Add(LinkTTL)) {
			t.Ended = ReasonLinkExpired
		}
		out.LastTry = &t
	}
	// The link is read after the try, so that a try that linked an account
	// is never there without it.
	link, linked, err := l.store.LinkOf(ctx, org, user)
	if err != nil || !linked {
		return out, err
	}
	out.Linked = &Linked{Name: l.name(ctx, w, link), At: link.At}
	return out, nil
}

// name is how Slack names a person of w now, and empty where it does not
// say.
func (l *Links) name(ctx context.Context, w Workspace, of Link) string {
	now := l.now()
	if now.Before(of.NamedAt.Add(AnswerKept)) {
		return of.Name
	}
	token, err := l.token(ctx, w)
	var name string
	if err == nil {
		name, err = l.signIn.nameOf(ctx, token, of.SlackUser)
	}
	if err == nil {
		if err = l.store.KeepName(ctx, w, of.SlackUser, name, now); err != nil {
			l.logger.WarnContext(ctx, "the name of a linked Slack account was not kept",
				slog.String("org", w.Org.String()), slog.String("error", err.Error()))
		}
		return name
	}
	if errors.Is(err, errAppEnded) {
		err = l.ended(context.WithoutCancel(ctx), w)
	}
	if err != nil {
		l.logger.WarnContext(ctx, "the name of a linked Slack account was not read",
			slog.String("org", w.Org.String()), slog.String("error", err.Error()))
	}
	return ""
}

// Start begins a try of user's in the browser of session, and answers the
// address of Slack's sign-in.
func (l *Links) Start(ctx context.Context, org, user grn.GRN, session string) (string, error) {
	w, err := l.store.WorkspaceOf(ctx, org)
	if err != nil {
		return "", err
	}
	if _, linked, err := l.store.LinkOf(ctx, org, user); err != nil || linked {
		if err == nil {
			err = ErrLinked
		}
		return "", err
	}
	state, nonce := randomWord(), randomWord()
	if err := l.store.Begin(ctx, Start{Org: org, User: user, Session: session,
		State: digest(state), Nonce: digest(nonce), At: l.now()}); err != nil {
		return "", err
	}
	return l.signIn.address(w.Team, state, nonce), nil
}

// Return is what Slack sent a browser back with.
type Return struct {
	State string
	// Code is empty where Slack gave none, and Refused is set where it says
	// why.
	Code    string
	Refused bool
}

// Finish spends the try that back names in the browser of session and links
// the account that signed in to who began it. It answers the organization of
// the try, zero where the state names none. may answers whether they may
// still be in the organization. The reason of its error is what the member
// is told (WhyNot); an error without one is garam's own failure.
func (l *Links) Finish(ctx context.Context, session string, back Return, may func(ctx context.Context, t Try) error) (grn.GRN, error) {
	t, nonce, err := l.store.Spend(ctx, digest(back.State), session, l.now().Add(-LinkTTL))
	if err != nil {
		return grn.GRN{}, err
	}
	err = l.link(ctx, t, nonce, back, may)
	if err == nil {
		return t.Org, nil
	}
	reason, told := WhyNot(err)
	if !told {
		reason = ReasonNoAnswer
	}
	// The browser is answered either way, and a try that is not ended reads
	// as expired.
	if failed := l.store.Fail(context.WithoutCancel(ctx), t, reason); failed != nil {
		l.logger.ErrorContext(ctx, "a try of linking Slack was not ended", slog.String("org", t.Org.String()),
			slog.String("error", failed.Error()))
	}
	return t.Org, err
}

func (l *Links) link(ctx context.Context, t Try, nonce []byte, back Return, may func(ctx context.Context, t Try) error) error {
	switch {
	case back.Refused:
		return ErrDenied
	case back.Code == "":
		return ErrNoAnswer
	}
	if err := may(ctx, t); err != nil {
		if kind := errorx.KindOf(err); kind == errorx.KindPermissionDenied || kind == errorx.KindNotFound {
			return ErrLinkExpired
		}
		return err
	}
	w, err := l.store.WorkspaceOf(ctx, t.Org)
	if errors.Is(err, ErrNotConnected) {
		return ErrLinkExpired
	}
	if err != nil {
		return err
	}
	who, err := l.signIn.whoSignedIn(ctx, back.Code, nonce)
	if err != nil {
		if u := (*unanswered)(nil); errors.As(err, &u) {
			l.logger.WarnContext(ctx, "a Slack sign-in did not hold", slog.String("org", t.Org.String()),
				slog.String("error", u.why.Error()))
		}
		return err
	}
	if who.team != w.Team {
		return ErrOtherWorkspace
	}
	return l.store.Link(ctx, t, w, who.user, l.now())
}

// Unlink ends user's own link.
func (l *Links) Unlink(ctx context.Context, org, user grn.GRN) error {
	return l.store.Unlink(ctx, org, user)
}

// randomWord is 256 random bits.
func randomWord() string {
	b := make([]byte, 32)
	// It never fails (crypto/rand since Go 1.24).
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func digest(word string) []byte {
	sum := sha256.Sum256([]byte(word))
	return sum[:]
}
