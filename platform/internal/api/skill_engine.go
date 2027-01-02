package api

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/garamsh/garam/lib/grn"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/skill"
)

// checkSkillEngines refuses change where it names for a skill a declared
// bot the skill did not name, whose engine takes none (garam ADR-0526).
// held are the bots the skill names. A bot the caller may not read is
// left to the refusal of the target itself, which says nothing of it.
func (s *Server) checkSkillEngines(ctx context.Context, orgGRN grn.GRN, change *skill.TargetChange, held []string) error {
	if change == nil || s.apps == nil || s.apps.declarations == nil {
		return nil
	}
	for _, named := range change.Bots {
		if slices.Contains(held, named) || !change.Readable[named] {
			continue
		}
		support, err := s.declaredSkillSupport(ctx, orgGRN, named)
		if err != nil {
			return err
		}
		if support.State == bot.SkillsUnavailable {
			return skill.ErrEngineTakesNone
		}
	}
	return nil
}

// declaredSkillSupport answers whether named, a bot of orgGRN, takes
// skills. A bot the organization does not declare, one in a seat, is not
// one an engine is read of, and is answered as nothing.
func (s *Server) declaredSkillSupport(ctx context.Context, orgGRN grn.GRN, named string) (bot.SkillSupport, error) {
	var none bot.SkillSupport
	g, err := grn.Parse(named)
	if err != nil {
		return none, skill.ErrTarget
	}
	place, err := s.apps.declarations.PlaceOfDeclaredBot(ctx, orgGRN, g)
	if errors.Is(err, bot.ErrDeclarationNotFound) {
		return none, nil
	}
	if err != nil {
		return none, err
	}
	d, err := s.apps.declarations.GetDeclaration(ctx, place, g.Identifier)
	if err != nil {
		return none, err
	}
	report, err := s.instanceReport(ctx, place)
	if err != nil {
		return none, err
	}
	support, _ := bot.SkillSupportOf(json.RawMessage(d.Object.JSON()), report)
	return support, nil
}
