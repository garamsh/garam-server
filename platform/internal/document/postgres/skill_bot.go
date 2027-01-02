package postgres

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/garamsh/garam-server/platform/internal/document/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam/lib/grn"
)

// Offers implements skill.Store.
func (s *Store) Offers(ctx context.Context, org, bot grn.GRN) ([]skill.Offer, error) {
	return s.reads().offers(ctx, org, bot)
}

func (q *queries) offers(ctx context.Context, org, bot grn.GRN) ([]skill.Offer, error) {
	rows, err := q.ListSkillOffers(ctx, db.ListSkillOffersParams{OrgGrn: org.String(), BotGrn: bot.String()})
	if err != nil {
		return nil, pgxerr.Classify(err, "list the skills a bot is given", nil, nil)
	}
	out := make([]skill.Offer, len(rows))
	for i, r := range rows {
		out[i] = skill.Offer{
			ID: uuidString(r.PageID), InUse: int(r.InUse), Given: int(r.Given), Seated: r.Seated,
			ToAll: r.ToAll, Named: r.Named && !r.ToAll, Through: r.Through,
		}
		if r.ToAll {
			out[i].Through = nil
		}
	}
	return out, nil
}

// AcceptSkills implements skill.Store. Each skill's row is held against
// a version being taken up again, the rows in the order of their IDs.
func (s *Store) AcceptSkills(ctx context.Context, org, bot, owner grn.GRN, accepted []skill.Accepted) error {
	accepted = slices.SortedFunc(slices.Values(accepted), func(a, b skill.Accepted) int { return cmp.Compare(a.ID, b.ID) })
	return s.tx(ctx, org, "accept skills", func(q *queries) error {
		suspended, err := q.HoldSkillOwner(ctx, db.HoldSkillOwnerParams{OrgGrn: org.String(), OwnerGrn: owner.String()})
		if errors.Is(err, pgx.ErrNoRows) {
			return skill.ErrChanged
		}
		if err != nil {
			return pgxerr.Classify(err, "hold the owner's membership", nil, nil)
		}
		if suspended {
			return seat.ErrMemberSuspended
		}
		_, err = q.HoldSeatBot(ctx, db.HoldSeatBotParams{BotGrn: bot.String(), OwnerGrn: owner.String(), OrgGrn: org.String()})
		if errors.Is(err, pgx.ErrNoRows) {
			return skill.ErrChanged
		}
		if err != nil {
			return pgxerr.Classify(err, "hold the seat's bot", nil, nil)
		}
		for _, a := range accepted {
			pid, err := nodeID(a.ID)
			if err != nil {
				return skill.ErrChanged
			}
			if _, _, err := lockSkill(ctx, q, org, pid); err != nil {
				return err
			}
		}
		// Read once every row is held: what is in use stays so.
		offered, err := q.offers(ctx, org, bot)
		if err != nil {
			return err
		}
		inUse := map[string]int{}
		for _, o := range offered {
			inUse[o.ID] = o.InUse
		}
		for _, a := range accepted {
			if v, ok := inUse[a.ID]; !ok || v != a.Version {
				return skill.ErrChanged
			}
			pid, err := nodeID(a.ID)
			if err != nil {
				return skill.ErrChanged
			}
			err = q.AcceptSkill(ctx, db.AcceptSkillParams{
				BotGrn: bot.String(), PageID: pid, Version: int32(a.Version), AcceptedBy: owner.String(),
			})
			if err != nil {
				return pgxerr.Classify(err, "accept the skill", nil, nil)
			}
		}
		return nil
	})
}
