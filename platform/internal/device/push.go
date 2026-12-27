package device

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// Platform is the system a phone runs, by which its push service is picked.
type Platform string

const (
	PlatformIOS     Platform = "ios"
	PlatformAndroid Platform = "android"
)

// PushToken is where a phone's push service reaches it. Token is that
// service's own word, whose meaning nothing before the Pusher reads, and
// is kept out of every log, error and answer.
type PushToken struct {
	Platform Platform
	Token    string
	// Language is that of the phone, ko or en.
	Language string
	// Registration names the one registration the token came by.
	Registration string
}

// Sentence is all a push says (garam ADR-0447 §7).
func (t PushToken) Sentence() string {
	if t.Language == "ko" {
		return "새 메시지"
	}
	return "New message"
}

// Pusher asks one push service to wake a phone with the sentence. It
// answers nil where the service took the push, and otherwise an error
// that is ErrPushGone, ErrPushLater or ErrPushDeclined and holds no
// token.
type Pusher interface {
	Push(ctx context.Context, to PushToken) error
}

// What a push service answers to a push it did not take.
var (
	// ErrPushGone is a token the service knows no longer.
	ErrPushGone = errors.New("the push service does not know the token")
	// ErrPushLater is a service that is out of reach or takes no more now.
	ErrPushLater = errors.New("the push service takes no push now")
	// ErrPushDeclined is a push the service will not take as it is.
	ErrPushDeclined = errors.New("the push service declined the push")
)

// ErrPushRefused is a registration that is no phone's, or whose token or
// language garam does not take.
var ErrPushRefused = errorx.NewWithReason(errorx.KindInvalidArgument,
	errorx.Reason{Code: "remote.push"}, "that push token is not taken")

// How often a phone is woken at most: what is asked within pushesApart of
// a push is that push, and a day, by the database's clock, has so many.
const (
	pushesApart = 30 * time.Second
	pushesADay  = 200
)

const tokenAtMost = 4096

// check refuses what is no token of any push service: one is some printed
// ASCII characters.
func (t PushToken) check() error {
	if t.Token == "" || len(t.Token) > tokenAtMost || (t.Language != "ko" && t.Language != "en") ||
		(t.Platform != PlatformIOS && t.Platform != PlatformAndroid) {
		return ErrPushRefused
	}
	for _, c := range []byte(t.Token) {
		if c <= ' ' || c > '~' {
			return ErrPushRefused
		}
	}
	return nil
}

// RegisterPush keeps to as where the phone id, which session claimed, is
// woken, in place of what was held.
func (s *Service) RegisterPush(ctx context.Context, owner grn.GRN, session string, id remote.Hash, to PushToken) error {
	if err := to.check(); err != nil {
		return err
	}
	return s.store.PutPush(ctx, owner, session, id, to)
}

// DropPush forgets where the device id, which session claimed, is woken.
func (s *Service) DropPush(ctx context.Context, owner grn.GRN, session string, id remote.Hash) error {
	return s.store.DeletePush(ctx, owner, session, id)
}

// TakePush takes one push of the phone to on behalf of the host from, and
// answers where it goes. It takes none where to is not to be woken now,
// and only a platform pushers has one of is taken.
func (s *Service) TakePush(
	ctx context.Context, owner grn.GRN, from, to remote.Hash, pushers map[Platform]Pusher,
) (PushToken, bool, error) {
	platforms := make([]Platform, 0, len(pushers))
	for platform := range pushers {
		platforms = append(platforms, platform)
	}
	slices.Sort(platforms)
	return s.store.ClaimPush(ctx, owner, from, to, platforms, pushesApart, pushesADay)
}

// PushWait is how long until the bound between two pushes of the phone to
// has passed, and nothing where it has.
func (s *Service) PushWait(ctx context.Context, owner grn.GRN, to remote.Hash) (time.Duration, error) {
	return s.store.PushWait(ctx, owner, to, pushesApart)
}

// StillWaits is whether something one of from sent still waits for to.
func (s *Service) StillWaits(ctx context.Context, owner grn.GRN, from []remote.Hash, to remote.Hash) (bool, error) {
	return s.store.StillWaits(ctx, owner, from, to)
}

// SendPush gives pusher the push that was taken of to, and forgets a token its
// service knows no longer.
func (s *Service) SendPush(ctx context.Context, owner grn.GRN, to remote.Hash, token PushToken, pusher Pusher) error {
	err := pusher.Push(ctx, token)
	if errors.Is(err, ErrPushGone) {
		return s.store.ForgetPush(ctx, owner, to, token.Registration)
	}
	return err
}

// Wake takes and sends one push, in that order, where one is due.
func (s *Service) Wake(ctx context.Context, owner grn.GRN, from, to remote.Hash, pushers map[Platform]Pusher) error {
	token, due, err := s.TakePush(ctx, owner, from, to, pushers)
	if err != nil || !due {
		return err
	}
	return s.SendPush(ctx, owner, to, token, pushers[token.Platform])
}
