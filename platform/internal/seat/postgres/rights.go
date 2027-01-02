package postgres

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/document"
	documentpg "github.com/garamsh/garam-server/platform/internal/document/postgres"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/policyrelay"
	"github.com/garamsh/garam-server/platform/internal/seat"
	"github.com/garamsh/garam-server/platform/internal/seat/postgres/db"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// roleWait is how long the request that gave a role tells the policy
// service of it itself, before RolesDue answers it to anybody.
const roleWait = time.Minute

// takeWait is how long a role is held while it is taken. The other
// changes to the organization's seats wait for it.
const takeWait = 5 * time.Second

// maxRoles bounds one read of the roles the policy service is to be
// told.
const maxRoles = 1000

var _ seat.RightStore = (*Store)(nil)

// Rights implements seat.RightStore.
func (s *Store) Rights(ctx context.Context, org, address grn.GRN) ([]seat.Right, grn.GRN, error) {
	unread, err := s.q.UnreadBot(ctx, db.UnreadBotParams{OrgGrn: org.String(), Grn: address.String()})
	if err != nil {
		return nil, grn.GRN{}, pgxerr.Classify(err, "read who left the seat", seat.ErrNotFound, nil)
	}
	var left grn.GRN
	if unread != "" {
		if left, err = parse(unread); err != nil {
			return nil, grn.GRN{}, err
		}
	}
	rows, err := rights(ctx, s.q, db.RightsParams{OrgGrn: org.String(), ListOf: address.String()})
	return rows[address.String()], left, err
}

// rights reads entries by the seat they are of.
func rights(ctx context.Context, q *db.Queries, p db.RightsParams) (map[string][]seat.Right, error) {
	p.LeftOutOf = nonNil(p.LeftOutOf)
	rows, err := q.Rights(ctx, p)
	if err != nil {
		return nil, pgxerr.Classify(err, "read what a seat's bot may be given", nil, nil)
	}
	out := map[string][]seat.Right{}
	for _, r := range rows {
		out[r.SeatGrn] = append(out[r.SeatGrn], seat.Right{
			ID: r.ID, Kind: seat.RightKind(r.Kind), Resource: r.Resource, Role: r.Role, Name: r.Name, Gone: !r.There,
		})
	}
	return out, nil
}

// ReadLeft implements seat.RightStore.
func (s *Store) ReadLeft(ctx context.Context, org, address, bot grn.GRN, had []seat.Right) error {
	return s.step(ctx, org, func(t step) error {
		if _, err := t.seat(ctx, address.String()); err != nil {
			return err
		}
		n, err := t.q.ReadBot(ctx, db.ReadBotParams{Grn: address.String(), Bot: bot.String()})
		if err != nil || n == 0 {
			return pgxerr.Classify(err, "write that the policies were read", nil, nil)
		}
		if err := t.q.DropRolesOfBot(ctx, address.String()); err != nil {
			return pgxerr.Classify(err, "take the last bot's roles off the list", nil, nil)
		}
		for _, r := range had {
			if _, err := t.put(ctx, address, r, true); err != nil {
				return err
			}
		}
		return nil
	})
}

func (t step) put(ctx context.Context, address grn.GRN, r seat.Right, fromBot bool) (string, error) {
	id, err := t.q.PutRight(ctx, db.PutRightParams{
		SeatGrn: address.String(), Kind: string(r.Kind), Resource: r.Resource, Role: r.Role, FromBot: fromBot,
	})
	return id, pgxerr.Classify(err, "write what a seat's bot may be given", nil, nil)
}

// AddRight implements seat.RightStore.
func (s *Store) AddRight(ctx context.Context, org, address grn.GRN, r seat.Right) (out seat.Right, err error) {
	if err := r.Check(org); err != nil {
		return out, err
	}
	err = s.step(ctx, org, func(t step) error {
		if _, err := t.seat(ctx, address.String()); err != nil {
			return err
		}
		id, err := t.put(ctx, address, r, false)
		if err != nil {
			return err
		}
		list, err := rights(ctx, t.q, db.RightsParams{OrgGrn: org.String(), ListOf: address.String()})
		if err != nil {
			return err
		}
		i := slices.IndexFunc(list[address.String()], func(r seat.Right) bool { return r.ID == id })
		if i < 0 || list[address.String()][i].Gone {
			return seat.ErrRightUnknown
		}
		out = list[address.String()][i]
		return nil
	})
	return out, err
}

