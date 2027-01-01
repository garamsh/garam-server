package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/botswitch"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

var (
	errWorkChanged = errorx.NewWithCode(errorx.KindFailedPrecondition, "bot.work_changed",
		"who may give this bot work changed: read it again", nil)
	errWorkByHand = errorx.NewWithCode(errorx.KindFailedPrecondition, "bot.work_by_hand",
		"a rule written by hand decides this: change it where policies are", nil)
	errGivers = errorx.New(errorx.KindInvalidArgument,
		"giving is everyone, or chosen with members or teams of the organization, at most 100 of each")
)

// listed is a list a request may leave out.
func listed(l *[]string) []string {
	if l == nil {
		return nil
	}
	return *l
}

// mostChosen is the most members, and the most teams, a choice names.
const mostChosen = 100

// givers is who may give one bot work, as the policies say it.
type givers struct {
	who    apigen.BotWorkGiversWho
	chosen botswitch.Chosen
	// others are the IDs of the other policies that bear on it, and
	// mine among them where it was written by hand.
	others []string
	// mine is the guardrail kept for the bot, nil where there is none.
	mine *policyrelay.Policy
}

// revision changes with what is answered of g.
func (g givers) revision() string {
	said, _ := json.Marshal([]any{g.who, g.chosen.People, g.chosen.Teams, g.others})
	sum := sha256.Sum256(said)
	return hex.EncodeToString(sum[:16])
}

// readGivers reads who may chat with the bot from the policies, as c.
func (s *Server) readGivers(ctx context.Context, c *caller, bot grn.GRN) (givers, error) {
	kept, err := s.switches.Guardrail(ctx, c.org, bot)
	if err != nil {
		return givers{}, err
	}
	found, err := s.policyRelay.ListWithBodies(ctx, c.user.GRN, c.org)
	if err != nil {
		return givers{}, err
	}
	out := givers{who: apigen.BotWorkGiversEveryone, others: []string{}}
	for _, p := range found {
		switch {
		case p.Kind != policyrelay.KindGuardrail:
		case kept == grn.New(c.org.Identifier, "policy", p.ID).String():
			out.mine = &p
		case bearsOnChat(p, c.org, bot):
			out.others = append(out.others, p.ID)
		}
	}
	if out.mine != nil {
		var chosen botswitch.Chosen
		ours := false
		if out.mine.Body != nil {
			chosen, ours = botswitch.ReadGuardrail(bot, out.mine.Body.Text)
		}
		switch {
		case !ours:
			out.who = apigen.BotWorkGiversWritten
			out.others = append(out.others, out.mine.ID)
		case out.mine.Status == policyrelay.StatusActive:
			out.who, out.chosen = apigen.BotWorkGiversChosen, chosen
		}
	}
	if out.who == apigen.BotWorkGiversEveryone && len(out.others) > 0 {
		out.who = apigen.BotWorkGiversWritten
	}
	slices.Sort(out.others)
	return out, nil
}

// bearsOnChat reports whether a guardrail somebody wrote may refuse a
// person a chat with the bot. One written as code that cannot be read
// as choices bears wherever it does not name other actions alone.
func bearsOnChat(p policyrelay.Policy, orgGRN, bot grn.GRN) bool {
	if p.Status != policyrelay.StatusActive || p.ManagedBy != "" {
		return false
	}
	if p.Resource != "" && p.Resource != bot.String() {
		return false
	}
	said := p.Choices
	if said == nil {
		text := ""
		if p.Body != nil {
			text = p.Body.Text
		}
		return !strings.Contains(text, `Iam::Action::"`) || strings.Contains(text, `"bot.chat"`) ||
			strings.Contains(text, `Iam::Action::"role-`)
	}
	if len(said.Actions) > 0 && !slices.Contains(said.Actions, org.ActionBotChat) {
		return false
	}
	// A person alone chats: a rule on bots only is none here.
	onBot := func(t policyrelay.Target) bool {
		return t.Kind == "Iam::Bot" && t.Within == nil || t.Entity != nil && t.Entity.Type == "Iam::Bot"
	}
	if len(said.Who) > 0 && !slices.ContainsFunc(said.Who, func(t policyrelay.Target) bool { return !onBot(t) }) {
		return false
	}
	return len(said.Where) == 0 || slices.ContainsFunc(said.Where, func(t policyrelay.Target) bool {
		switch {
		case t.Entity != nil:
			return t.Entity.Type == "Iam::Bot" && t.Entity.ID == bot.String()
		case t.Kind != "":
			return t.Kind == "Iam::Bot"
		}
		// Whether the bot is in a team or a project is not asked here.
		return t.Within != nil && (t.Within.Type != "Iam::Org" || t.Within.ID == orgGRN.String())
	})
}

