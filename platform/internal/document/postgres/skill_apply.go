package postgres

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// What an organization applies of its skills (ADR-0429). Every write
// locks the organization's row first, so that two do not switch on past
// the bound together.

// The events of a skill's record.
const (
	skillApplied = "applied"
	skillChanged = "changed"
	skillDeleted = "deleted"
)

// errNoFirstTarget refuses a first application that says nobody to give
// the skill to.
var errNoFirstTarget = errorx.New(errorx.KindInvalidArgument, "a skill's first application names its target")

// SkillRefs implements skill.Store.
func (s *Store) SkillRefs(ctx context.Context, org grn.GRN) ([]skill.Ref, error) {
	q := s.reads()
	under, err := s.SkillsPage(ctx, org)
	if err != nil {
		return nil, err
	}
	refs := map[pgtype.UUID]skill.Ref{}
	if under != "" {
		parent := mustID(under)
		pages, err := q.ListSkillPages(ctx, db.ListSkillPagesParams{OrgGrn: org.String(), ParentID: parent})
		if err != nil {
			return nil, pgxerr.Classify(err, "list the skills' pages", nil, nil)
		}
		for _, p := range pages {
			refs[p.ID] = skill.Ref{ID: uuidString(p.ID), Made: p.CreatedAt.Time, Listed: true}
		}
	}
	applied, err := q.ListAppliedSkills(ctx, org.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "list the applied skills", nil, nil)
	}
	for _, a := range applied {
		r := refs[a.PageID]
		r.ID, r.Made, r.Applied = uuidString(a.PageID), a.MadeAt.Time, true
		refs[a.PageID] = r
	}
	out := make([]skill.Ref, 0, len(refs))
	for _, r := range refs {
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b skill.Ref) int {
		return cmp.Or(a.Made.Compare(b.Made), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

// ReadSkills implements skill.Store.
func (s *Store) ReadSkills(ctx context.Context, org grn.GRN, ids ...string) ([]skill.Entry, error) {
	q := s.reads()
	under, err := s.SkillsPage(ctx, org)
	if err != nil {
		return nil, err
	}
	out := make([]skill.Entry, 0, len(ids))
	for _, id := range ids {
		e, ok, err := readSkill(ctx, q, org, under, id)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, e)
		}
	}
	return out, nil
}

// readSkill reads one skill, under the skills' page under, and says
// whether there is one: a page applied before, or one that is there
// under that page.
func readSkill(ctx context.Context, q *queries, org grn.GRN, under, id string) (skill.Entry, bool, error) {
	pid, err := nodeID(id)
	if err != nil {
		return skill.Entry{}, false, nil
	}
	e := skill.Entry{ID: uuidString(pid)}
	row, err := q.GetSkill(ctx, db.GetSkillParams{OrgGrn: org.String(), PageID: pid})
	applied := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return skill.Entry{}, false, pgxerr.Classify(err, "read the skill", nil, nil)
	}
	if applied {
		// A version that does not open leaves this skill without a text,
		// and the others that are read with it as they are.
		current, err := q.skillVersion(ctx, org, pid, row.Version)
		if err != nil && !current.Unopened {
			return skill.Entry{}, false, err
		}
		e.Current, e.On = &current, row.SwitchedOn
		e.Target = skill.Target{All: row.ToAll, Teams: row.Teams, Bots: row.Bots}
	}
	node, err := readHeld(ctx, q, org, pid)
	switch {
	case errors.Is(err, document.ErrUnknownNode):
		e.Place = skill.PageGone
		return e, applied, nil
	case err != nil:
		return skill.Entry{}, false, err
	}
	if node.TrashedAt != nil {
		e.Place = skill.PageTrashed
	}
	listed := under != "" && node.Parent == under && node.Kind == document.NodePage && node.TrashedAt == nil
	switch err := hidden(ctx, q, org, node, ""); {
	case errors.Is(err, document.ErrUnknownNode):
	case err != nil:
		return skill.Entry{}, false, err
	default:
		e.Page = &skill.Page{Text: skill.TextOf(node.Title, node.Body), Version: node.Version, Editor: node.Editor, ChangedAt: node.ChangedAt}
	}
	return e, applied || listed, nil
}

