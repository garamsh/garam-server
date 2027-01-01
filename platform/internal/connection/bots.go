package connection

import (
	"context"
	"slices"

	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Value is whether a bot's calls of a connection go at once or wait for
// a press (garam ADR-0483 decision 2). The zero Value is a bot that was
// not given the connection.
type Value string

// The values a person chooses between.
const (
	ValueAllow Value = "allow"
	ValueAsk   Value = "ask"
)

var (
	// ErrNotOnList is a giving of a connection whose list has not the
	// bot.
	ErrNotOnList = errorx.NewWithCode(errorx.KindFailedPrecondition, "connection.not_allowed",
		"the connection's list does not have this bot", nil)
	// ErrNoValue is `ask` for a connection garam does not call itself.
	ErrNoValue = errorx.NewWithCode(errorx.KindFailedPrecondition, "connection.no_value",
		"the bot uses this connection from its shell, which cannot be asked", nil)
	// ErrSameService is a second way to one service.
	ErrSameService = errorx.NewWithCode(errorx.KindFailedPrecondition, "connection.same_service",
		"the bot already has this service by another connection", nil)
)

// BotConnection is a connection whose list has a bot, and what the bot
// was given of it.
type BotConnection struct {
	Name     string
	Provider string
	Status   Status
	Account  string
	// Called is set where garam calls the service itself.
	Called bool
	Value  Value
}

// GivenBot is a bot a connection was given to.
type GivenBot struct {
	Bot   grn.GRN
	Value Value
}

// Giving is one person's setting of a bot's connection.
type Giving struct {
	Org   grn.GRN
	Name  string
	Bot   grn.GRN
	Value Value
	By    grn.GRN
	// SameServiceAs are the providers that are the service of the
	// connection's by another way.
	SameServiceAs []string
}

// Answerer is who a bot's asks go to.
type Answerer struct {
	// Person is zero where nobody answers.
	Person grn.GRN
	Name   string
	// Settable is set where somebody else can be named, which the bot
	// of an active registration does not allow.
	Settable bool
}

// ErrAnswerer is a naming of who cannot answer for the bot.
var ErrAnswerer = errorx.NewWithCode(errorx.KindInvalidArgument, "bot.answerer",
	"name an active member; a registered bot's owner answers for it", nil)

// Answerer answers who the bot's asks go to.
func (s *Service) Answerer(ctx context.Context, org, bot grn.GRN) (Answerer, error) {
	if err := s.held(ctx, org, bot); err != nil {
		return Answerer{}, err
	}
	return s.store.Answerer(ctx, org, bot)
}

// NameAnswerer names who answers for the bot.
func (s *Service) NameAnswerer(ctx context.Context, org, bot, person grn.GRN) (Answerer, error) {
	if err := s.held(ctx, org, bot); err != nil {
		return Answerer{}, err
	}
	return s.store.NameAnswerer(ctx, org, bot, person)
}

// BotConnections answers the connections whose list has bot, by name:
// ErrNotFound where the organization holds no such bot.
func (s *Service) BotConnections(ctx context.Context, org, bot grn.GRN) ([]BotConnection, error) {
	if err := s.held(ctx, org, bot); err != nil {
		return nil, err
	}
	return s.store.BotConnections(ctx, org, bot)
}

// SetBotConnection gives bot the connection with value, or sets the
// value of one it has.
func (s *Service) SetBotConnection(ctx context.Context, org grn.GRN, name string, bot grn.GRN, value Value, by grn.GRN) (BotConnection, error) {
	if err := s.held(ctx, org, bot); err != nil {
		return BotConnection{}, err
	}
	r, _, err := s.store.Get(ctx, org, name)
	if err != nil {
		return BotConnection{}, err
	}
	if value == ValueAsk && !r.Called {
		return BotConnection{}, ErrNoValue
	}
	return s.store.Give(ctx, Giving{Org: org, Name: name, Bot: bot, Value: value, By: by,
		SameServiceAs: s.sameServiceAs(r.Provider)})
}

// RemoveBotConnection takes the connection from bot. One the bot does
// not have is no error.
func (s *Service) RemoveBotConnection(ctx context.Context, org grn.GRN, name string, bot grn.GRN) error {
	if err := s.held(ctx, org, bot); err != nil {
		return err
	}
	if _, _, err := s.store.Get(ctx, org, name); err != nil {
		return err
	}
	return s.store.TakeFrom(ctx, org, name, bot)
}

// GivenBots answers, by connection, the bots given each.
func (s *Service) GivenBots(ctx context.Context, org grn.GRN) (map[string][]GivenBot, error) {
	return s.store.GivenBots(ctx, org)
}

// SameService reports whether the bot's connections hold another way to
// the service of the one named.
func (s *Service) SameService(of BotConnection, had []BotConnection) bool {
	same := s.sameServiceAs(of.Provider)
	return slices.ContainsFunc(had, func(c BotConnection) bool {
		return c.Name != of.Name && c.Value != "" && slices.Contains(same, c.Provider)
	})
}

// sameServiceAs reads the entries naming each other, which the providers
// file holds to name each other both ways.
func (s *Service) sameServiceAs(provider string) []string {
	return s.providers[provider].SameServiceAs
}

func (s *Service) held(ctx context.Context, org, bot grn.GRN) error {
	held, err := s.store.Holds(ctx, org, bot)
	if err != nil {
		return err
	}
	if !held {
		return ErrNoBot
	}
	return nil
}
