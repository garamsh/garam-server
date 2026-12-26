package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam/lib/grn"
)

var _ skill.Store = (*Store)(nil)

// SkillsPage implements skill.Store.
func (s *Store) SkillsPage(ctx context.Context, org grn.GRN) (string, error) {
	id, err := s.reads().SkillsPageID(ctx, org.String())
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return uuidString(id), pgxerr.Classify(err, "read the skills' page", nil, nil)
}

// CreateSkill implements skill.Store.
func (s *Store) CreateSkill(ctx context.Context, org grn.GRN, author, title string) (skill.Skill, error) {
	var made document.Node
	err := s.tx(ctx, org, "create skill", func(q *queries) error {
		under, err := skillsPage(ctx, q, org)
		if err != nil {
			return err
		}
		made, err = s.create(ctx, q, org, author, document.NodeDraft{Parent: uuidString(under), Title: title}, "", nil)
		return err
	})
	return skill.Skill{ID: made.ID, Name: made.Title}, err
}

// skillsPage answers the page the organization's skills are written
// under, made at the end of the top where there is none yet. Of two
// that make it at once, the second waits for the first and reads its
// page.
func skillsPage(ctx context.Context, q *queries, org grn.GRN) (pgtype.UUID, error) {
	id, err := q.SkillsPageID(ctx, org.String())
	if errors.Is(err, pgx.ErrNoRows) {
		if err := q.insertSkillsPage(ctx, org); err != nil {
			return pgtype.UUID{}, err
		}
		id, err = q.SkillsPageID(ctx, org.String())
	}
	return id, pgxerr.Classify(err, "read the skills' page", nil, nil)
}

func (q *queries) insertSkillsPage(ctx context.Context, org grn.GRN) error {
	last, err := q.LastTopPosition(ctx, org.String())
	if err != nil {
		return pgxerr.Classify(err, "read the top pages", nil, nil)
	}
	id := newID()
	c, err := q.sealNode(ctx, org, id, document.Node{Title: document.SkillsTitle}, false)
	if err != nil {
		return err
	}
	return pgxerr.Classify(q.InsertSkillsPage(ctx, db.InsertSkillsPageParams{
		ID: id, OrgGrn: org.String(), Position: document.PositionBetween(last, ""), Size: c.size(),
		KeyVersion: c.version, TitleSealed: c.title, BodySealed: c.body, PropertiesSealed: c.properties, SheetSealed: c.sheet, LinksSealed: c.links,
	}), "make the skills' page", nil, nil)
}