// skillVersion reads and opens one applied version.
func (q *queries) skillVersion(ctx context.Context, org grn.GRN, page pgtype.UUID, number int32) (skill.Version, error) {
	row, err := q.GetSkillVersion(ctx, db.GetSkillVersionParams{OrgGrn: org.String(), PageID: page, Version: number})
	if err != nil {
		return skill.Version{}, pgxerr.Classify(err, "read the skill's version", skill.ErrUnknown, nil)
	}
	at := rowOf(row.Version)
	held, err := q.open(ctx, ofOrg(org), uuidString(page), row.KeyVersion,
		value{at: seal.Place{Column: skill.ColumnVersionName, Row: at}, sealed: row.Name},
		value{at: seal.Place{Column: skill.ColumnVersionSummary, Row: at}, sealed: row.Summary},
		value{at: seal.Place{Column: skill.ColumnVersionBody, Row: at}, sealed: row.Body})
	v := skill.Version{
		Number: int(row.Version), PageVersion: int(row.PageVersion),
		By: row.AppliedBy, At: row.AppliedAt.Time,
	}
	if row.SourceSkill.Valid {
		v.Source = &skill.Source{
			Skill: row.SourceSkill.String, Version: int(row.SourceVersion.Int32), SHA256: row.SourceSha256.String,
			Author: row.SourceAuthor.String, Repository: row.SourceRepository.String, Commit: row.SourceCommit.String,
			License: row.SourceLicense.String, LicenseText: row.SourceLicenseText.String,
		}
	}
	if err != nil {
		v.Unopened = errorx.IsKind(err, errorx.KindDataLoss)
		return v, err
	}
	v.Name, v.Summary, v.Body = string(held[0]), string(held[1]), string(held[2])
	return v, nil
}

// SkillVersions implements skill.Store.
func (s *Store) SkillVersions(ctx context.Context, org grn.GRN, id string) ([]skill.Version, error) {
	pid, err := nodeID(id)
	if err != nil {
		return nil, skill.ErrUnknown
	}
	rows, err := s.reads().ListSkillVersions(ctx, db.ListSkillVersionsParams{OrgGrn: org.String(), PageID: pid})
	if err != nil {
		return nil, pgxerr.Classify(err, "list the skill's versions", nil, nil)
	}
	out := make([]skill.Version, len(rows))
	for i, r := range rows {
		out[i] = skill.Version{Number: int(r.Version), By: r.AppliedBy, At: r.AppliedAt.Time}
	}
	return out, nil
}

// SkillVersion implements skill.Store.
func (s *Store) SkillVersion(ctx context.Context, org grn.GRN, id string, number int) (skill.Version, error) {
	pid, err := nodeID(id)
	if err != nil {
		return skill.Version{}, skill.ErrUnknown
	}
	return s.reads().skillVersion(ctx, org, pid, int32(number))
}