// giversAnswered is who may give the bot work, nil for who may not read
// the policies it is read from.
func (s *Server) giversAnswered(probe *http.Request, c *caller, bot grn.GRN) (*apigen.BotWorkGivers, error) {
	if s.policyRelay == nil {
		return nil, nil
	}
	may, err := s.allows(probe, c, c.org, org.ActionPolicyRead)
	if err != nil || !may {
		return nil, err
	}
	g, err := s.readGivers(probe.Context(), c, bot)
	if err != nil {
		return nil, err
	}
	out := &apigen.BotWorkGivers{Who: g.who, Revision: g.revision()}
	if len(g.others) > 0 {
		out.Policies = &g.others
	}
	if len(g.chosen.People) > 0 {
		users, err := s.users.ListByGRNs(probe.Context(), g.chosen.People)
		if err != nil {
			return nil, err
		}
		named := make(map[grn.GRN]*user.User, len(users))
		for _, u := range users {
			named[u.GRN] = u
		}
		people := make([]apigen.TaskPerson, len(g.chosen.People))
		for i, p := range g.chosen.People {
			people[i] = apigen.TaskPerson{Id: p.String()}
			if u := named[p]; u != nil {
				people[i].Name = u.Nickname
			}
		}
		out.People = &people
	}
	if len(g.chosen.Teams) > 0 {
		teams := make([]apigen.ContactName, len(g.chosen.Teams))
		for i, t := range g.chosen.Teams {
			teams[i] = apigen.ContactName{Id: t.String()}
			team, err := s.orgs.GetGroup(probe.Context(), t)
			switch {
			case errorx.IsKind(err, errorx.KindNotFound):
			case err != nil:
				return nil, err
			default:
				teams[i].Name = given(team.Name)
			}
		}
		out.Teams = &teams
	}
	return out, nil
}

// givingChange is a person's choice of who may give a bot work.
type givingChange struct {
	who, revision string
	people, teams []string
}

// chooseGivers writes the choice as the caller: the one guardrail of the
// bot, or none. The policy service decides whether they may, as of any
// policy of theirs.
func (s *Server) chooseGivers(r *http.Request, c *caller, bot grn.GRN, change givingChange) error {
	if s.policyRelay == nil {
		return errorx.New(errorx.KindUnavailable, "policy service is not configured")
	}
	return s.switches.Choosing(r.Context(), bot, func() error {
		now, err := s.readGivers(r.Context(), c, bot)
		switch {
		case err != nil:
			return err
		case now.revision() != change.revision:
			return errWorkChanged
		case now.who == apigen.BotWorkGiversWritten:
			return errWorkByHand
		}
		switch change.who {
		case string(apigen.BotWorkGiveEveryone):
			if len(change.people)+len(change.teams) > 0 {
				return errGivers
			}
			return s.giveEveryone(r.Context(), c, bot, now)
		case string(apigen.BotWorkGiveChosen):
			chosen, err := s.chosenOf(r.Context(), c.org, change, now.chosen)
			if err != nil {
				return err
			}
			return s.giveChosen(r.Context(), c, bot, now, chosen)
		}
		return errGivers
	})
}

