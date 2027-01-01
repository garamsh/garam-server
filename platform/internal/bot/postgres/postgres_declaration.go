package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"go.opentelemetry.io/otel/propagation"

	"github.com/garamsh/garam-server/platform/internal/app"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/bot/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/botlook"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/outside"
	"github.com/garamsh/garam-server/platform/internal/pglisten"
	"github.com/garamsh/garam-server/platform/internal/pgxerr"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam-server/platform/internal/seal"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// DeclarationChannel is the LISTEN/NOTIFY channel a declaration write
// announces its record on, when its transaction commits; queries.sql's
// NotifyDeclarations names it too.
const DeclarationChannel = "garam_bot_declarations"

// identifierDeclared is the kind of a declared bot's identifier in
// bot_identifiers.
const identifierDeclared = "declared"

// identifierHeld reports whether err is a write refused because another
// bot of the organization has or had the identifier.
func identifierHeld(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.ConstraintName == "bot_identifiers_pkey"
}

// Compile-time check that Store keeps declarations.
var _ bot.DeclarationStore = (*Store)(nil)

// Declare places asked on g under id in one transaction holding the
// organization and g's row. Each of admits is asked of the object id
// holds there, nil for a new one, and the first that refuses refuses the
// write.
func (s *Store) Declare(ctx context.Context, g grn.GRN, id string, asked bot.DeclaredObject,
	admits ...func(held json.RawMessage) error) (bot.Declaration, bool, error) {
	var (
		out     bot.Declaration
		created bool
	)
	err := s.declaring(ctx, g, app.ErrInstanceNotFound, func(q *db.Queries, keys seal.Keys, now time.Time) error {
		created = false
		// The key is asked for before admits are, which a run for its sake
		// would ask again.
		if keys.SealsWords() {
			if _, err := keys.Write(ctx, seal.Owner{GRN: grn.Org(g.Organization).String()}); err != nil {
				return err
			}
		}
		generation := int64(1)
		current, err := q.GetDeclarationForWrite(ctx, id)
		own := err == nil && current.InstanceGrn == g.String()
		switch {
		case !own && (err == nil || errors.Is(err, pgx.ErrNoRows)) && strings.HasPrefix(id, registration.IdentifierPrefix):
			return bot.ErrDeclarationIDReserved
		case err == nil && !own:
			return bot.ErrDeclarationTaken
		case err == nil && current.Tombstoned:
			return bot.ErrDeclarationTombstoned
		case err == nil:
			// One identifier names one bot of the organization, and a
			// declaration may be stored under another's.
			kind, err := q.GetBotIdentifierKind(ctx, bot.BotGRN(g.Organization, id).String())
			if err != nil {
				return pgxerr.Classify(err, "read bot identifier", nil, nil)
			}
			if kind != identifierDeclared {
				return bot.ErrDeclarationTaken
			}
			generation = current.Generation + 1
		case errors.Is(err, pgx.ErrNoRows):
			// An identifier no declaration holds was placed on a record
			// since deleted, or is new. It may still name another bot
			// of the organization, whose identifier space a declared
			// bot shares (ADR-0189 decision 1); the write takes it and
			// is refused there.
			reserved, err := q.ReserveDeclarationID(ctx, id)
			if err != nil {
				return pgxerr.Classify(err, "reserve declaration id", nil, nil)
			}
			if reserved == 0 {
				return bot.ErrDeclarationTaken
			}
			created = true
		default:
			return pgxerr.Classify(err, "get declaration", nil, nil)
		}
		var was json.RawMessage
		if !created {
			if was, err = object(ctx, keys, current); err != nil {
				return err
			}
		}
		for _, admit := range admits {
			if err := admit(was); err != nil {
				return err
			}
		}
		held, err := q.ReportHolds(ctx, db.ReportHoldsParams{InstanceGrn: g.String(),
			Kind: asked.Kind(), Namespace: asked.Namespace(), Name: asked.Name()})
		if err != nil {
			return pgxerr.Classify(err, "read report", nil, nil)
		}
		if held {
			return bot.ErrDeclaredObjectHeld
		}
		kept, err := keep(ctx, q, keys, g, id, asked.JSON())
		if err != nil {
			return err
		}
		row, err := write(ctx, q, g, db.WriteDeclarationParams{
			ID: id, InstanceGrn: g.String(), Generation: generation,
			Kind: asked.Kind(), Namespace: asked.Namespace(), Name: asked.Name(),
			Object: kept.Plain, ObjectSealed: kept.Sealed, KeyVersion: kept.Version, WrittenAt: pgxtype.Timestamptz(now), Traceparent: traceparentOf(ctx),
		}, bot.OpApply, now)
		if err != nil {
			return err
		}
		out, err = storedDeclaration(ctx, keys, row)
		return err
	})
	return out, created, err
}

