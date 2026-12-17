package postgres

import (
	"bytes"
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/bot/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam/lib/grn"
)

func (s *ExecutionStore) Activate(ctx context.Context, req bot.ActivationRequest) (*bot.Activation, bool, error) {
	var (
		out     *bot.Activation
		created bool
	)
	err := s.inExecutionTx(ctx, "activate", func(q *db.Queries) error {
		exec, err := lockExecution(ctx, q, req.Bot)
		if err != nil {
			return err
		}
		epoch, now, err := recheck(ctx, q, req.Bot, req.Authority)
		if err != nil {
			return err
		}
		if epoch != req.Epoch {
			return bot.ErrStaleEpoch
		}
		current, err := q.CredentialCurrent(ctx, credentialParams(req.Bot, req.Credential))
		if err != nil {
			return storageError(err, "credential current", nil, nil)
		}
		if !current {
			return bot.ErrCredentialFenced
		}
		prior, err := q.GetActivationByRequest(ctx, db.GetActivationByRequestParams{
			BotGrn: req.Bot.String(), RequestID: string(req.RequestID),
		})
		switch {
		case err == nil:
			out, err = remint(ctx, q, req, prior, now)
			return err
		case !errors.Is(err, pgx.ErrNoRows):
			return storageError(err, "read activation", nil, nil)
		}
		if exec.LatestActivationID != optionalUUID((*uuid.UUID)(req.Replaces)) {
			return bot.ErrActivationStale
		}
		// A managed creation's first generation starts on a reference,
		// and a later one may restart without (ADR-0078). Any other
		// bot's first rests on what admitted it, which the authority
		// checked; a standalone bot's was its supervisor's approval
		// (ADR-0082), and no supervisor authenticates since garam
		// ADR-0337.
		if req.OperationRef == nil && !exec.LatestActivationID.Valid {
			managed, err := q.IsManagedCreation(ctx, req.Bot.String())
			if err != nil {
				return storageError(err, "read managed creation", nil, nil)
			}
			if managed {
				return bot.ErrActivationIntentRequired
			}
		}
		row, err := q.InsertActivation(ctx, db.InsertActivationParams{
			ID:                   pgUUID(uuid.New()),
			BotGrn:               req.Bot.String(),
			RequestID:            string(req.RequestID),
			Generation:           string(req.Generation),
			Epoch:                int32(epoch),
			Lineage:              exec.Lineage,
			AudienceGrn:          req.Audience.String(),
			GrantID:              req.GrantID,
			OperationRef:         optionalText(req.OperationRef),
			ReplacesActivationID: optionalUUID((*uuid.UUID)(req.Replaces)),
			CreatedAt:            pgxtype.Timestamptz(now),
		})
		if err != nil {
			return storageError(err, "insert activation", nil, bot.ErrGenerationUsed)
		}
		if exec.ActivationID.Valid {
			if err := end(ctx, q, exec.ActivationID, bot.EndSuperseded, now); err != nil {
				return err
			}
		}
		if err := q.InstallActivation(ctx, db.InstallActivationParams{
			BotGrn:       req.Bot.String(),
			ActivationID: row.ID,
			TokenHash:    req.TokenHash[:],
			UpdatedAt:    pgxtype.Timestamptz(now),
		}); err != nil {
			return storageError(err, "install activation", nil, nil)
		}
		out, created = activationOf(req.Bot, row), true
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return out, created, nil
}

// remint answers a retried activation. The same request while its
// activation is current replaces the token and raises its version;
// anything else under that request identifier is refused, so an ended
// activation is never revived.
func remint(ctx context.Context, q *db.Queries, req bot.ActivationRequest, prior db.BotActivation, now time.Time) (*bot.Activation, error) {
	if !sameRequest(prior, req) {
		return nil, bot.ErrActivationConflict
	}
	if prior.EndedReason.Valid {
		return nil, bot.ErrActivationEnded
	}
	row, err := q.RemintActivation(ctx, prior.ID)
	if err != nil {
		return nil, storageError(err, "remint activation", nil, nil)
	}
	if err := q.ReplaceToken(ctx, db.ReplaceTokenParams{
		BotGrn: req.Bot.String(), TokenHash: req.TokenHash[:], UpdatedAt: pgxtype.Timestamptz(now),
	}); err != nil {
		return nil, storageError(err, "replace token", nil, nil)
	}
	return activationOf(req.Bot, row), nil
}

// sameRequest compares everything a request binds. The certificate is
// not part of it: a retry may present a renewed one, which the fence
// checks again regardless.
func sameRequest(prior db.BotActivation, req bot.ActivationRequest) bool {
	return prior.Generation == string(req.Generation) &&
		int(prior.Epoch) == req.Epoch &&
		prior.ReplacesActivationID == optionalUUID((*uuid.UUID)(req.Replaces)) &&
		prior.AudienceGrn == req.Audience.String() &&
		prior.GrantID == req.GrantID &&
		prior.OperationRef == optionalText(req.OperationRef)
}

func end(ctx context.Context, q *db.Queries, id pgtype.UUID, reason bot.EndReason, now time.Time) error {
	err := q.EndActivation(ctx, db.EndActivationParams{
		ID:          id,
		EndedReason: pgtype.Text{String: string(reason), Valid: true},
		EndedAt:     pgxtype.Timestamptz(now),
	})
	return storageError(err, "end activation", nil, nil)
}

func (s *ExecutionStore) Deactivate(ctx context.Context, botGRN grn.GRN, id bot.ActivationID, authority bot.Lifecycle) (bool, error) {
	var ended bool
	err := s.inExecutionTx(ctx, "deactivate", func(q *db.Queries) error {
		exec, err := lockExecution(ctx, q, botGRN)
		if err != nil {
			return err
		}
		_, now, err := recheck(ctx, q, botGRN, authority)
		if err != nil {
			return err
		}
		target := pgUUID(uuid.UUID(id))
		if _, err := q.GetActivation(ctx, db.GetActivationParams{BotGrn: botGRN.String(), ID: target}); err != nil {
			return storageError(err, "read activation", bot.ErrActivationNotFound, nil)
		}
		if exec.ActivationID != target {
			return nil
		}
		if err := end(ctx, q, target, bot.EndDeactivated, now); err != nil {
			return err
		}
		if err := q.ClearActivation(ctx, db.ClearActivationParams{BotGrn: botGRN.String(), UpdatedAt: pgxtype.Timestamptz(now)}); err != nil {
			return storageError(err, "clear activation", nil, nil)
		}
		ended = true
		return nil
	})
	return ended, err
}

func (s *ExecutionStore) Recover(ctx context.Context, req bot.RecoveryRequest) (*bot.Recovery, error) {
	var out *bot.Recovery
	err := s.inExecutionTx(ctx, "recover", func(q *db.Queries) error {
		exec, err := lockExecution(ctx, q, req.Bot)
		if err != nil {
			return err
		}
		epoch, now, err := recheck(ctx, q, req.Bot, req.Authority)
		if err != nil {
			return err
		}
		if epoch != req.Epoch {
			return bot.ErrStaleEpoch
		}
		if !now.Before(req.TokenExpiresAt) {
			return bot.ErrAuthorityExpired
		}
		prior, err := q.GetRecovery(ctx, db.GetRecoveryParams{BotGrn: req.Bot.String(), RequestID: string(req.RequestID)})
		switch {
		case err == nil:
			if prior.OperationRef != req.OperationRef || !bytes.Equal(prior.BodySha256, req.BodySHA256[:]) {
				return bot.ErrRecoveryConflict
			}
			out = recoveryOf(prior)
			return nil
		case !errors.Is(err, pgx.ErrNoRows):
			return storageError(err, "read recovery", nil, nil)
		}
		// A recovery signs nothing: it only moves the lineage, and the
		// assignee mints tokens in the new one (ADR-0100).
		lineage := pgUUID(uuid.UUID(req.Lineage))
		if err := q.InsertRecovery(ctx, db.InsertRecoveryParams{
			BotGrn:       req.Bot.String(),
			RequestID:    string(req.RequestID),
			OperationRef: req.OperationRef,
			BodySha256:   req.BodySHA256[:],
			Lineage:      lineage,
			CreatedAt:    pgxtype.Timestamptz(now),
		}); err != nil {
			return storageError(err, "insert recovery", nil, bot.ErrRecoveryConflict)
		}
		if exec.ActivationID.Valid {
			if err := end(ctx, q, exec.ActivationID, bot.EndRecovered, now); err != nil {
				return err
			}
		}
		if err := q.MoveLineage(ctx, db.MoveLineageParams{BotGrn: req.Bot.String(), Lineage: lineage, UpdatedAt: pgxtype.Timestamptz(now)}); err != nil {
			return storageError(err, "move lineage", nil, nil)
		}
		out = &bot.Recovery{Lineage: req.Lineage}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *ExecutionStore) GetRecovery(ctx context.Context, botGRN grn.GRN, requestID bot.RequestID) (*bot.Recovery, error) {
	row, err := s.q.GetRecovery(ctx, db.GetRecoveryParams{BotGrn: botGRN.String(), RequestID: string(requestID)})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, storageError(err, "read recovery", nil, nil)
	}
	return recoveryOf(row), nil
}

// recoveryOf reads a recorded recovery.
func recoveryOf(row db.BotRecovery) *bot.Recovery {
	return &bot.Recovery{Lineage: bot.Lineage(row.Lineage.Bytes)}
}

func activationOf(botGRN grn.GRN, row db.BotActivation) *bot.Activation {
	a := &bot.Activation{
		ID:           bot.ActivationID(row.ID.Bytes),
		Bot:          botGRN,
		Generation:   bot.Generation(row.Generation),
		Epoch:        int(row.Epoch),
		Lineage:      lineageOf(row.Lineage),
		TokenVersion: row.TokenVersion,
	}
	if row.EndedReason.Valid {
		reason := bot.EndReason(row.EndedReason.String)
		a.Ended = &reason
	}
	return a
}
