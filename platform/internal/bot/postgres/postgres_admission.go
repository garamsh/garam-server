package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/bot/postgres/db"
	"github.com/garamsh/garam-server/platform/internal/pgxtype"
	"github.com/garamsh/garam/lib/errorx"
	"github.com/garamsh/garam/lib/grn"
)

// Compile-time check that ExecutionStore satisfies bot.AdmissionStore.
var _ bot.AdmissionStore = (*ExecutionStore)(nil)

// admit writes a and answers the epoch the bot is assigned at: the
// one write every enrollment contract admits an identity through
// (ADR-0102 §Common bot enrollment). A new bot is written with its
// execution fenced in a.Lineage and its first assignment. A
// replacement moves the bot from exactly the assignment it expects,
// ends its activation and moves it to a.Lineage; exec is its execution
// row, which the caller holds, and nil where none was found. Either
// way no generation is active and no certificate of the bot admits
// anything until its lineage records one.
func admit(ctx context.Context, q *db.Queries, a bot.IdentityAdmission, exec *db.BotExecution, now pgtype.Timestamptz) (int32, error) {
	lineage := pgUUID(uuid.UUID(a.Lineage))
	if a.Replaces == nil {
		identity, err := bot.New(a.Bot, a.Org)
		if err != nil {
			return 0, err
		}
		if err := q.CreateManagedBot(ctx, db.CreateManagedBotParams{
			Grn: a.Bot.String(), OrgGrn: a.Org.String(), ProvisioningState: string(identity.ProvisioningState),
			RuntimeState: string(identity.RuntimeState), CreatedAt: now, Name: nameText(a.Name),
		}); err != nil {
			return 0, storageError(err, "create bot", nil, bot.ErrBotAlreadyExists)
		}
		if err := q.CreateFencedExecution(ctx, db.CreateFencedExecutionParams{
			BotGrn: a.Bot.String(), Lineage: lineage, UpdatedAt: now,
		}); err != nil {
			return 0, storageError(err, "create execution", nil, nil)
		}
		epoch, err := q.AssignFirst(ctx, db.AssignFirstParams{BotGrn: a.Bot.String(), AssigneeGrn: a.Assignee.String(), CreatedAt: now})
		return epoch, storageError(err, "assign", nil, nil)
	}
	if exec == nil {
		return 0, bot.ErrEnrollmentSuperseded
	}
	epoch, err := q.ReassignSupervisor(ctx, db.ReassignSupervisorParams{
		BotGrn: a.Bot.String(), AssigneeGrn: a.Assignee.String(), UpdatedAt: now,
		ExpectedAssigneeGrn: a.Replaces.Assignee.String(), ExpectedEpoch: int32(a.Replaces.Epoch),
	})
	if err != nil {
		return 0, storageError(err, "reassign", bot.ErrEnrollmentSuperseded, nil)
	}
	if exec.ActivationID.Valid {
		if err := end(ctx, q, exec.ActivationID, bot.EndReassigned, now.Time); err != nil {
			return 0, err
		}
	}
	if err := q.MoveLineage(ctx, db.MoveLineageParams{BotGrn: a.Bot.String(), Lineage: lineage, UpdatedAt: now}); err != nil {
		return 0, storageError(err, "move lineage", nil, nil)
	}
	return epoch, nil
}

// createManaged admits c's bot onto its controller and records c
// with the epoch admission assigned, in the caller's transaction.
func createManaged(ctx context.Context, q *db.Queries, c *bot.ManagedCreation, now pgtype.Timestamptz) error {
	epoch, err := admit(ctx, q, bot.IdentityAdmission{
		Bot: c.Bot, Org: grn.Org(c.Bot.Organization), Assignee: c.Controller, Lineage: c.Lineage,
		Name: c.Name,
	}, nil, now)
	if err != nil {
		return err
	}
	c.Epoch = int(epoch)
	return storageError(q.InsertManagedCreation(ctx, db.InsertManagedCreationParams{
		BotGrn:        c.Bot.String(),
		AudienceGrn:   c.Audience.String(),
		ControllerGrn: c.Controller.String(),
		RequestID:     string(c.RequestID),
		OperationRef:  c.OperationRef,
		Epoch:         epoch,
		Lineage:       pgUUID(uuid.UUID(c.Lineage)),
		CreatedAt:     now,
		Name:          nameText(c.Name),
	}), "record creation", nil, bot.ErrCreationConflict)
}