// ApplySkill implements skill.Store.
func (s *Store) ApplySkill(ctx context.Context, org grn.GRN, a skill.Application) error {
	return s.managing(ctx, org, "apply skill", func(q *queries) error {
		if _, err := q.LockSkillsOf(ctx, org.String()); err != nil {
			return pgxerr.Classify(err, "lock the organization", nil, nil)
		}
		node, err := lock(ctx, q, org, a.ID, "")
		if errors.Is(err, document.ErrUnknownNode) {
			return skill.ErrUnknown
		}
		if err != nil {
			return err
		}
		pid := mustID(node.ID)
		if err := holdSkillBots(ctx, q, org, a.Target); err != nil {
			return err
		}
		was, applied, err := lockSkill(ctx, q, org, pid)
		if err != nil {
			return err
		}
		if !applied {
			under, err := q.SkillsPageID(ctx, org.String())
			if errors.Is(err, pgx.ErrNoRows) {
				return skill.ErrUnknown
			}
			if err != nil {
				return pgxerr.Classify(err, "read the skills' page", nil, nil)
			}
			if node.Parent != uuidString(under) || node.Kind != document.NodePage || node.TrashedAt != nil {
				return skill.ErrUnknown
			}
		}
		if node.Version != a.PageVersion || int(was.Version) != a.Seen {
			return skill.ErrChanged
		}
		if !applied && a.Target == nil {
			return errNoFirstTarget
		}
		text := skill.TextOf(node.Title, node.Body)
		if err := text.Check(); err != nil {
			return err
		}
		put := db.PutSkillParams{
			PageID: pid, OrgGrn: org.String(), SwitchedOn: was.SwitchedOn, ToAll: was.ToAll, Teams: was.Teams, Bots: was.Bots,
			ChangedBy: a.By,
		}
		if !applied {
			if err := roomToSwitchOn(ctx, q, org); err != nil {
				return err
			}
			put.SwitchedOn, put.Teams, put.Bots = true, []string{}, []string{}
		}
		if a.Target != nil {
			target, err := retarget(ctx, q, org, skill.Target{Teams: put.Teams, Bots: put.Bots}, *a.Target)
			if err != nil {
				return err
			}
			put.ToAll, put.Teams, put.Bots = target.All, target.Teams, target.Bots
		}
		last, err := q.LastSkillVersion(ctx, pid)
		if err != nil {
			return pgxerr.Classify(err, "read the skill's versions", nil, nil)
		}
		put.Version = last + 1
		version := db.InsertSkillVersionParams{PageVersion: int32(node.Version), AppliedBy: a.By}
		// A skill made from a public one stays so, whatever its page says
		// now.
		from, err := q.GetSkillSource(ctx, pid)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return pgxerr.Classify(err, "read the skill's source", nil, nil)
		default:
			version.SourceSkill, version.SourceVersion, version.SourceSha256 = from.SourceSkill, from.SourceVersion, from.SourceSha256
			version.SourceAuthor, version.SourceRepository, version.SourceCommit = from.SourceAuthor, from.SourceRepository, from.SourceCommit
			version.SourceLicense, version.SourceLicenseText = from.SourceLicense, from.SourceLicenseText
		}
		var before *db.LockSkillRow
		if applied {
			before = &was
		}
		return keepSkillVersion(ctx, q, org, put, before, version, text)
	})
}

// keepSkillVersion keeps put, the skill as it is now, and version, the
// one it has in use, whose text it seals under the organization's key,
// and records it.
// was is the skill before, where it had been applied.
func keepSkillVersion(ctx context.Context, q *queries, org grn.GRN, put db.PutSkillParams, was *db.LockSkillRow,
	version db.InsertSkillVersionParams, text skill.Text) error {
	page, err := q.writePage(ctx, ofOrg(org), uuidString(put.PageID))
	if err != nil {
		return err
	}
	version.PageID, version.Version, version.OrgGrn, version.KeyVersion = put.PageID, put.Version, put.OrgGrn, page.Version()
	at := rowOf(put.Version)
	if version.Name, err = page.SealText(seal.Place{Column: skill.ColumnVersionName, Row: at}, text.Name); err != nil {
		return err
	}
	if version.Summary, err = page.SealText(seal.Place{Column: skill.ColumnVersionSummary, Row: at}, text.Summary); err != nil {
		return err
	}
	if version.Body, err = page.SealText(seal.Place{Column: skill.ColumnVersionBody, Row: at}, text.Body); err != nil {
		return err
	}
	if err := pgxerr.Classify(q.PutSkill(ctx, put), "keep the skill", nil, nil); err != nil {
		return err
	}
	if err := pgxerr.Classify(q.InsertSkillVersion(ctx, version), "keep the skill's version", nil, nil); err != nil {
		return err
	}
	return recordSkill(ctx, q, skillLine(org, skillApplied, was, put))
}

