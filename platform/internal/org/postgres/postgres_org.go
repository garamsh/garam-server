package postgres

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/bot"
	botpg "github.com/garamsh/garam-server/platform/internal/bot/postgres"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/org/postgres/db"
	orgfencepg "github.com/garamsh/garam-server/platform/internal/orgfence/postgres"
	"github.com/garamsh/garam-server/platform/internal/orgservice"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	productpg "github.com/garamsh/garam-server/platform/internal/product/postgres"
	"github.com/garamsh/garam-server/platform/internal/seal"
	userpg "github.com/garamsh/garam-server/platform/internal/user/postgres"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// CreateOrg persists a new Organization with the members it begins with.
func (s *Store) CreateOrg(ctx context.Context, o *org.Organization, members ...*org.Membership) error {
	return s.inTx(ctx, "create org", func(tx pgx.Tx) error {
		if err := hold(ctx, tx, o.GRN); err != nil {
			return err
		}
		for _, m := range members {
			if err := userpg.HoldOpen(ctx, tx, m.User); err != nil {
				return err
			}
		}
		if err := db.New(tx).CreateOrg(ctx, db.CreateOrgParams{
			Grn:       o.GRN.String(),
			Name:      o.Name,
			CreatedAt: pgxtype.Timestamptz(o.CreatedAt),
			UpdatedAt: pgxtype.Timestamptz(o.UpdatedAt),
		}); err != nil {
			return pgxerr.Classify(err, "create org", nil, nil)
		}
		for _, m := range members {
			if err := addMember(ctx, tx, m); err != nil {
				return err
			}
		}
		return nil
	})
}

// GetOrg returns the Organization with the given GRN, or
// ErrOrgNotFound.
func (s *Store) GetOrg(ctx context.Context, g grn.GRN) (*org.Organization, error) {
	row, err := s.q.GetOrg(ctx, g.String())
	if err != nil {
		return nil, pgxerr.Classify(err, "get org", org.ErrOrgNotFound, nil)
	}
	return rowToOrg(row)
}

// ListOrgs returns Organizations ordered by GRN.
func (s *Store) ListOrgs(ctx context.Context, f listfilter.Filter) ([]*org.Organization, error) {
	rows, err := s.q.ListOrgs(ctx, db.ListOrgsParams{
		AfterGrn: f.After.ID,
		RowLimit: limit(f.Limit),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "list orgs", nil, nil)
	}
	orgs := make([]*org.Organization, 0, len(rows))
	for _, row := range rows {
		o, err := rowToOrg(row)
		if err != nil {
			return nil, err
		}
		orgs = append(orgs, o)
	}
	return orgs, nil
}

func flag(v *bool) pgtype.Bool {
	if v == nil {
		return pgtype.Bool{}
	}
	return pgtype.Bool{Bool: *v, Valid: true}
}

// UpdateOrg applies a Patch and returns the updated Organization.
func (s *Store) UpdateOrg(ctx context.Context, g grn.GRN, p org.Patch) (*org.Organization, error) {
	params := db.UpdateOrgParams{
		Grn:               g.String(),
		Name:              text(p.Name),
		CoworkDefaultRole: text(p.CoworkDefaultRole),
		Errands:           flag(p.Errands),
		BotInternet:       text(p.BotInternet),
		UpdatedAt:         pgxtype.Timestamptz(time.Now().UTC()),
	}
	if p.BotHosts != nil {
		// Not nil, which would leave the hosts as they are.
		params.BotHosts = append([]string{}, *p.BotHosts...)
	}
	if p.BotInternet != nil || p.BotHosts != nil {
		return s.updateBotReach(ctx, g, p.By, params)
	}
	var out *org.Organization
	err := s.holding(ctx, "update org", g, func(q *db.Queries) error {
		row, err := q.UpdateOrg(ctx, params)
		if err != nil {
			return pgxerr.Classify(err, "update org", org.ErrOrgNotFound, nil)
		}
		out, err = rowToOrg(row)
		return err
	})
	return out, err
}

// updateBotReach is UpdateOrg where the Patch says how far the bots
// reach: the change, its record and the declarations it changes commit
// together (ADR-0431 decisions 3 and 4).
func (s *Store) updateBotReach(ctx context.Context, g grn.GRN, by grn.GRN, params db.UpdateOrgParams) (*org.Organization, error) {
	var out *org.Organization
	hold := orgfencepg.Holding(g)
	err := s.keys.WithSpaceKeys(ctx, "update org", func(tx pgx.Tx, keys seal.Keys) error {
		if err := hold(ctx, tx); err != nil {
			return err
		}
		places, err := botpg.HoldPlaces(ctx, tx, keys, g)
		if err != nil {
			return err
		}
		q := db.New(tx)
		was, err := q.GetOrgBotReachForWrite(ctx, g.String())
		if err != nil {
			return pgxerr.Classify(err, "get org bot reach", org.ErrOrgNotFound, nil)
		}
		row, err := q.UpdateOrg(ctx, params)
		if err != nil {
			return pgxerr.Classify(err, "update org", org.ErrOrgNotFound, nil)
		}
		if out, err = rowToOrg(row); err != nil {
			return err
		}
		if was.BotInternet == row.BotInternet && slices.Equal(was.BotHosts, row.BotHosts) {
			return nil
		}
		if err := q.RecordBotReachChange(ctx, db.RecordBotReachChangeParams{OrgGrn: g.String(),
			ActorGrn: by.String(), WasInternet: was.BotInternet, WasHosts: was.BotHosts,
			BotInternet: row.BotInternet, BotHosts: row.BotHosts}); err != nil {
			return pgxerr.Classify(err, "record bot reach", nil, nil)
		}
		return places.Rehand(ctx, reachOf(was.BotInternet, was.BotHosts), reachOf(row.BotInternet, row.BotHosts))
	})
	return out, err
}

func reachOf(internet string, hosts []string) bot.Reach {
	return bot.Reach{Listed: internet == org.BotInternetListed, Hosts: hosts}
}

// DeleteOrg removes the Organization and, via foreign keys, its
// Groups, Projects, Memberships, and Invitations. An order others placed
// with it stays (migration 000216), and one a bot of it placed elsewhere
// stays with its maker.
func (s *Store) DeleteOrg(ctx context.Context, g grn.GRN) error {
	const op = "delete org"
	if s.services == nil {
		return errorx.New(errorx.KindInternal, "deleting an organization has no services to ask")
	}
	holdOrg := orgfencepg.Holding(g)
	return s.keys.WithSpaceKeys(ctx, op, func(tx pgx.Tx, keys seal.Keys) error {
		if err := holdOrg(ctx, tx); err != nil {
			return err
		}
		return deleteRecordingIn(ctx, tx, s.q.WithTx(tx), op, org.ErrOrgNotFound, func(q *db.Queries) (int64, error) {
			if err := q.LockPageRows(ctx, g.String()); err != nil {
				return 0, err
			}
			held, err := q.HoldOrg(ctx, g.String())
			if err != nil {
				return 0, err
			}
			// Another process finished it while this one waited.
			if held == 0 {
				return 0, org.ErrOrgNotFound
			}
			stands, err := q.DeletionStands(ctx, g.String())
			if err != nil {
				return 0, err
			}
			if !stands {
				return 0, org.ErrOrgChanged
			}
			since, err := q.ErasingSince(ctx, g.String())
			if err != nil {
				return 0, err
			}
			if err := s.services.Finish(ctx, tx, orgservice.Subject{GRN: g, Org: true}, since.Time); err != nil {
				return 0, err
			}
			if err := productpg.LeaveOrders(ctx, tx, keys, g); err != nil {
				return 0, err
			}
			if err := q.NameDeletion(ctx, g.String()); err != nil {
				return 0, err
			}
			return q.DeleteOrg(ctx, g.String())
		})
	})
}

// BeginErasing implements org.Store.
func (s *Store) BeginErasing(ctx context.Context, g, by grn.GRN) error {
	const op = "begin erasing org"
	if s.services == nil {
		return errorx.New(errorx.KindInternal, "deleting an organization has no services to ask")
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := hold(ctx, tx, g); err != nil {
			return err
		}
		held, err := q.HoldOrg(ctx, g.String())
		if err != nil {
			return err
		}
		if held == 0 {
			return org.ErrOrgNotFound
		}
		begun, err := q.BeginErasing(ctx, db.BeginErasingParams{OrgGrn: g.String(), ErasingBy: by.String()})
		if err != nil {
			return err
		}
		if begun == 1 {
			return s.services.Forget(ctx, tx, g)
		}
		erasing, err := q.Erasing(ctx, g.String())
		if err != nil {
			return err
		}
		if !erasing {
			return org.ErrOrgChanged
		}
		return q.HoldErasing(ctx, g.String())
	})
	if errorx.KindOf(err) != errorx.KindUnknown {
		return err
	}
	return pgxerr.Classify(err, op, nil, nil)
}

// Erasing implements org.Store.
func (s *Store) Erasing(ctx context.Context, g grn.GRN) (bool, error) {
	erasing, err := s.q.Erasing(ctx, g.String())
	if err != nil {
		return false, pgxerr.Classify(err, "read whether an org is being erased", nil, nil)
	}
	return erasing, nil
}

// ErasingOrgs implements org.Store.
func (s *Store) ErasingOrgs(ctx context.Context) ([]org.Erasing, error) {
	const op = "list the orgs being erased"
	rows, err := s.q.ErasingOrgs(ctx)
	if err != nil {
		return nil, pgxerr.Classify(err, op, nil, nil)
	}
	out := make([]org.Erasing, len(rows))
	for i, row := range rows {
		out[i].Since = row.ErasingAt.Time
		if out[i].Org, err = grn.Parse(row.OrgGrn); err == nil {
			out[i].By, err = grn.Parse(row.ErasingBy)
		}
		if err != nil {
			return nil, errorx.Wrap(err, op, errorx.KindInternal)
		}
	}
	return out, nil
}

// DeletionReach implements org.Store.
func (s *Store) DeletionReach(ctx context.Context, g grn.GRN) (org.Reach, error) {
	return deletionReach(ctx, s.q, g)
}

func deletionReach(ctx context.Context, q *db.Queries, g grn.GRN) (org.Reach, error) {
	members, err := q.OrgMemberGRNs(ctx, g.String())
	if err != nil {
		return org.Reach{}, pgxerr.Classify(err, "list the members a deletion reaches", nil, nil)
	}
	var reach org.Reach
	for _, m := range members {
		member, err := grn.Parse(m)
		if err != nil {
			return org.Reach{}, errorx.Wrap(err, "member row grn", errorx.KindInternal)
		}
		reach.Members = append(reach.Members, member)
	}
	rows, err := q.InstalledElsewhere(ctx, g.String())
	if err != nil {
		return org.Reach{}, pgxerr.Classify(err, "list the installations a deletion reaches", nil, nil)
	}
	for _, r := range rows {
		app, err := grn.Parse(r.AppGrn)
		if err != nil {
			return org.Reach{}, errorx.Wrap(err, "app row grn", errorx.KindInternal)
		}
		in, err := grn.Parse(r.OrgGrn)
		if err != nil {
			return org.Reach{}, errorx.Wrap(err, "installation row org grn", errorx.KindInternal)
		}
		reach.Installed = append(reach.Installed, org.InstalledApp{App: app, Name: r.Name, Organization: in, Bots: int(r.Bots)})
	}
	return reach, nil
}

// BeginDeletion implements org.Store.
func (s *Store) BeginDeletion(ctx context.Context, g grn.GRN, confirmed org.Confirmation) error {
	const op = "begin org deletion"
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	q := s.q.WithTx(tx)
	if err := hold(ctx, tx, g); err != nil {
		return err
	}
	held, err := q.HoldOrg(ctx, g.String())
	if err := classifyRows(held, err, op, org.ErrOrgNotFound); err != nil {
		return err
	}
	lasts := org.DeletionLasts.Seconds()
	renewed, err := q.RenewDeletion(ctx, db.RenewDeletionParams{
		OrgGrn: g.String(), Confirmation: confirmed.String(), LastsSeconds: lasts})
	if err != nil {
		return pgxerr.Classify(err, op, nil, nil)
	}
	if renewed == 0 {
		reach, err := deletionReach(ctx, q, g)
		if err != nil {
			return err
		}
		if err := confirmed.Check(reach); err != nil {
			return err
		}
		members := make([]string, 0, len(reach.Members))
		for _, m := range reach.Members {
			members = append(members, m.String())
		}
		if err := q.BeginDeletion(ctx, db.BeginDeletionParams{
			OrgGrn: g.String(), Confirmation: confirmed.String(), MemberGrns: members, LastsSeconds: lasts}); err != nil {
			return pgxerr.Classify(err, op, nil, nil)
		}
	}
	return pgxerr.Classify(tx.Commit(ctx), op, nil, nil)
}

// CountOrgContents implements org.Store. One query, so the numbers
// describe one moment.
func (s *Store) CountOrgContents(ctx context.Context, g grn.GRN) (org.Contents, error) {
	row, err := s.q.CountOrgContents(ctx, g.String())
	if err != nil {
		return org.Contents{}, pgxerr.Classify(err, "count org contents", nil, nil)
	}
	return org.Contents{
		Groups:      int(row.GroupCount),
		Projects:    int(row.ProjectCount),
		Members:     int(row.MemberCount),
		Invitations: int(row.InvitationCount),
		Documents:   int(row.DocumentCount),
		Files:       int(row.FileCount),

		Installations: int(row.InstallationCount),
		Instances:     int(row.InstanceCount),
	}, nil
}

// rowToOrg converts a sqlc row into the domain aggregate. A stored
// GRN that no longer parses is data corruption, hence internal.
func rowToOrg(row db.Org) (*org.Organization, error) {
	g, err := grn.Parse(row.Grn)
	if err != nil {
		return nil, errorx.Wrap(err, "org row grn", errorx.KindInternal)
	}
	return &org.Organization{
		GRN: g, Name: row.Name, CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time,
		CoworkDefaultRole: row.CoworkDefaultRole, Errands: row.Errands,
		BotInternet: row.BotInternet, BotHosts: row.BotHosts,
	}, nil
}