// chosenOf reads the choice: members and teams of the organization, or
// ones already chosen, who may have left since.
func (s *Server) chosenOf(
	ctx context.Context, orgGRN grn.GRN, change givingChange, already botswitch.Chosen,
) (botswitch.Chosen, error) {
	if len(change.people)+len(change.teams) == 0 || len(change.people) > mostChosen || len(change.teams) > mostChosen {
		return botswitch.Chosen{}, errGivers
	}
	var out botswitch.Chosen
	for _, name := range change.people {
		g, err := grn.Parse(name)
		if err != nil || g.ServiceType != user.ServiceType {
			return botswitch.Chosen{}, errGivers
		}
		if !slices.Contains(already.People, g) {
			_, err := s.orgs.GetMember(ctx, orgGRN, g)
			if errorx.IsKind(err, errorx.KindNotFound) {
				return botswitch.Chosen{}, errGivers
			}
			if err != nil {
				return botswitch.Chosen{}, err
			}
		}
		out.People = append(out.People, g)
	}
	for _, name := range change.teams {
		g, err := grn.Parse(name)
		if err != nil || g.ServiceType != org.ServiceTypeGroup || g.Organization != orgGRN.Identifier {
			return botswitch.Chosen{}, errGivers
		}
		if !slices.Contains(already.Teams, g) {
			_, err := s.orgs.GetGroup(ctx, g)
			if errorx.IsKind(err, errorx.KindNotFound) {
				return botswitch.Chosen{}, errGivers
			}
			if err != nil {
				return botswitch.Chosen{}, err
			}
		}
		out.Teams = append(out.Teams, g)
	}
	return out, nil
}

// giveChosen writes the guardrail of chosen. Its GRN is kept before it
// is made, so that none stands that this screen does not know as its
// own.
func (s *Server) giveChosen(ctx context.Context, c *caller, bot grn.GRN, now givers, chosen botswitch.Chosen) error {
	body := policyrelay.Body{Kind: policyrelay.KindGuardrail, Text: botswitch.Guardrail(bot, chosen)}
	write := policyrelay.Write{Writer: c.user.GRN, Org: c.org}
	if now.mine == nil {
		var err error
		if write.ID, err = policyrelay.NewID(); err != nil {
			return err
		}
		kept := grn.New(c.org.Identifier, "policy", write.ID).String()
		if err := s.switches.KeepGuardrail(ctx, c.org, bot, kept); err != nil {
			return err
		}
		if err := s.policyRelay.Create(ctx, write, guardrailName(bot), body); err != nil {
			return err
		}
		return s.policyRelay.Activate(ctx, write)
	}
	write.ID = now.mine.ID
	if now.mine.Body.Text != body.Text {
		// A further version decides nothing until it is the default.
		version, err := s.policyRelay.AppendVersion(ctx, write, body)
		if err != nil {
			return err
		}
		if err := s.policyRelay.RollBack(ctx, write, version); err != nil {
			return err
		}
	}
	if now.mine.Status == policyrelay.StatusActive {
		return nil
	}
	return s.policyRelay.Activate(ctx, write)
}

// giveEveryone takes the bot's guardrail away.
func (s *Server) giveEveryone(ctx context.Context, c *caller, bot grn.GRN, now givers) error {
	if now.mine == nil {
		return nil
	}
	write := policyrelay.Write{Writer: c.user.GRN, Org: c.org, ID: now.mine.ID}
	if err := s.policyRelay.Delete(ctx, write); err != nil {
		return err
	}
	return s.switches.KeepGuardrail(ctx, c.org, bot, "")
}

// guardrailName is what the guardrail is called where policies are
// listed.
func guardrailName(bot grn.GRN) string {
	name := []rune("Who may give work to " + bot.Identifier)
	return string(name[:min(len(name), policyrelay.NameMax)])
}