// ChangeSkill implements skill.Store.
func (s *Store) ChangeSkill(ctx context.Context, org grn.GRN, c skill.Change) error {
	pid, err := nodeID(c.ID)
	if err != nil {
		return skill.ErrUnknown
	}
	return s.managing(ctx, org, "change skill", func(q *queries) error {
		if _, err := q.LockSkillsOf(ctx, org.String()); err != nil {
			return pgxerr.Classify(err, "lock the organization", nil, nil)
		}
		if err := holdSkillBots(ctx, q, org, c.Target); err != nil {
			return err
		}
		was, applied, err := lockSkill(ctx, q, org, pid)
		if err != nil {
			return err
		}
		if !applied {
			return skill.ErrUnknown
		}
		if c.Seen != nil && *c.Seen != int(was.Version) {
			return skill.ErrChanged
		}
		put := db.PutSkillParams{
			PageID: pid, OrgGrn: org.String(), SwitchedOn: was.SwitchedOn, Version: was.Version,
			ToAll: was.ToAll, Teams: was.Teams, Bots: was.Bots, ChangedBy: c.By,
		}
		if c.Version != nil {
			versions, err := q.ListSkillVersions(ctx, db.ListSkillVersionsParams{OrgGrn: org.String(), PageID: pid})
			if err != nil {
				return pgxerr.Classify(err, "list the skill's versions", nil, nil)
			}
			if !slices.ContainsFunc(versions, func(v db.ListSkillVersionsRow) bool { return int(v.Version) == *c.Version }) {
				return skill.ErrUnknown
			}
			put.Version = int32(*c.Version)
			if err := q.EndSkillAcceptancesAbove(ctx, db.EndSkillAcceptancesAboveParams{PageID: pid, Version: put.Version}); err != nil {
				return pgxerr.Classify(err, "end the skill's acceptances", nil, nil)
			}
		}
		if c.On != nil {
			if *c.On && !was.SwitchedOn {
				if err := roomToSwitchOn(ctx, q, org); err != nil {
					return err
				}
			}
			put.SwitchedOn = *c.On
		}
		if c.Target != nil {
			target, err := retarget(ctx, q, org, skill.Target{Teams: was.Teams, Bots: was.Bots}, *c.Target)
			if err != nil {
				return err
			}
			put.ToAll, put.Teams, put.Bots = target.All, target.Teams, target.Bots
		}
		if err := pgxerr.Classify(q.PutSkill(ctx, put), "keep the skill", nil, nil); err != nil {
			return err
		}
		return recordSkill(ctx, q, skillLine(org, skillChanged, &was, put))
	})
}

// DeleteSkill implements skill.Store.
func (s *Store) DeleteSkill(ctx context.Context, org grn.GRN, id string) error {
	pid, err := nodeID(id)
	if err != nil {
		return skill.ErrUnknown
	}
	return s.managing(ctx, org, "delete skill", func(q *queries) error {
		if _, err := q.LockSkillsOf(ctx, org.String()); err != nil {
			return pgxerr.Classify(err, "lock the organization", nil, nil)
		}
		was, applied, err := lockSkill(ctx, q, org, pid)
		if err != nil {
			return err
		}
		if !applied {
			return skill.ErrUnknown
		}
		there, err := q.SkillPageExists(ctx, pid)
		if err != nil {
			return pgxerr.Classify(err, "read the skill's page", nil, nil)
		}
		if there {
			return skill.ErrPageExists
		}
		if err := q.DeleteSkill(ctx, db.DeleteSkillParams{OrgGrn: org.String(), PageID: pid}); err != nil {
			return pgxerr.Classify(err, "delete the skill", nil, nil)
		}
		return recordSkill(ctx, q, db.InsertSkillEventParams{
			OrgGrn: org.String(), PageID: pid, Version: was.Version, Event: skillDeleted, WasOn: switchOf(was.SwitchedOn),
		})
	})
}