func (s *ExecutionStore) PrepareApproval(ctx context.Context, a bot.EnrollmentApproval) (*bot.EnrollmentApproval, bool, error) {
	params := db.InsertEnrollmentApprovalParams{
		ID:           pgUUID(uuid.UUID(a.ID)),
		OrgGrn:       a.Org.String(),
		RequestID:    string(a.Binding.RequestID),
		Placement:    string(a.Binding.Placement),
		AudienceGrn:  a.Audience.String(),
		AssigneeGrn:  a.Binding.Assignee.String(),
		OperationRef: a.Binding.OperationRef,
		CreatedAt:    pgxtype.Timestamptz(a.CreatedAt),
		Name:         nameText(a.Binding.Name),
	}
	if r := a.Binding.Replaces; r != nil {
		params.ReplacedBotGrn = pgtype.Text{String: r.Bot.String(), Valid: true}
		params.ExpectedAssigneeGrn = pgtype.Text{String: r.Assignee.String(), Valid: true}
		params.ExpectedEpoch = pgtype.Int4{Int32: int32(r.Epoch), Valid: true}
	}
	inserted, err := s.q.InsertEnrollmentApproval(ctx, params)
	if err != nil {
		return nil, false, storageError(err, "insert approval", nil, bot.ErrApprovalBindingConflict)
	}
	if inserted == 1 {
		return &a, true, nil
	}
	row, err := s.q.GetEnrollmentApprovalByRequest(ctx, db.GetEnrollmentApprovalByRequestParams{
		OrgGrn: a.Org.String(), RequestID: string(a.Binding.RequestID),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// The reference holds an approval under another request
		// identifier.
		return nil, false, bot.ErrApprovalBindingConflict
	}
	if err != nil {
		return nil, false, storageError(err, "read approval", nil, nil)
	}
	stored, err := approvalOf(ctx, s.q, row)
	return stored, false, err
}

func (s *ExecutionStore) GetApproval(ctx context.Context, org grn.GRN, id bot.ApprovalID) (*bot.EnrollmentApproval, error) {
	row, err := s.q.GetEnrollmentApproval(ctx, db.GetEnrollmentApprovalParams{OrgGrn: org.String(), ID: pgUUID(uuid.UUID(id))})
	if err != nil {
		return nil, storageError(err, "read approval", bot.ErrApprovalNotFound, nil)
	}
	return approvalOf(ctx, s.q, row)
}

func (s *ExecutionStore) Admit(ctx context.Context, id bot.ApprovalID, c bot.ManagedCreation) (*bot.ManagedCreation, bool, error) {
	var (
		out     *bot.ManagedCreation
		created bool
	)
	err := s.inExecutionTx(ctx, "admit bot", func(q *db.Queries) error {
		unlocked, err := q.GetEnrollmentApproval(ctx, db.GetEnrollmentApprovalParams{
			OrgGrn: grn.Org(c.Bot.Organization).String(), ID: pgUUID(uuid.UUID(id)),
		})
		if err != nil {
			return storageError(err, "read approval", bot.ErrApprovalNotFound, nil)
		}
		// A replacement's execution row comes before its approval: the
		// lock order every other writer of the bot takes (ADR-0080).
		var exec *db.BotExecution
		if unlocked.ReplacedBotGrn.Valid {
			row, err := q.LockExecution(ctx, unlocked.ReplacedBotGrn.String)
			switch {
			case err == nil:
				exec = &row
			case !errors.Is(err, pgx.ErrNoRows):
				return storageError(err, "lock execution", nil, nil)
			}
		}
		row, err := q.LockEnrollmentApproval(ctx, pgUUID(uuid.UUID(id)))
		if err != nil {
			return storageError(err, "lock approval", bot.ErrApprovalNotFound, nil)
		}
		if row.AdmittedAt.Valid {
			approval, err := approvalOf(ctx, q, row)
			if err != nil {
				return err
			}
			out = approval.Admitted
			return nil
		}
		now, err := q.Now(ctx)
		if err != nil {
			return storageError(err, "read clock", nil, nil)
		}
		if row.ReplacedBotGrn.Valid {
			if err := replaceManaged(ctx, q, row, exec, &c, now); err != nil {
				return err
			}
			out, created = &c, true
			return nil
		}
		if err := createManaged(ctx, q, &c, now); err != nil {
			if errors.Is(err, bot.ErrCreationConflict) {
				return bot.ErrApprovalSpent
			}
			return err
		}
		if err := q.SpendEnrollmentApproval(ctx, db.SpendEnrollmentApprovalParams{
			ID: row.ID, BotGrn: pgtype.Text{String: c.Bot.String(), Valid: true}, AdmittedAt: now,
		}); err != nil {
			return storageError(err, "spend approval", nil, nil)
		}
		out, created = &c, true
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return out, created, nil
}

// replaceManaged moves the bot a replacement approval names from
// exactly the assignment it expects onto c.Controller, in c.Lineage,
// through admit, and spends the approval with the epoch it wrote. exec
// is the bot's execution row, which the caller holds, and nil where
// none was found.
func replaceManaged(ctx context.Context, q *db.Queries, row db.BotEnrollmentApproval, exec *db.BotExecution, c *bot.ManagedCreation, now pgtype.Timestamptz) error {
	replaced, err := replacementOf(row)
	if err != nil {
		return err
	}
	if replaced.Bot != c.Bot {
		return errorx.New(errorx.KindInternal, "admit: the replacement names another bot")
	}
	epoch, err := admit(ctx, q, bot.IdentityAdmission{
		Bot: c.Bot, Org: grn.Org(c.Bot.Organization), Assignee: c.Controller, Lineage: c.Lineage,
		Replaces: replaced,
	}, exec, now)
	if errors.Is(err, bot.ErrEnrollmentSuperseded) {
		return bot.ErrAdmissionSuperseded
	}
	if err != nil {
		return err
	}
	c.Epoch = int(epoch)
	return storageError(q.SpendReplacementApproval(ctx, db.SpendReplacementApprovalParams{
		ID: row.ID, AdmittedEpoch: pgtype.Int4{Int32: epoch, Valid: true},
		AdmittedLineage: pgUUID(uuid.UUID(c.Lineage)), AdmittedAt: now,
	}), "spend approval", nil, nil)
}

func (s *ExecutionStore) GetReplacement(ctx context.Context, ref string) (*bot.ManagedCreation, error) {
	row, err := s.q.GetAdmittedReplacementByReference(ctx, ref)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, storageError(err, "read replacement", nil, nil)
	}
	approval, err := approvalOf(ctx, s.q, row)
	if err != nil {
		return nil, err
	}
	return approval.Admitted, nil
}

// nameText binds an optional name, NULL for none.
func nameText(n *bot.Name) pgtype.Text {
	if n == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: string(*n), Valid: true}
}

// storedName reads an optional name back, nil for NULL.
func storedName(t pgtype.Text) *bot.Name {
	if !t.Valid {
		return nil
	}
	n := bot.Name(t.String)
	return &n
}

// replacementOf reads the bot and assignment a stored approval
// replaces, nil for a new bot's.
func replacementOf(row db.BotEnrollmentApproval) (*bot.Replacement, error) {
	if !row.ReplacedBotGrn.Valid {
		return nil, nil
	}
	replaced, err := grn.Parse(row.ReplacedBotGrn.String)
	if err != nil {
		return nil, errorx.Wrap(err, "stored approval replaced bot", errorx.KindInternal)
	}
	expected, err := grn.Parse(row.ExpectedAssigneeGrn.String)
	if err != nil {
		return nil, errorx.Wrap(err, "stored approval expected assignee", errorx.KindInternal)
	}
	return &bot.Replacement{Bot: replaced, Assignee: expected, Epoch: int(row.ExpectedEpoch.Int32)}, nil
}

// approvalOf reads a stored approval back, with what it admitted once
// it is spent. A value that no longer parses is data corruption, hence
// internal.
func approvalOf(ctx context.Context, q *db.Queries, row db.BotEnrollmentApproval) (*bot.EnrollmentApproval, error) {
	org, err := grn.Parse(row.OrgGrn)
	if err != nil {
		return nil, errorx.Wrap(err, "stored approval org", errorx.KindInternal)
	}
	audience, err := grn.Parse(row.AudienceGrn)
	if err != nil {
		return nil, errorx.Wrap(err, "stored approval audience", errorx.KindInternal)
	}
	assignee, err := grn.Parse(row.AssigneeGrn)
	if err != nil {
		return nil, errorx.Wrap(err, "stored approval assignee", errorx.KindInternal)
	}
	placement, err := bot.ParsePlacement(row.Placement)
	if err != nil {
		return nil, errorx.Wrap(err, "stored approval placement", errorx.KindInternal)
	}
	replaced, err := replacementOf(row)
	if err != nil {
		return nil, err
	}
	a := &bot.EnrollmentApproval{
		ID: bot.ApprovalID(row.ID.Bytes), Org: org, Audience: audience,
		Binding: bot.EnrollmentBinding{
			RequestID: bot.RequestID(row.RequestID), Placement: placement, Assignee: assignee,
			OperationRef: row.OperationRef, Replaces: replaced, Name: storedName(row.Name),
		},
		CreatedAt: row.CreatedAt.Time,
	}
	if row.AdmittedEpoch.Valid {
		a.Admitted = &bot.ManagedCreation{
			Bot: replaced.Bot, Audience: audience, Controller: assignee,
			RequestID: bot.RequestID(row.RequestID), OperationRef: row.OperationRef,
			Epoch: int(row.AdmittedEpoch.Int32), Lineage: bot.Lineage(row.AdmittedLineage.Bytes),
		}
	}
	if row.BotGrn.Valid {
		creation, err := q.GetManagedCreation(ctx, row.BotGrn.String)
		if err != nil {
			return nil, storageError(err, "read admitted creation", nil, nil)
		}
		if a.Admitted, err = creationOf(creation); err != nil {
			return nil, err
		}
	}
	return a, nil
}