// Tombstone deletes g's live declaration id by a change at its next
// generation, in one transaction holding the organization and g's row.
func (s *Store) Tombstone(ctx context.Context, g grn.GRN, id string) (bot.Declaration, error) {
	var out bot.Declaration
	err := s.declaring(ctx, g, bot.ErrDeclarationNotFound, func(q *db.Queries, keys seal.Keys, now time.Time) error {
		row, err := s.tombstone(ctx, q, g, id, now)
		if err != nil {
			return err
		}
		out, err = storedDeclaration(ctx, keys, row)
		return err
	})
	return out, err
}

func (s *Store) tombstone(ctx context.Context, q *db.Queries, g grn.GRN, id string, now time.Time) (db.BotDeclaration, error) {
	current, err := q.GetDeclarationForWrite(ctx, id)
	if err != nil {
		return db.BotDeclaration{}, pgxerr.Classify(err, "get declaration", bot.ErrDeclarationNotFound, nil)
	}
	if current.InstanceGrn != g.String() || current.Tombstoned {
		return db.BotDeclaration{}, bot.ErrDeclarationNotFound
	}
	return write(ctx, q, g, db.WriteDeclarationParams{
		ID: id, InstanceGrn: g.String(), Generation: current.Generation + 1,
		Kind: current.Kind, Namespace: current.Namespace, Name: current.Name,
		Tombstoned: true, WrittenAt: pgxtype.Timestamptz(now),
	}, bot.OpDelete, now)
}

// TombstoneAll implements bot.DeclarationStore.
func (s *Store) TombstoneAll(ctx context.Context, g grn.GRN) error {
	return s.declaring(ctx, g, app.ErrInstanceNotFound, func(q *db.Queries, keys seal.Keys, now time.Time) error {
		ids, err := q.ListLiveDeclarationIDs(ctx, g.String())
		if err != nil {
			return pgxerr.Classify(err, "list live declarations", nil, nil)
		}
		for _, id := range ids {
			if _, err := s.tombstone(ctx, q, g, id, now); err != nil {
				return err
			}
		}
		return nil
	})
}

// PlacesRunning implements bot.DeclarationStore.
func (s *Store) PlacesRunning(ctx context.Context, orgGRN grn.GRN) ([]bot.RunningPlace, error) {
	rows, err := s.q.ListPlacesRunning(ctx, db.ListPlacesRunningParams{
		OrgGrn: orgGRN.String(), IntervalSeconds: bot.DefaultContactInterval.Seconds(),
		GraceSeconds: bot.ContactGrace.Seconds(), SlowSeconds: bot.RemovalSlowAfter.Seconds(),
	})
	if err != nil {
		return nil, pgxerr.Classify(err, "list places that run declarations", nil, nil)
	}
	out := make([]bot.RunningPlace, 0, len(rows))
	for _, r := range rows {
		g, err := storedGRN(r.Grn)
		if err != nil {
			return nil, err
		}
		out = append(out, bot.RunningPlace{Instance: g, Name: r.Name, Bots: int(r.Bots), Declared: r.Declared, Reachable: r.Reachable})
	}
	return out, nil
}

