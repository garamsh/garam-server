package skill

import (
	"context"

	"github.com/garamsh/garam/lib/grn"
)

// Store keeps organizations' skills. It asks nothing of who calls:
// what a caller may read and do is the route's to decide.
type Store interface {
	// SkillsPage answers the ID of the page org's skills are written
	// under, and "" where no skill has made it yet.
	SkillsPage(ctx context.Context, org grn.GRN) (string, error)
	// CreateSkill makes the page of a new skill of org, titled title,
	// under the skills' page, which it makes where there is none. The
	// skill is applied to no bot.
	CreateSkill(ctx context.Context, org grn.GRN, author, title string) (Skill, error)

	// AddPublicSkill makes the page of a public skill and applies it as
	// the first version, switched on, in one step: ErrExists where org
	// has the public skill already.
	AddPublicSkill(ctx context.Context, org grn.GRN, a Addition) (string, error)

	// SkillRefs answers every skill of org, the page made first first: the
	// pages under the skills' page and whatever was applied.
	SkillRefs(ctx context.Context, org grn.GRN) ([]Ref, error)
	// ReadSkills answers what is held of the skills named ids, in their
	// order, leaving out an ID that is no skill of org.
	ReadSkills(ctx context.Context, org grn.GRN, ids ...string) ([]Entry, error)
	// SkillVersions answers the versions applied of a skill, without their
	// text, the newest first.
	SkillVersions(ctx context.Context, org grn.GRN, id string) ([]Version, error)
	// SkillVersion answers one applied version, ErrUnknown where the skill
	// has no such version.
	SkillVersion(ctx context.Context, org grn.GRN, id string, number int) (Version, error)

	// ApplySkill copies the page as it is into a new version and puts it in
	// use.
	ApplySkill(ctx context.Context, org grn.GRN, a Application) error
	// ChangeSkill switches a skill, chooses who gets it or takes up an
	// earlier version.
	ChangeSkill(ctx context.Context, org grn.GRN, c Change) error
	// DeleteSkill removes a skill whose page is deleted for good.
	DeleteSkill(ctx context.Context, org grn.GRN, id string) error

	// Offers answers the skills of org that are on and go to bot, with
	// the version the bot is given of each. It is the one rule of what a
	// bot is given.
	Offers(ctx context.Context, org, bot grn.GRN) ([]Offer, error)
	// AcceptSkills records what owner accepts for their bot in its seat:
	// all of accepted, each the version in use of a skill that goes to
	// the bot, or ErrChanged and nothing.
	AcceptSkills(ctx context.Context, org, bot, owner grn.GRN, accepted []Accepted) error
}
