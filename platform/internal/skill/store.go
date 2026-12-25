package skill

import (
	"context"

	"github.com/garamsh/garam/lib/grn"
)

// Store keeps organizations' skills.
type Store interface {
	// CreateSkill makes the page of a new skill of org, titled title,
	// under the skills' page, which it makes where there is none. The
	// skill is applied to no bot.
	CreateSkill(ctx context.Context, org grn.GRN, author, title string) (Skill, error)
}
