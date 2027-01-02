package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/orgchange"
	orgfencepg "github.com/garamsh/garam-server/platform/internal/orgfence/postgres"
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

// managing is tx for a change of what the organization's bots are given,
// which holds the organization before any row (ADR-0473 decision 7).
func (s *Store) managing(ctx context.Context, org grn.GRN, what string, fn func(q *queries) error) error {
	hold := orgfencepg.Holding(org)
	return s.plain(ctx, what, func(q *queries) error {
		if err := hold(ctx, q.t); err != nil {
			return err
		}
		if _, err := memoryPage(ctx, q, org); err != nil {
			return err
		}
		return fn(q)
	})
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
		if err != nil || !orgchange.Requested(ctx) {
			return err
		}
		return pgxerr.Classify(q.InsertSkillCreated(ctx, mustID(made.ID)), "record the skill made", nil, nil)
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

// AddPublicSkill implements skill.Store.
func (s *Store) AddPublicSkill(ctx context.Context, org grn.GRN, a skill.Addition) (string, error) {
	var id string
	err := s.managing(ctx, org, "add public skill", func(q *queries) error {
		if _, err := q.LockSkillsOf(ctx, org.String()); err != nil {
			return pgxerr.Classify(err, "lock the organization", nil, nil)
		}
		has, err := q.HasPublicSkill(ctx, db.HasPublicSkillParams{OrgGrn: org.String(), SourceSkill: a.Source.Skill})
		if err != nil {
			return pgxerr.Classify(err, "read the organization's public skills", nil, nil)
		}
		if has {
			return skill.ErrExists
		}
		if err := roomToSwitchOn(ctx, q, org); err != nil {
			return err
		}
		if err := holdSkillBots(ctx, q, org, &a.Target); err != nil {
			return err
		}
		target, err := retarget(ctx, q, org, skill.Target{}, a.Target)
		if err != nil {
			return err
		}
		under, err := skillsPage(ctx, q, org)
		if err != nil {
			return err
		}
		// The page and the version both say the list's text, never one
		// read back off the page.
		node, err := s.create(ctx, q, org, a.By, document.NodeDraft{Parent: uuidString(under), Title: a.Name, Body: &a.Body}, "", nil)
		if err != nil {
			return err
		}
		id = node.ID
		put := db.PutSkillParams{
			PageID: mustID(node.ID), OrgGrn: org.String(), SwitchedOn: true, Version: 1,
			ToAll: target.All, Teams: target.Teams, Bots: target.Bots, ChangedBy: a.By,
		}
		from := a.Source
		return keepSkillVersion(ctx, q, org, put, nil, db.InsertSkillVersionParams{
			PageVersion: int32(node.Version), AppliedBy: a.By,
			SourceSkill: textOf(from.Skill), SourceVersion: pgtype.Int4{Int32: int32(from.Version), Valid: true},
			SourceSha256: textOf(from.SHA256), SourceAuthor: textOf(from.Author),
			SourceRepository: textOf(from.Repository), SourceCommit: textOf(from.Commit),
			SourceLicense: textOf(from.License), SourceLicenseText: textOf(from.LicenseText),
		}, skill.Text{Name: a.Name, Summary: a.Summary, Body: a.Body})
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// textOf is s as a column that may hold nothing.
func textOf(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }
