package slackapp

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// What came of an event, as it is counted.
const (
	CameToNothing    = "nothing"
	CameToEnd        = "ended"
	CameToUnlink     = "unlinked"
	CameToMemberCall = "member_call"
	CameToOtherCall  = "other_call"
	CameToDeletion   = "deletion"
	// CameToWords is an answer in a thread that calls nobody.
	CameToWords = "words"
)

// ErrNotForApp refuses what was signed and is not for this app.
var ErrNotForApp = errorx.New(errorx.KindUnauthenticated, "the event is not for this app")

// answerWithin bounds the database's part of an event, and of an end Slack
// said otherwise. Past it an event is not taken, and Slack sends it again.
const answerWithin = time.Second

// heading is what every body Slack posts says of itself: what it is, and
// which app it is for.
type heading struct {
	Type      string `json:"type"`
	Challenge string `json:"challenge"`
	AppID     string `json:"api_app_id"`
}

// delivery is an event in its envelope.
type delivery struct {
	TeamID    string `json:"team_id"`
	EventID   string `json:"event_id"`
	EventTime int64  `json:"event_time"`
	// Authorizations is an installation the event is for.
	Authorizations []struct {
		TeamID string `json:"team_id"`
		// Enterprise is set of an installation over a whole Enterprise
		// organization, which no connection is of.
		Enterprise bool `json:"is_enterprise_install"`
	} `json:"authorizations"`
	SharedOutside *bool `json:"is_ext_shared_channel"`
	// Event is read once its type is one garam knows: Slack gives a field of
	// one name another form in another type.
	Event json.RawMessage `json:"event"`
}

// Config is what a Service is made with.
type Config struct {
	App   App
	Store Store
	Words WordStore
	// Count counts an event by its type and what it came to; nil counts
	// nothing.
	Count func(eventType, cameTo string)
}

// Service takes what Slack tells the app.
type Service struct {
	app   App
	store Store
	words WordStore
	count func(eventType, cameTo string)
}

// NewService makes a Service.
func NewService(cfg Config) *Service {
	s := &Service{app: cfg.App, store: cfg.Store, words: cfg.Words, count: cfg.Count}
	if s.count == nil {
		s.count = func(string, string) {}
	}
	return s
}

// Headed reports whether a request may be one of Slack's by what is known
// before its body is read, as the package's Headed.
func (s *Service) Headed(at, signature string, now time.Time) bool { return Headed(at, signature, now) }

// Signed reports whether Slack signed body for the app, as App.Signed.
func (s *Service) Signed(at, signature string, body []byte, now time.Time) bool {
	return s.app.Signed(at, signature, body, now)
}

// counted are the types the app is registered for (ADR-0478 decision 16).
var counted = []string{"app_mention", "message", "app_uninstalled", "tokens_revoked"}

// Take takes a body Slack signed. What the event changes is committed as it
// returns, and an event garam has no use for changes nothing and is no
// error. It answers the challenge of Slack's question whether the address is
// the app's, which names no app, and ErrNotForApp for anything else that
// does not name this one.
func (s *Service) Take(ctx context.Context, body []byte) (challenge string, err error) {
	var h heading
	if json.Unmarshal(body, &h) != nil {
		return "", ErrNotForApp
	}
	if h.Type == "url_verification" {
		return h.Challenge, nil
	}
	if h.AppID != s.app.ID {
		return "", ErrNotForApp
	}
	ctx, cancel := context.WithTimeout(orgchange.ByGaram(ctx), answerWithin)
	defer cancel()
	eventType, cameTo := "other", CameToNothing
	var d delivery
	var of struct {
		Type string `json:"type"`
	}
	if h.Type == "event_callback" && json.Unmarshal(body, &d) == nil && d.EventID != "" &&
		json.Unmarshal(d.Event, &of) == nil && slices.Contains(counted, of.Type) {
		eventType = of.Type
		if cameTo, err = s.take(ctx, eventType, d); err != nil {
			return "", err
		}
	}
	s.count(eventType, cameTo)
	return "", nil
}

// Ended ends the connection of w, which Slack said as it was asked something
// with the app's token that the app is not in any more. One made again since
// stands.
func (s *Service) Ended(ctx context.Context, w Workspace) error { return EndBy(s.store)(ctx, w) }

// EndBy is Ended over store.
func EndBy(store Store) func(ctx context.Context, w Workspace) error {
	return func(ctx context.Context, w Workspace) error {
		ctx, cancel := context.WithTimeout(ctx, answerWithin)
		defer cancel()
		_, err := store.End(orgchange.ByGaram(ctx), w.Team, "", func(now Workspace) bool {
			return now.InstalledAt.Equal(w.InstalledAt)
		})
		return err
	}
}

