package device

import (
	"context"
	"strings"
	"unicode"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
	"github.com/garamsh/garam/lib/remote"
)

// A request that a PC show its approval code (garam ADR-0514). garam
// hands it once to the stream the PC holds and keeps no copy of it. It
// gives no power but that of opening a window.

const (
	// AsksAnHour is how many requests one PC of an account takes.
	AsksAnHour = 5
	// askName is how many characters of the asking device's name are
	// handed on.
	askName = 100
)

// The answers of a PC.
const (
	AnswerOpened  = "opened"
	AnswerLocked  = "locked"
	AnswerRefused = "refused"
)

// Refusals of a request.
var (
	ErrListed = errorx.NewWithReason(errorx.KindAlreadyExists,
		errorx.Reason{Code: "remote.listed"}, "this device is in the list already")
	ErrPCOff = errorx.NewWithReason(errorx.KindAlreadyExists,
		errorx.Reason{Code: "remote.pc_off"}, "that PC does not answer")
	ErrAskLimit = errorx.NewWithReason(errorx.KindResourceExhausted,
		errorx.Reason{Code: "remote.ask_limit"}, "that PC was asked too often; open the code in its Settings")
	ErrAskForm = errorx.New(errorx.KindInvalidArgument, "that is not a request or an answer to one")
)

// AskNote is a request on its way to a PC, or the answer on its way back.
// Every process hears it and keeps none.
type AskNote struct {
	Owner string `json:"owner"`
	// Ask is the request's ID, which the asking device drew.
	Ask string `json:"ask"`
	// Of a request, To is the stream it is for: a listed PC's device ID,
	// or the session of a PC with remote use off.
	To   string `json:"to,omitempty"`
	Way  string `json:"way,omitempty"`
	Name string `json:"name,omitempty"`
	// Session is who sends the note: the asker of a request, the PC's of
	// an answer.
	Session string `json:"session"`
	// Of an answer, Device is the one the PC's session claimed, if any.
	Device string `json:"device,omitempty"`
	Answer string `json:"answer,omitempty"`
}

// Asks tells the requests and answers of a person, whichever process took
// them.
type Asks interface {
	Follow(owner grn.GRN) (<-chan AskNote, func())
}

// Askable is a PC with remote use off that holds its stream for requests.
type Askable struct {
	Session string
	// Device is the listed device the session claimed, or nil.
	Device *remote.Hash
}

// OutsideName is name as a PC is handed it: without what would break its
// line or turn the direction of text, and no longer than askName.
func OutsideName(name string) string {
	kept := []rune(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1
		}
		return r
	}, name))
	return strings.TrimSpace(string(kept[:min(len(kept), askName)]))
}

// OpenAskStream makes the caller's stream the one of its session, and
// answers its name.
func (s *Service) OpenAskStream(ctx context.Context, owner grn.GRN, session string) (string, error) {
	return s.store.OpenAskStream(ctx, owner, session)
}

// BeatAskStream notes that the stream is heard of, and reports false
// where it is no longer its session's.
func (s *Service) BeatAskStream(ctx context.Context, owner grn.GRN, session, stream string) (bool, error) {
	return s.store.BeatAskStream(ctx, owner, session, stream)
}

// CloseAskStream ends the stream, where it is still its session's.
func (s *Service) CloseAskStream(ctx context.Context, owner grn.GRN, session, stream string) error {
	return s.store.CloseAskStream(ctx, owner, session, stream)
}

// AskStreams answers the PCs of owner's that hold one now.
func (s *Service) AskStreams(ctx context.Context, owner grn.GRN) ([]Askable, error) {
	return s.store.AskStreams(ctx, owner)
}

// AskTarget answers the stream of owner's listed PC id that a request is
// handed to: its device's where that is open, and else the one for
// requests of the session that claimed it. One that holds neither is
// ErrPCOff.
func (s *Service) AskTarget(ctx context.Context, owner grn.GRN, id remote.Hash) (string, error) {
	listed, err := s.store.ListedDevice(ctx, owner, id)
	if err != nil {
		return "", err
	}
	if listed.Kind != remote.KindPC {
		return "", ErrUnknownDevice
	}
	present, err := s.store.Presences(ctx, owner)
	if err != nil {
		return "", err
	}
	for _, one := range present {
		if one.Device == id && one.Connected {
			return id.String(), nil
		}
	}
	asked, err := s.store.AskStreams(ctx, owner)
	if err != nil {
		return "", err
	}
	for _, one := range asked {
		if one.Device != nil && *one.Device == id {
			return one.Session, nil
		}
	}
	return "", ErrPCOff
}

// SendAsk counts a request of the PC pc and hands note on. pc is the PC's
// name to the count, whichever of its streams takes the request. The
// sixth of an hour is ErrAskLimit.
func (s *Service) SendAsk(ctx context.Context, owner grn.GRN, pc string, note AskNote) error {
	counted, err := s.store.CountAsk(ctx, owner, pc, AsksAnHour)
	if err != nil {
		return err
	}
	if !counted {
		return ErrAskLimit
	}
	return s.store.NotifyAsk(ctx, note)
}

// SendAnswer hands on a PC's answer, which only a request that waits for
// it takes.
func (s *Service) SendAnswer(ctx context.Context, note AskNote) error {
	switch note.Answer {
	case AnswerOpened, AnswerLocked, AnswerRefused:
		return s.store.NotifyAsk(ctx, note)
	}
	return ErrAskForm
}
