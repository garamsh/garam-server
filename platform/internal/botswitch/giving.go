package botswitch

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/garamsh/garam/lib/grn"
)

// Chosen is who alone may give a bot work: members, and the members of
// teams.
type Chosen struct {
	People []grn.GRN
	Teams  []grn.GRN
}

// Guardrail is the text of the one guardrail that says only chosen may
// chat with the bot, and so give it work (ADR-0475 decision 12). It is
// the same for the same people and teams, in whatever order they come.
func Guardrail(bot grn.GRN, chosen Chosen) string {
	var who []string
	for _, p := range ordered(chosen.People) {
		who = append(who, fmt.Sprintf("principal == Iam::User::%q", p))
	}
	for _, t := range ordered(chosen.Teams) {
		who = append(who, fmt.Sprintf("principal in Iam::Team::%q", t))
	}
	return fmt.Sprintf(
		"forbid (principal, action == Iam::Action::\"bot.chat\", resource == Iam::Bot::%q)\n  unless { %s };",
		bot.String(), strings.Join(who, " || "))
}

func ordered(of []grn.GRN) []string {
	out := make([]string, len(of))
	for i, g := range of {
		out[i] = g.String()
	}
	slices.Sort(out)
	return slices.Compact(out)
}

var chosenTerm = regexp.MustCompile(`principal (?:== Iam::User|in Iam::Team)::"([^"\\]*)"`)

// ReadGuardrail answers who text leaves out of the bot's guardrail, and
// false where text is not what Guardrail writes: somebody wrote it by
// hand, and it is not changed here.
func ReadGuardrail(bot grn.GRN, text string) (Chosen, bool) {
	var out Chosen
	for _, term := range chosenTerm.FindAllStringSubmatch(text, -1) {
		g, err := grn.Parse(term[1])
		if err != nil {
			return Chosen{}, false
		}
		if strings.HasPrefix(term[0], "principal in ") {
			out.Teams = append(out.Teams, g)
		} else {
			out.People = append(out.People, g)
		}
	}
	if len(out.People)+len(out.Teams) == 0 || Guardrail(bot, out) != text {
		return Chosen{}, false
	}
	return out, true
}
