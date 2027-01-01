package slackapp

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/garamsh/garam-server/platform/internal/orgchange"
	"github.com/garamsh/garam/lib/errorx"
)

// What came of an event, as it is counted.
const (
	CameToNothing    = "nothing"
	CameToEnd        = "ended"
	CameToUnlink     = "unlinked"
	CameToMemberCall = "member_call"
	CameToOtherCall  = "other_call"
	CameToDeletion   = "deletion"
)

// ErrNotForApp refuses what was signed and is not for this app.
var ErrNotForApp = errorx.New(errorx.KindUnauthenticated, "the event is not for this app")

// answerWithin bounds the database's part of an event. Past it the event is
// not taken, and Slack sends it again.
const answerWithin = time.Second

// delivery is what Slack posts: an event in its envelope, or its question
// whether the address is the app's.
type delivery struct {
	Type      string `json:"type"`
	Challenge string `json:"challenge"`
	AppID     string `json:"api_app_id"`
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
	Event         Event `json:"event"`
}

// Config is what a Service is made with.
type Config struct {
	App   App
	Store Store
	// Count counts an event by its type and what it came to; nil counts
	// nothing.
	Count func(eventType, cameTo string)
}

// Service takes what Slack tells the app.
type Service struct {
	app   App
	store Store
	count func(eventType, cameTo string)
}

// NewService makes a Service.
func NewService(cfg Config) *Service {
	s := &Service{app: cfg.App, store: cfg.Store, count: cfg.Count}
	if s.count == nil {
		s.count = func(string, string) {}
	}
	return s
}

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
	var d delivery
	if json.Unmarshal(body, &d) != nil {
		return "", ErrNotForApp
	}
	if d.Type == "url_verification" {
		return d.Challenge, nil
	}
	if d.AppID != s.app.ID {
		return "", ErrNotForApp
	}
	ctx, cancel := context.WithTimeout(orgchange.ByGaram(ctx), answerWithin)
	defer cancel()
	cameTo, err := s.take(ctx, d)
	if err != nil {
		return "", err
	}
	eventType := d.Event.Type
	if !slices.Contains(counted, eventType) {
		eventType = "other"
	}
	s.count(eventType, cameTo)
	return "", nil
}

// Ended ends the connection of w, which Slack said as it was asked something
// with the app's token that the app is not in any more. One made again since
// stands.
func (s *Service) Ended(ctx context.Context, w Workspace) error {
	_, err := s.store.End(orgchange.ByGaram(ctx), w.Team, "", func(now Workspace) bool {
		return now.InstalledAt.Equal(w.InstalledAt)
	})
	return err
}

func (s *Service) take(ctx context.Context, d delivery) (string, error) {
	if d.Type != "event_callback" || d.EventID == "" {
		return CameToNothing, nil
	}
	at := time.Unix(d.EventTime, 0)
	// An event of an earlier installation in the workspace says nothing of
	// this one.
	current := func(w Workspace) bool { return !at.Before(w.InstalledAt) }
	switch d.Event.Type {
	case "app_uninstalled":
		ended, err := s.store.End(ctx, d.TeamID, d.EventID, current)
		return cameToIf(ended, CameToEnd), err
	case "tokens_revoked":
		tokens := d.Event.Tokens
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
// event is for, which is not read from where the message came from. Nothing
// is kept of it: no channel is given to a bot yet.
func (s *Service) takeMessage(ctx context.Context, d delivery) (string, error) {
	e := d.Event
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
		sort, _ := sortMessage(e, Rows{Team: w.Team, BotUser: w.BotUser, Member: member})
		return map[Sort]string{Nothing: CameToNothing, MemberCall: CameToMemberCall,
			OtherCall: CameToOtherCall, Deletion: CameToDeletion}[sort], nil
	}
	return CameToNothing, nil
}

func cameToIf(did bool, what string) string {
	if did {
		return what
	}
	return CameToNothing
}