// RemoveRight implements seat.RightStore.
func (s *Store) RemoveRight(ctx context.Context, org, address grn.GRN, id string) error {
	return s.step(ctx, org, func(t step) error {
		if _, err := t.seat(ctx, address.String()); err != nil {
			return err
		}
		if err := t.q.DropConfirmed(ctx, db.DropConfirmedParams{SeatGrn: address.String(), RightID: id}); err != nil {
			return pgxerr.Classify(err, "take an entry from the request", nil, nil)
		}
		return pgxerr.Classify(t.q.DropRight(ctx, db.DropRightParams{SeatGrn: address.String(), ID: id}), "take an entry off the list", nil, nil)
	})
}

// confirm writes which entries of a seat's list go with a request. Each
// is on it still.
func (t step) confirm(ctx context.Context, address, request string, ids []string) error {
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	if len(ids) == 0 {
		return nil
	}
	list, err := rights(ctx, t.q, db.RightsParams{OrgGrn: t.org.String(), ListOf: address})
	if err != nil {
		return err
	}
	found := 0
	for _, r := range list[address] {
		if _, asked := slices.BinarySearch(ids, r.ID); asked && !r.Gone {
			if r.Kind == seat.RightPolicy {
				return seat.ErrPolicyRight
			}
			found++
		}
	}
	if found != len(ids) {
		return seat.ErrChanged
	}
	return pgxerr.Classify(t.q.Confirm(ctx, db.ConfirmParams{RequestID: request, SeatGrn: address, Ids: ids}), "write what was confirmed", nil, nil)
}

// Confirmed implements seat.RightStore.
func (s *Store) Confirmed(ctx context.Context, org, member grn.GRN, request string) ([]seat.Right, grn.GRN, error) {
	by, err := s.q.Confirmer(ctx, db.ConfirmerParams{ID: request, OrgGrn: org.String(), MemberGrn: member.String()})
	if err != nil {
		return nil, grn.GRN{}, pgxerr.Classify(err, "read who confirmed", seat.ErrRequestNotFound, nil)
	}
	if by.ByGrn == "" {
		return nil, grn.GRN{}, nil
	}
	who, err := parse(by.ByGrn)
	if err != nil {
		return nil, grn.GRN{}, err
	}
	found, err := rights(ctx, s.q, db.RightsParams{OrgGrn: org.String(), ConfirmedWith: request})
	return found[by.SeatGrn], who, err
}

// give gives the bot an acceptance made what was confirmed with its
// request, but for what who confirmed it may not give any more, which
// is every entry not in may, and for what is not there any more.
func (t step) give(ctx context.Context, q db.BotSeatRequest, bot grn.GRN, may []string) error {
	list, err := rights(ctx, t.q, db.RightsParams{OrgGrn: t.org.String(), ConfirmedWith: q.ID})
	if err != nil {
		return err
	}
	confirmed := list[q.SeatGrn]
	if len(confirmed) == 0 {
		return nil
	}
	by, err := parse(q.ByGrn.String)
	if err != nil {
		return err
	}
	// A page beneath one shared only to those listed is shared after
	// that one, so what is left out is tried again while any is given.
	left := confirmed
	for {
		var out []seat.Right
		for _, r := range left {
			given := false
			if !r.Gone && slices.Contains(may, r.ID) {
				if given, err = t.giveOne(ctx, q, bot, by, r); err != nil {
					return err
				}
			}
			if !given {
				out = append(out, r)
			}
		}
		if len(out) == 0 || len(out) == len(left) {
			left = out
			break
		}
		left = out
	}
	for _, r := range left {
		if err := t.q.LeaveOut(ctx, db.LeaveOutParams{RequestID: q.ID, RightID: r.ID}); err != nil {
			return pgxerr.Classify(err, "write what was left out", nil, nil)
		}
	}
	return nil
}