// write draws g's next position, stores the declaration at it, appends
// its change, purges what is past retention and announces g, all in
// q's transaction.
func write(ctx context.Context, q *db.Queries, g grn.GRN, d db.WriteDeclarationParams, op string, now time.Time) (db.BotDeclaration, error) {
	seq, err := q.AdvanceDeclarationHead(ctx, g.String())
	if err != nil {
		return db.BotDeclaration{}, pgxerr.Classify(err, "advance declaration head", nil, nil)
	}
	d.LastSeq = seq
	row, err := q.WriteDeclaration(ctx, d)
	if identifierHeld(err) {
		return db.BotDeclaration{}, bot.ErrDeclarationTaken
	}
	if err != nil {
		return db.BotDeclaration{}, pgxerr.Classify(err, "write declaration", nil, bot.ErrDeclaredObjectTaken)
	}
	if err := q.AppendDeclarationChange(ctx, db.AppendDeclarationChangeParams{
		InstanceGrn: g.String(), Seq: seq, Op: op, DeclarationID: d.ID,
		Generation: d.Generation, Object: d.Object, ObjectSealed: d.ObjectSealed, KeyVersion: d.KeyVersion, WrittenAt: d.WrittenAt, Traceparent: d.Traceparent,
	}); err != nil {
		return db.BotDeclaration{}, pgxerr.Classify(err, "append declaration change", nil, nil)
	}
	if err := q.PurgeDeclarationChanges(ctx, db.PurgeDeclarationChangesParams{
		InstanceGrn: g.String(), Before: pgxtype.Timestamptz(now.Add(-bot.ChangeRetention)),
	}); err != nil {
		return db.BotDeclaration{}, pgxerr.Classify(err, "purge declaration changes", nil, nil)
	}
	if d.Tombstoned || d.Kind != bot.BotKind {
		// The bot it placed is gone, so the tokens minted for it go too.
		if err := q.DeleteDeclarationBotTokens(ctx, d.ID); err != nil {
			return db.BotDeclaration{}, pgxerr.Classify(err, "delete declaration bot tokens", nil, nil)
		}
	}
	if err := q.NotifyDeclarations(ctx, g.String()); err != nil {
		return db.BotDeclaration{}, pgxerr.Classify(err, "announce declarations", nil, nil)
	}
	return row, nil
}

// GetDeclaration reads g's live declaration id.
func (s *Store) GetDeclaration(ctx context.Context, g grn.GRN, id string) (bot.Declaration, error) {
	var out bot.Declaration
	err := s.keys.WithSpaceKeys(ctx, "get declaration", func(tx pgx.Tx, keys seal.Keys) error {
		row, err := s.q.WithTx(tx).GetLiveDeclaration(ctx, db.GetLiveDeclarationParams{InstanceGrn: g.String(), ID: id})
		if err != nil {
			return pgxerr.Classify(err, "get declaration", bot.ErrDeclarationNotFound, nil)
		}
		out, err = storedDeclaration(ctx, keys, row)
		return err
	})
	return out, err
}

// PlaceOfDeclaredBot reads the instance orgGRN's declared bot is on.
func (s *Store) PlaceOfDeclaredBot(ctx context.Context, orgGRN, g grn.GRN) (grn.GRN, error) {
	place, err := s.q.GetDeclaredBotPlace(ctx, db.GetDeclaredBotPlaceParams{OrgGrn: orgGRN.String(), Grn: g.String()})
	if err != nil {
		return grn.GRN{}, pgxerr.Classify(err, "get a declared bot's instance", bot.ErrDeclarationNotFound, nil)
	}
	parsed, err := grn.Parse(place)
	return parsed, errorx.Wrap(err, "a declared bot's instance", errorx.KindInternal)
}

// SetDeclaredBotLook writes the look of a declared bot.
func (s *Store) SetDeclaredBotLook(ctx context.Context, orgGRN, g grn.GRN, look botlook.Look) error {
	column, err := look.Column()
	if err != nil {
		return err
	}
	err = s.q.PutDeclaredBotLook(ctx, db.PutDeclaredBotLookParams{Grn: g.String(), OrgGrn: orgGRN.String(), Look: column})
	return pgxerr.Classify(err, "set a declared bot's look", nil, nil)
}

