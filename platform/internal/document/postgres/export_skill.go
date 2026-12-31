package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/orgexport"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam/lib/grn"
)

// skillVersionSaid is an applied version of a skill as the file has it.
type skillVersionSaid struct {
	Document        string           `json:"document"`
	Version         int              `json:"version"`
	DocumentVersion int              `json:"documentVersion"`
	AppliedBy       string           `json:"appliedBy"`
	AppliedAt       time.Time        `json:"appliedAt"`
	Name            string           `json:"name"`
	Summary         string           `json:"summary"`
	Body            string           `json:"body"`
	Source          *skillSourceSaid `json:"source,omitempty"`
}

// skillSourceSaid is the public skill one was made from.
type skillSourceSaid struct {
	Skill       string `json:"skill"`
	Version     int    `json:"version"`
	Author      string `json:"author,omitempty"`
	Repository  string `json:"repository,omitempty"`
	Commit      string `json:"commit,omitempty"`
	License     string `json:"license,omitempty"`
	LicenseText string `json:"licenseText,omitempty"`
}

// exportSkills writes the organization's skills, every version it
// applied of each, and which bot's owner accepted which.
func (s *Store) exportSkills(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	const op = "read the skills for the organization's file"
	err := orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/skills.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		from, err := exportedAfter(after)
		if err != nil {
			return nil, err
		}
		rows, err := s.reads().ExportSkills(ctx, db.ExportSkillsParams{OrgGrn: org.String(), After: from, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	})
	if err != nil {
		return err
	}
	if err := s.exportSkillVersions(ctx, org, w); err != nil {
		return err
	}
	return orgexport.ListRows(ctx, w, orgexport.FolderOrganization+"/skill-acceptances.json", func(ctx context.Context, after string) ([]orgexport.Row, error) {
		rows, err := s.reads().ExportSkillAcceptances(ctx, db.ExportSkillAcceptancesParams{OrgGrn: org.String(), After: after, Most: orgexport.PageSize})
		return orgexport.AsRows(rows), pgxerr.Classify(err, op, nil, nil)
	})
}

func (s *Store) exportSkillVersions(ctx context.Context, org grn.GRN, w orgexport.Writer) error {
	const op = "read the versions of the skills for the organization's file"
	list, err := orgexport.NewList(w, orgexport.FolderOrganization+"/skill-versions.json")
	if err != nil {
		return err
	}
	last := db.ExportSkillVersionsRow{PageID: pgtype.UUID{Valid: true}}
	for {
		var rows []db.ExportSkillVersionsRow
		if err := w.Read(ctx, func(ctx context.Context) (err error) {
			rows, err = s.reads().ExportSkillVersions(ctx, db.ExportSkillVersionsParams{
				OrgGrn: org.String(), AfterPage: last.PageID, AfterVersion: last.Version, Most: orgexport.PageSize,
			})
			return pgxerr.Classify(err, op, nil, nil)
		}); err != nil {
			return err
		}
		for _, r := range rows {
			if err := s.exportSkillVersion(ctx, org, r, list, w); err != nil {
				return err
			}
		}
		if len(rows) < orgexport.PageSize {
			return list.Close()
		}
		last = rows[len(rows)-1]
	}
}

func (s *Store) exportSkillVersion(ctx context.Context, org grn.GRN, r db.ExportSkillVersionsRow, list *orgexport.List, w orgexport.Writer) error {
	page := uuidString(r.PageID)
	var v skill.Version
	err := w.Read(ctx, func(ctx context.Context) (err error) {
		v, err = s.reads().skillVersion(ctx, org, r.PageID, r.Version)
		return err
	})
	switch {
	case errors.Is(err, skill.ErrUnknown):
		return nil
	case shut(err):
		w.Pass(orgexport.Item{Kind: exportedSkillVersion, ID: page + "/" + rowOf(r.Version)})
		return nil
	case err != nil:
		return err
	}
	said := skillVersionSaid{
		Document: page, Version: v.Number, DocumentVersion: v.PageVersion, AppliedBy: v.By, AppliedAt: v.At,
		Name: v.Name, Summary: v.Summary, Body: v.Body,
	}
	if from := v.Source; from != nil {
		said.Source = &skillSourceSaid{
			Skill: from.Skill, Version: from.Version, Author: from.Author, Repository: from.Repository, Commit: from.Commit,
			License: from.License, LicenseText: from.LicenseText,
		}
	}
	return list.Add(said)
}