func (t step) giveOne(ctx context.Context, q db.BotSeatRequest, bot, by grn.GRN, r seat.Right) (bool, error) {
	var err error
	switch r.Kind {
	case seat.RightTeam:
		_, err = t.q.GiveTeam(ctx, db.GiveTeamParams{OrgGrn: t.org.String(), Grn: r.Resource, BotGrn: bot.String()})
	case seat.RightProject:
		_, err = t.q.GiveProject(ctx, db.GiveProjectParams{OrgGrn: t.org.String(), Grn: r.Resource, BotGrn: bot.String()})
	case seat.RightAppConnection:
		var second bool
		if second, err = t.secondWay(ctx, bot, r.Resource); second {
			return false, nil
		}
		if err != nil {
			break
		}
		_, err = t.q.GiveConnection(ctx, db.GiveConnectionParams{OrgGrn: t.org.String(), Name: r.Resource, BotGrn: bot.String()})
		if err == nil {
			// The allow list says the bot may have it, and this row that
			// it does (ADR-0477 decision 4).
			err = t.q.GiveBotConnection(ctx, db.GiveBotConnectionParams{
				OrgGrn: t.org.String(), Name: r.Resource, BotGrn: bot.String(), SeatGrn: q.SeatGrn})
		}
	case seat.RightPage:
		var asker document.Asker
		if t.pageRules != nil {
			asker.Ruled = t.pageRules(t.org)
		}
		return documentpg.GivePage(ctx, t.tx, t.org, by, bot, r.Resource, document.ShareRole(r.Role), asker)
	case seat.RightRole:
		var id string
		if id, err = policyrelay.NewID(); err != nil {
			return false, err
		}
		err = t.q.GiveRole(ctx, db.GiveRoleParams{
			PolicyID: id, RequestID: q.ID, RightID: r.ID, OrgGrn: t.org.String(), BotGrn: bot.String(),
			Resource: r.Resource, Role: r.Role, ByGrn: by.String(),
		})
	case seat.RightPolicy:
		return false, nil
	}
	return err == nil, pgxerr.Classify(err, "give a bot what was confirmed", nil, nil)
}

// secondWay reports whether the bot has the service of the connection
// named by another connection already, which leaves this one out (garam
// ADR-0483 decision 13).
func (t step) secondWay(ctx context.Context, bot grn.GRN, name string) (bool, error) {
	if t.sameService == nil {
		return false, nil
	}
	if err := t.q.LockBotConnections(ctx, bot.String()); err != nil {
		return false, err
	}
	provider, err := t.q.ConnectionProvider(ctx, db.ConnectionProviderParams{OrgGrn: t.org.String(), Name: name})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return t.q.HoldsSameService(ctx, db.HoldsSameServiceParams{OrgGrn: t.org.String(), BotGrn: bot.String(),
		Name: name, Providers: t.sameService(provider)})
}

// RolesDue implements seat.RightStore.
func (s *Store) RolesDue(ctx context.Context, bot grn.GRN) ([]seat.Role, error) {
	p := db.RolesDueParams{BotGrn: bot.String(), Before: pgtype.Timestamptz{InfinityModifier: pgtype.Infinity, Valid: true}, Max: maxRoles}
	if bot.IsZero() {
		p.BotGrn, p.Before = "", pgtype.Timestamptz{Time: time.Now().Add(-roleWait), Valid: true}
	}
	rows, err := s.q.RolesDue(ctx, p)
	if err != nil {
		return nil, pgxerr.Classify(err, "read the roles to tell", nil, nil)
	}
	out := make([]seat.Role, len(rows))
	for i, r := range rows {
		out[i] = seat.Role{Policy: r.PolicyID, Role: org.Role(r.Role)}
		for at, address := range map[*grn.GRN]string{&out[i].Organization: r.OrgGrn, &out[i].Bot: r.BotGrn, &out[i].Resource: r.Resource, &out[i].By: r.ByGrn} {
			if *at, err = parse(address); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// RoleTold implements seat.RightStore. The row is held while take runs,
// so a replica that was given the role meanwhile finds it left out. take
// waits for the organization's lock (orgfence.Counted), whose holder may
// want this row: takeWait ends that, and the role is taken a while later.
func (s *Store) RoleTold(ctx context.Context, role seat.Role, given bool, take func(context.Context) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return errorx.Wrap(err, "begin", errorx.KindUnavailable)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	of, err := q.RoleTold(ctx, role.Policy)
	taking, stop := context.WithTimeout(ctx, takeWait)
	defer stop()
	if errors.Is(err, pgx.ErrNoRows) {
		// Another replica told it, or the bot left.
		seated, err := q.InSeat(ctx, role.Bot.String())
		if err != nil {
			return pgxerr.Classify(err, "read whether the bot left", nil, nil)
		}
		if seated {
			return nil
		}
		return take(taking)
	}
	if err != nil {
		return pgxerr.Classify(err, "end the wait of a role", nil, nil)
	}
	if !given {
		if err := q.LeaveOut(ctx, db.LeaveOutParams{RequestID: of.RequestID, RightID: of.RightID}); err != nil {
			return pgxerr.Classify(err, "write what was left out", nil, nil)
		}
		if err := take(taking); err != nil {
			return err
		}
	}
	return pgxerr.Classify(tx.Commit(ctx), "commit", nil, nil)
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