// lockSkill locks the row of an applied skill and says whether there is
// one.
func lockSkill(ctx context.Context, q *queries, org grn.GRN, page pgtype.UUID) (db.LockSkillRow, bool, error) {
	row, err := q.LockSkill(ctx, db.LockSkillParams{OrgGrn: org.String(), PageID: page})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.LockSkillRow{}, false, nil
	}
	return row, err == nil, pgxerr.Classify(err, "lock the skill", nil, nil)
}

// roomToSwitchOn refuses where the organization has its most skills on.
// The caller holds the organization's row.
func roomToSwitchOn(ctx context.Context, q *queries, org grn.GRN) error {
	on, err := q.CountSkillsOn(ctx, org.String())
	if err != nil {
		return pgxerr.Classify(err, "count the skills that are on", nil, nil)
	}
	if on >= skill.MaxOn {
		return skill.ErrTooMany
	}
	return nil
}

// retarget answers what change makes of the target held, of whose teams
// those deleted are dropped. A bot that has gone is no longer in it
// (migration 000320).
func retarget(ctx context.Context, q *queries, org grn.GRN, held skill.Target, change skill.TargetChange) (skill.Target, error) {
	teams, err := q.SkillTeamsThere(ctx, db.SkillTeamsThereParams{OrgGrn: org.String(), Grns: held.Teams})
	if err != nil {
		return skill.Target{}, pgxerr.Classify(err, "read the skill's teams", nil, nil)
	}
	held.Teams = teams
	return change.Over(held)
}

// holdSkillBots refuses a change that names a bot the organization may
// not name, and holds those it names against going until the change is
// written, so that no name is written for a bot that has gone. It is
// taken before the skill's row, which a bot that goes writes after its
// own.
func holdSkillBots(ctx context.Context, q *queries, org grn.GRN, change *skill.TargetChange) error {
	if change == nil || len(change.Bots) == 0 {
		return nil
	}
	seated, err := q.HoldSeatedSkillBots(ctx, db.HoldSeatedSkillBotsParams{OrgGrn: org.String(), Grns: change.Bots})
	if err != nil {
		return pgxerr.Classify(err, "hold the skill's bots in seats", nil, nil)
	}
	declared, err := q.HoldDeclaredSkillBots(ctx, db.HoldDeclaredSkillBotsParams{OrgGrn: org.String(), Grns: change.Bots})
	if err != nil {
		return pgxerr.Classify(err, "hold the skill's declared bots", nil, nil)
	}
	for _, bot := range change.Bots {
		if !slices.Contains(seated, bot) && !slices.Contains(declared, bot) {
			return skill.ErrTarget
		}
	}
	return nil
}

// switchOf is a skill's switch as a line of the log says it.
func switchOf(on bool) pgtype.Bool { return pgtype.Bool{Bool: on, Valid: true} }

// skillLine is the line of an application or a change that leaves the
// skill as put. Beside the version and the switch it has, it says which
// version and whom the skill was given to before, where that changed.
func skillLine(org grn.GRN, event string, was *db.LockSkillRow, put db.PutSkillParams) db.InsertSkillEventParams {
	line := db.InsertSkillEventParams{
		OrgGrn: org.String(), PageID: put.PageID, Version: put.Version, Event: event, IsOn: switchOf(put.SwitchedOn),
	}
	if was == nil {
		return line
	}
	line.WasOn = switchOf(was.SwitchedOn)
	if was.Version != put.Version {
		line.WasVersion = pgtype.Int4{Int32: was.Version, Valid: true}
	}
	if was.ToAll != put.ToAll || !slices.Equal(was.Teams, put.Teams) || !slices.Equal(was.Bots, put.Bots) {
		line.WasToAll, line.ToAll = switchOf(was.ToAll), switchOf(put.ToAll)
		line.WasTeams, line.Teams = was.Teams, put.Teams
		line.WasBots, line.Bots = was.Bots, put.Bots
	}
	return line
}

func recordSkill(ctx context.Context, q *queries, line db.InsertSkillEventParams) error {
	return pgxerr.Classify(q.InsertSkillEvent(ctx, line), "record the skill's change", nil, nil)
}
