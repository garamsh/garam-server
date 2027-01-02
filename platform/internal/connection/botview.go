package connection

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/grn"
)

// BotTool is a tool of a connection as a bot is listed it.
type BotTool struct {
	Connection string
	// Name is the name a model calls it by: `<connection>__<tool>`.
	Name string
	Tool Tool
	// PersonOnly is a tool of a connection used only in work a person
	// asked for.
	PersonOnly bool
}

// Tools answers the tools of the connections the bot was given and can
// use now (ADR-0477 decision 6), by name, cut as a model's list is over
// the whole of it. A connection whose list cannot be read adds none.
func (c *Calls) Tools(ctx context.Context, org, bot grn.GRN, run uuid.UUID) ([]BotTool, error) {
	at, err := c.store.Run(ctx, org, bot, run, false)
	if err != nil {
		return nil, err
	}
	if c.conns == nil {
		return nil, nil
	}
	off, err := c.conns.switchedOff(ctx, org, bot)
	if err != nil {
		return nil, err
	}
	if off {
		return nil, ErrBotOff
	}
	had, err := c.conns.store.BotConnections(ctx, org, bot)
	if err != nil {
		return nil, err
	}
	var all []BotTool
	var targets []string
	for _, given := range had {
		if given.Value == "" || !given.Called || given.Status != StatusConnected {
			continue
		}
		personOnly := c.conns.providers[given.Provider].PersonOnly
		if personOnly && !at.ForPerson {
			continue
		}
		tools, err := c.conns.Tools(ctx, org, given.Name)
		if err != nil {
			c.conns.logger.WarnContext(ctx, "a bot is listed no tools of a connection", "org", org.String(),
				"connection", given.Name, "reason", reasonOf(err))
			continue
		}
		for _, t := range tools {
			name := given.Name + "__" + t.Name
			all = append(all, BotTool{Connection: given.Name, Name: name, Tool: t, PersonOnly: personOnly})
			targets = append(targets, given.Name, name)
		}
	}
	if len(all) == 0 {
		return nil, nil
	}
	owner, err := c.store.Owner(ctx, org, bot)
	if err != nil {
		return nil, err
	}
	// A list is no attempt to use a tool, so no refusal is recorded.
	allowed, err := c.rules.Each(policydecision.AsProbe(ctx), bot, owner, targets)
	if err != nil {
		return nil, err
	}
	kept := make([]BotTool, 0, len(all))
	for i, t := range all {
		// Either forbid refuses: the connection's name or the tool's.
		if allowed[2*i] && allowed[2*i+1] {
			kept = append(kept, t)
		}
	}
	return cutBotTools(kept), nil
}

// Blocked answers which of the connections named a rule of the
// organization's keeps the bot from: those whose every call is refused
// as ErrBlocked, asked as a call asks it.
func (c *Calls) Blocked(ctx context.Context, org, bot grn.GRN, names []string) (map[string]bool, error) {
	if len(names) == 0 {
		return nil, nil
	}
	owner, err := c.store.Owner(ctx, org, bot)
	if err != nil {
		return nil, err
	}
	allowed, err := c.rules.Each(ctx, bot, owner, names)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for i, name := range names {
		out[name] = !allowed[i]
	}
	return out, nil
}

// cutBotTools cuts the list of several connections as cutTools cuts one,
// leaving out a joined name a model does not take.
func cutBotTools(tools []BotTool) []BotTool {
	out := []BotTool{}
	size := 0
	for _, t := range tools {
		if len(out) == maxTools {
			break
		}
		if !toolNamePattern.MatchString(t.Name) {
			continue
		}
		n := len(t.Name) + len(t.Tool.Description) + len(t.Tool.InputSchema)
		if size+n > maxToolsBytes {
			break
		}
		size += n
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b BotTool) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// Shown is a call as it is told to the bot that made it: who it waits
// for and who answered, and no press.
func (c *Calls) Shown(ctx context.Context, call Call) (Shown, error) {
	if c.conns == nil {
		return Shown{}, ErrNotConfigured
	}
	out := Shown{Call: forBot(call), Service: call.Provider}
	if p, ok := c.conns.providers[call.Provider]; ok {
		out.Service = p.DisplayName
	}
	if call.State == CallWaiting {
		who, err := c.conns.store.Answerer(ctx, call.Org, call.Bot)
		if err != nil {
			return Shown{}, err
		}
		out.WaitsFor, out.WaitsName = who.Person, who.Name
	}
	if !call.AnsweredBy.IsZero() {
		name, err := c.store.Name(ctx, call.Org, call.AnsweredBy)
		if err != nil {
			return Shown{}, err
		}
		out.AnsweredName = name
	}
	return out, nil
}
