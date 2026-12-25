package skill

import (
	"context"

	"github.com/garamsh/garam/lib/grn"
)

// Store keeps organizations' skills.
type Store interface {
	// SkillsPage answers the ID of the page org's skills are written
	// under, and "" where no skill has made it yet.
	SkillsPage(ctx context.Context, org grn.GRN) (string, error)
	// CreateSkill makes the page of a new skill of org, titled title,
	// under the skills' page, which it makes where there is none. The
	// skill is applied to no bot.
	CreateSkill(ctx context.Context, org grn.GRN, author, title string) (Skill, error)
}