// take takes an event of a type garam knows. One whose fields have another
// form than garam knows comes to nothing.
func (s *Service) take(ctx context.Context, eventType string, d delivery) (string, error) {
	at := time.Unix(d.EventTime, 0)
	// An event of an earlier installation in the workspace says nothing of
	// this one.
	current := func(w Workspace) bool { return !at.Before(w.InstalledAt) }
	switch eventType {
	case "app_uninstalled":
		ended, err := s.store.End(ctx, d.TeamID, d.EventID, current)
		return cameToIf(ended, CameToEnd), err
	case "tokens_revoked":
		var event struct {
			// Tokens is whose were revoked: people's, and the app's own users'.
			Tokens struct {
				People []string `json:"oauth"`
				Bots   []string `json:"bot"`
			} `json:"tokens"`
		}
		if json.Unmarshal(d.Event, &event) != nil {
			return CameToNothing, nil
		}
		tokens := event.Tokens
		ended, err := s.store.End(ctx, d.TeamID, d.EventID, func(w Workspace) bool {
			return current(w) && slices.Contains(tokens.Bots, w.BotUser)
		})
		if err != nil || ended || len(tokens.People) == 0 {
			return cameToIf(ended, CameToEnd), err
		}
		unlinked, err := s.store.EndLinks(ctx, d.TeamID, d.EventID, tokens.People, at)
		return cameToIf(unlinked, CameToUnlink), err
	case "app_mention", "message":
		return s.takeMessage(ctx, d)
	}
	return CameToNothing, nil
}

// takeMessage sorts a message for the connection of the installation the
// event is for, which is not read from where the message came from, and
// keeps or deletes what that says.
func (s *Service) takeMessage(ctx context.Context, d delivery) (string, error) {
	var e Event
	if json.Unmarshal(d.Event, &e) != nil {
		return CameToNothing, nil
	}
	e.SharedOutside = d.SharedOutside
	for _, a := range d.Authorizations {
		if a.TeamID == "" || a.Enterprise {
			continue
		}
		w, member, err := s.store.Writer(ctx, a.TeamID, e.User)
		if errors.Is(err, ErrNotConnected) {
			continue
		}
		if err != nil {
			return "", err
		}
		sort, gone := sortMessage(e, Rows{Team: w.Team, BotUser: w.BotUser, Member: member})
		return s.keep(ctx, d.EventID, e, w, member, sort, gone)
	}
	return CameToNothing, nil
}

// keep does with e what it was sorted as, and answers what it came to.
func (s *Service) keep(ctx context.Context, eventID string, e Event, w Workspace, member grn.GRN, sort Sort, gone string) (string, error) {
	switch sort {
	case Deletion:
		return CameToDeletion, s.words.Gone(ctx, w, e.Channel, gone)
	case MemberCall, MemberWords:
		h, ok := heard(e, w, member)
		if !ok {
			return CameToNothing, nil
		}
		cameTo, several := CameToWords, false
		if sort == MemberCall {
			cameTo = CameToMemberCall
			h.Callee = func(bots []ChannelBot, was grn.GRN) (grn.GRN, bool) {
				found := callee(e.Text, w.BotUser, bots, was)
				several = len(found.Fits) > 0
				return found.Bot, !found.Bot.IsZero()
			}
		}
		came, err := s.words.Hear(ctx, h)
		if err != nil {
			return "", err
		}
		switch came {
		case HeardNoBot:
			return cameTo, s.tell(ctx, w, e, NoticeNone)
		case HeardNobody:
			if several {
				return cameTo, s.tell(ctx, w, e, NoticeTwo)
			}
			return cameTo, s.tell(ctx, w, e, NoticeName)
		case HeardNothing, HeardKept:
		}
		return cameTo, nil
	case OtherCall:
		// The same message comes once as a mention and once as the
		// channel's, and is counted as the latter.
		if e.Type != "message" {
			return CameToOtherCall, nil
		}
		if err := s.words.PassBy(ctx, w, eventID, e.Channel, e.thread()); err != nil {
			return "", err
		}
		// Where another company may read, and to who is of another, nothing
		// is said.
		if e.SharedOutside == nil || *e.SharedOutside || e.Team != w.Team {
			return CameToOtherCall, nil
		}
		return CameToOtherCall, s.tell(ctx, w, e, NoticeLink)
	case OtherWords:
		return CameToWords, s.words.PassBy(ctx, w, eventID, e.Channel, e.thread())
	case Nothing:
	}
	return CameToNothing, nil
}

// tell has who wrote e be told says alone, in the thread they wrote it in.
func (s *Service) tell(ctx context.Context, w Workspace, e Event, says NoticeSays) error {
	return s.words.Tell(ctx, Notice{Workspace: w, Channel: e.Channel, User: e.User, Thread: e.ThreadTS, Says: says})
}

func cameToIf(did bool, what string) string {
	if did {
		return what
	}
	return CameToNothing
}