// ListDeclarations reads g's live declarations, or
// app.ErrInstanceNotFound.
func (s *Store) ListDeclarations(ctx context.Context, g grn.GRN) ([]bot.Declaration, error) {
	var out []bot.Declaration
	err := s.keys.WithSpaceKeys(ctx, "list declarations", func(tx pgx.Tx, keys seal.Keys) error {
		q := s.q.WithTx(tx)
		if _, err := q.InstanceExists(ctx, g.String()); err != nil {
			return pgxerr.Classify(err, "get instance", app.ErrInstanceNotFound, nil)
		}
		rows, err := q.ListLiveDeclarations(ctx, g.String())
		if err != nil {
			return pgxerr.Classify(err, "list declarations", nil, nil)
		}
		out = make([]bot.Declaration, len(rows))
		for i, row := range rows {
			if out[i], err = storedDeclaration(ctx, keys, row); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// DeclarationPage reads g's position and the page after after in one
// repeatable-read snapshot, so the page and its cursor agree.
func (s *Store) DeclarationPage(ctx context.Context, g grn.GRN, after *string, size int) (bot.Page, error) {
	var out bot.Page
	// Nothing is written, and naming who writes would end what may set the
	// transaction's isolation.
	ctx = outside.WithWriter(ctx)
	err := s.keys.WithSpaceKeys(ctx, "read a page of declarations", func(tx pgx.Tx, keys seal.Keys) error {
		if _, err := tx.Exec(ctx, `SET TRANSACTION ISOLATION LEVEL REPEATABLE READ, READ ONLY`); err != nil {
			return pgxerr.Classify(err, "read a page of declarations", nil, nil)
		}
		var err error
		out, err = s.page(ctx, s.q.WithTx(tx), keys, g, after, size)
		return err
	})
	return out, err
}

func (s *Store) page(ctx context.Context, q *db.Queries, keys seal.Keys, g grn.GRN, after *string, size int) (bot.Page, error) {
	position, err := q.GetDeclarationPosition(ctx, g.String())
	if err != nil {
		return bot.Page{}, pgxerr.Classify(err, "get declaration position", app.ErrInstanceNotFound, nil)
	}
	at, err := bot.ParseCursor(after, bot.Position{Head: position.Head, PurgedThrough: position.PurgedThrough})
	if err != nil {
		return bot.Page{}, err
	}
	// One row past the page tells whether more remain.
	maxRows := int32(size + 1)
	var page bot.Page
	if at.Full {
		rows, err := q.ListLiveDeclarationsAfter(ctx, db.ListLiveDeclarationsAfterParams{
			InstanceGrn: g.String(), After: at.LastSent, MaxRows: maxRows})
		if err != nil {
			return bot.Page{}, pgxerr.Classify(err, "list declarations", nil, nil)
		}
		live := make([]bot.Entry, 0, len(rows))
		for _, r := range rows {
			// A connector takes down what a full set leaves out, so one that
			// does not open ends the page.
			held, err := object(ctx, keys, r)
			if err != nil {
				return bot.Page{}, err
			}
			live = append(live, bot.Entry{Seq: r.LastSeq, Change: bot.Change{
				Op: bot.OpApply, ID: r.ID, Generation: r.Generation, Traceparent: r.Traceparent.String, Object: held}})
		}
		page = bot.FullPage(at, live, size)
	} else {
		rows, err := q.ListDeclarationChangesAfter(ctx, db.ListDeclarationChangesAfterParams{
			InstanceGrn: g.String(), After: at.LastSent, MaxRows: maxRows})
		if err != nil {
			return bot.Page{}, pgxerr.Classify(err, "list declaration changes", nil, nil)
		}
		kept := make([]KeptObject, len(rows))
		for i, r := range rows {
			kept[i] = KeptObject{Instance: r.InstanceGrn, ID: r.DeclarationID, Plain: r.Object, Sealed: r.ObjectSealed, Version: r.KeyVersion}
		}
		objects, err := Opened(ctx, keys, kept...)
		if err != nil {
			return bot.Page{}, err
		}
		entries := make([]bot.Entry, 0, len(rows))
		for i, r := range rows {
			if objects[i].Unreadable {
				later, err := q.DeclarationChangesLater(ctx, db.DeclarationChangesLaterParams{InstanceGrn: r.InstanceGrn, DeclarationID: r.DeclarationID, Seq: r.Seq})
				if err != nil {
					return bot.Page{}, pgxerr.Classify(err, "read a later declaration change", nil, nil)
				}
				// The declaration itself may open where its copy here does
				// not, and a full set has it.
				if !later {
					return bot.Page{}, bot.ErrCursorExpired
				}
			}
			entries = append(entries, bot.Entry{Seq: r.Seq, Passed: objects[i].Unreadable, Change: bot.Change{
				Op: r.Op, ID: r.DeclarationID, Generation: r.Generation, Traceparent: r.Traceparent.String, Object: objects[i].JSON}})
		}
		page = bot.LogPage(at, entries, size)
	}
	place, err := q.GetDeclarationPlace(ctx, g.String())
	if err != nil {
		return bot.Page{}, pgxerr.Classify(err, "get declaration place", app.ErrInstanceNotFound, nil)
	}
	page.Place = bot.Place{Organization: place.Organization, Cluster: place.Cluster}
	// Read in the page's snapshot, so what is handed out is the setting
	// the cursor's position knows.
	reach := bot.Reach{Listed: place.BotInternet == org.BotInternetListed, Hosts: place.BotHosts, Own: s.ownHosts}
	for i := range page.Changes {
		if page.Changes[i].Object, err = reach.HandOut(page.Changes[i].Object); err != nil {
			return bot.Page{}, err
		}
	}
	return page, nil
}

// storedDeclaration parses a declaration row. Its object was admitted
// when written, so one that no longer parses is the database's fault.
func storedDeclaration(ctx context.Context, keys seal.Keys, row db.BotDeclaration) (bot.Declaration, error) {
	g, err := storedGRN(row.InstanceGrn)
	if err != nil {
		return bot.Declaration{}, err
	}
	d := bot.Declaration{ID: row.ID, Instance: g, Generation: row.Generation, Tombstoned: row.Tombstoned,
		CreatedAt: row.CreatedAt.Time.UTC(), UpdatedAt: row.UpdatedAt.Time.UTC()}
	if !row.Tombstoned {
		held, err := object(ctx, keys, row)
		if err != nil {
			return bot.Declaration{}, err
		}
		d.Object, err = bot.ParseDeclaredObject(held)
		if err != nil {
			return bot.Declaration{}, errorx.Wrap(err, "stored declaration "+row.ID, errorx.KindInternal)
		}
	}
	return d, nil
}

// DeclarationsListening is the channel on which a declaration write
// announces its record, from any process, waking wakes' polls. A write
// announced while nothing listened is read at the poll's next recheck.
func DeclarationsListening(wakes *bot.Wakes) pglisten.Channel {
	return waking(DeclarationChannel, storedGRN, wakes)
}

// AvailabilityListening wakes wakes' polls on each bot a change of its
// availability announces, as DeclarationsListening does for a record.
func AvailabilityListening(wakes *bot.Wakes) pglisten.Channel {
	return waking(AvailabilityChannel, grn.Parse, wakes)
}

// ListenDeclarations hears DeclarationsListening alone until ctx is
// done.
func ListenDeclarations(ctx context.Context, s *Store, wakes *bot.Wakes) error {
	return pglisten.Listen(ctx, s.pool, DeclarationsListening(wakes))
}

// ListenAvailability hears AvailabilityListening alone until ctx is
// done.
func ListenAvailability(ctx context.Context, s *Store, wakes *bot.Wakes) error {
	return pglisten.Listen(ctx, s.pool, AvailabilityListening(wakes))
}

func waking(channel string, parse func(string) (grn.GRN, error), wakes *bot.Wakes) pglisten.Channel {
	return pglisten.Channel{
		Name: channel,
		Notified: func(_ context.Context, payload string) error {
			g, err := parse(payload)
			if err != nil {
				return err
			}
			wakes.Wake(g)
			return nil
		},
	}
}

// traceparentOf is the W3C traceparent of the span ctx carries, NULL
// where it carries none: the trace a declaration written under ctx is
// answered with (garam ADR-0339, DECL-18).
func traceparentOf(ctx context.Context) pgtype.Text {
	carrier := propagation.MapCarrier{}
	propagation.TraceContext{}.Inject(ctx, carrier)
	value := carrier.Get("traceparent")
	return pgtype.Text{String: value, Valid: value != ""}
}
