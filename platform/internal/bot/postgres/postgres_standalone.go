package postgres

import (
	"bytes"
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

// Compile-time check that ExecutionStore satisfies bot.StandaloneStore.
var _ bot.StandaloneStore = (*ExecutionStore)(nil)

func (s *ExecutionStore) Approve(ctx context.Context, e bot.Enrollment) (*bot.Enrollment, bool, error) {
	params := db.InsertEnrollmentParams{
		ID:            pgUUID(uuid.UUID(e.ID)),
		OrgGrn:        e.Org.String(),
		Placement:     string(e.Placement),
		BotGrn:        e.Bot.String(),
		SupervisorGrn: e.Supervisor.String(),
		HostName:      string(e.HostName),
		RequestID:     string(e.RequestID),
		ApprovedBy:    e.ApprovedBy.String(),
		SecretSha256:  e.SecretSHA256[:],
		ExpiresAt:     pgxtype.Timestamptz(e.ExpiresAt),
		CreatedAt:     pgxtype.Timestamptz(e.CreatedAt),
	}
	if r := e.Replaces; r != nil {
		params.ExpectedAssigneeGrn = pgtype.Text{String: r.Assignee.String(), Valid: true}
		params.ExpectedEpoch = pgtype.Int4{Int32: int32(r.Epoch), Valid: true}
	}
	if e.BotRequest != "" {
		id, err := uuid.Parse(e.BotRequest)
		if err != nil {
			return nil, false, bot.ErrNotHostable
		}
		params.BotRequestID = pgUUID(id)
	}
	inserted, err := s.q.InsertEnrollment(ctx, params)
	if err != nil {
		return nil, false, storageError(err, "insert enrollment", nil, bot.ErrEnrollmentConflict)
	}
	if inserted == 1 {
		return &e, true, nil
	}
	row, err := s.q.GetEnrollmentByRequest(ctx, db.GetEnrollmentByRequestParams{OrgGrn: e.Org.String(), RequestID: string(e.RequestID)})
	if err != nil {
		return nil, false, storageError(err, "read enrollment", nil, nil)
	}
	stored, err := enrollmentOf(row)
	return stored, false, err
}

func (s *ExecutionStore) GetEnrollment(ctx context.Context, org grn.GRN, id bot.EnrollmentID) (*bot.Enrollment, error) {
	row, err := s.q.GetEnrollment(ctx, db.GetEnrollmentParams{OrgGrn: org.String(), ID: pgUUID(uuid.UUID(id))})
	if err != nil {
		return nil, storageError(err, "read enrollment", bot.ErrEnrollmentNotFound, nil)
	}
	return enrollmentOf(row)
}

func (s *ExecutionStore) GetEnrollmentBySecret(ctx context.Context, secretSHA256 [32]byte) (*bot.Enrollment, error) {
	row, err := s.q.GetEnrollmentBySecret(ctx, secretSHA256[:])
	if err != nil {
		return nil, storageError(err, "read enrollment", bot.ErrBootstrapRefused, nil)
	}
	return enrollmentOf(row)
}

func (s *ExecutionStore) Withdraw(ctx context.Context, org grn.GRN, id bot.EnrollmentID) error {
	return s.inExecutionTx(ctx, "withdraw enrollment", func(q *db.Queries) error {
		row, err := q.LockEnrollment(ctx, pgUUID(uuid.UUID(id)))
		if err != nil || row.OrgGrn != org.String() {
			return storageError(orNoRows(err), "lock enrollment", bot.ErrEnrollmentNotFound, nil)
		}
		if row.ConsumedAt.Valid {
			return bot.ErrEnrollmentConflict
		}
		now, err := q.Now(ctx)
		if err != nil {
			return storageError(err, "read clock", nil, nil)
		}
		return storageError(q.WithdrawEnrollment(ctx, db.WithdrawEnrollmentParams{ID: row.ID, WithdrawnAt: now}),
			"withdraw enrollment", nil, nil)
	})
}

func (s *ExecutionStore) Enroll(ctx context.Context, req bot.EnrollmentRequest) (*bot.EnrollmentResult, bool, error) {
	out, created, err := s.enroll(ctx, req)
	if errors.Is(err, errBotAppeared) {
		// The bot this transaction found absent was created while it
		// waited, so it runs once more holding that bot's execution
		// row first, in the lock order every other writer takes.
		return s.enroll(ctx, req)
	}
	return out, created, err
}

// errBotAppeared reports an approval spent, while this spending
// waited for it, by a transaction that created the bot this one had
// not yet locked.
var errBotAppeared = errorx.New(errorx.KindAborted, "enroll: the bot was created while waiting")

func (s *ExecutionStore) enroll(ctx context.Context, req bot.EnrollmentRequest) (*bot.EnrollmentResult, bool, error) {
	var (
		out     *bot.EnrollmentResult
		created bool
	)
	err := s.inExecutionTx(ctx, "enroll", func(q *db.Queries) error {
		id := pgUUID(uuid.UUID(req.Enrollment))
		unlocked, err := q.GetEnrollmentByID(ctx, id)
		if err != nil {
			return storageError(err, "read enrollment", bot.ErrBootstrapRefused, nil)
		}
		// The execution row comes before the approval wherever the bot
		// already exists: the lock order a revocation follows too.
		exec, err := q.LockExecution(ctx, unlocked.BotGrn)
		held := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return storageError(err, "lock execution", nil, nil)
		}
		row, err := q.LockEnrollment(ctx, id)
		if err != nil {
			return storageError(err, "lock enrollment", bot.ErrBootstrapRefused, nil)
		}
		now, err := q.Now(ctx)
		if err != nil {
			return storageError(err, "read clock", nil, nil)
		}
		if row.WithdrawnAt.Valid || !now.Time.Before(row.ExpiresAt.Time) {
			return bot.ErrBootstrapRefused
		}
		if err := stillHostable(ctx, q, row); err != nil {
			return err
		}
		if row.ConsumedAt.Valid {
			if !bytes.Equal(row.RequestSha256, req.RequestSHA256[:]) {
				return bot.ErrEnrollmentConflict
			}
			if !held {
				return errBotAppeared
			}
			if err := stillCurrent(ctx, q, row); err != nil {
				return err
			}
			// garam keeps only the credential's hash, so a retry
			// re-issues it, under this approval's row lock: the earlier
			// credential and every token minted under it go.
			if err := reissue(ctx, q, row.SupervisorGrn, req.Credential, now); err != nil {
				return err
			}
			out, err = resultOf(row)
			return err
		}
		lineage := pgUUID(uuid.UUID(req.Lineage))
		epoch, err := place(ctx, q, row, exec, held, lineage, now)
		if err != nil {
			return err
		}
		registration := db.InsertSupervisorParams{
			Grn: row.SupervisorGrn, BotGrn: row.BotGrn, EnrollmentID: id, HostName: row.HostName,
			RegisteredAt: now,
		}
		spending := db.SpendEnrollmentParams{
			ID: id, ConsumedAt: now, RequestSha256: req.RequestSHA256[:],
			Epoch: pgtype.Int4{Int32: epoch, Valid: true}, Lineage: lineage,
		}
		if row.ExpectedAssigneeGrn.Valid || row.BotRequestID.Valid {
			// The anchor the new supervisor's first activation names,
			// read under the execution lock the move holds: ending the
			// activation does not move it. A bot a member's host
			// takes for the first time was never activated and has none.
			spending.ReplacedActivationID = exec.LatestActivationID
		}
		if err := q.InsertSupervisor(ctx, registration); err != nil {
			return storageError(err, "register supervisor", nil, bot.ErrEnrollmentConflict)
		}
		if err := reissue(ctx, q, row.SupervisorGrn, req.Credential, now); err != nil {
			return err
		}
		if err := q.SpendEnrollment(ctx, spending); err != nil {
			return storageError(err, "spend enrollment", nil, nil)
		}
		row, err = q.GetEnrollmentByID(ctx, id)
		if err != nil {
			return storageError(err, "read enrollment", nil, nil)
		}
		out, err = resultOf(row)
		created = err == nil
		return err
	})
	if err != nil {
		return nil, false, err
	}
	return out, created, nil
}

// reissue replaces the supervisor's credential with c: the earlier one
// and every token minted under it go by the foreign key.
func reissue(ctx context.Context, q *db.Queries, supervisor string, c *bot.SupervisorCredential, now pgtype.Timestamptz) error {
	if c == nil {
		return errorx.New(errorx.KindInternal, "enroll: no credential to issue")
	}
	if err := q.DeleteSupervisorCredential(ctx, supervisor); err != nil {
		return storageError(err, "void supervisor credential", nil, nil)
	}
	if err := q.InsertSupervisorCredential(ctx, db.InsertSupervisorCredentialParams{
		SupervisorGrn: supervisor, CredentialHash: c.Hash(), IssuedAt: now,
	}); err != nil {
		return storageError(err, "issue supervisor credential", nil, nil)
	}
	return nil
}

// place admits the bot an approval binds onto its supervisor and
// answers the epoch: a new bot, or a replacement from exactly the
// assignment it expected, which also ends the replaced registration.
// Either way the bot moves to lineage, in which its supervisor mints
// its tokens.
func place(ctx context.Context, q *db.Queries, row db.BotEnrollment, exec db.BotExecution, held bool, lineage pgtype.UUID, now pgtype.Timestamptz) (int32, error) {
	orgGRN, err := grn.Parse(row.OrgGrn)
	if err != nil {
		return 0, errorx.Wrap(err, "stored enrollment org", errorx.KindInternal)
	}
	botGRN, err := grn.Parse(row.BotGrn)
	if err != nil {
		return 0, errorx.Wrap(err, "stored enrollment bot", errorx.KindInternal)
	}
	supervisorGRN, err := grn.Parse(row.SupervisorGrn)
	if err != nil {
		return 0, errorx.Wrap(err, "stored enrollment supervisor", errorx.KindInternal)
	}
	a := bot.IdentityAdmission{Bot: botGRN, Org: orgGRN, Assignee: supervisorGRN, Lineage: bot.Lineage(lineage.Bytes)}
	if row.BotRequestID.Valid {
		return adopt(ctx, q, a, exec, held, now)
	}
	if !row.ExpectedAssigneeGrn.Valid {
		if held {
			return 0, bot.ErrEnrollmentConflict
		}
		epoch, err := admit(ctx, q, a, nil, now)
		if errors.Is(err, bot.ErrBotAlreadyExists) {
			return 0, bot.ErrEnrollmentConflict
		}
		return epoch, err
	}
	if !held {
		return 0, bot.ErrEnrollmentSuperseded
	}
	expected, err := grn.Parse(row.ExpectedAssigneeGrn.String)
	if err != nil {
		return 0, errorx.Wrap(err, "stored enrollment expected assignee", errorx.KindInternal)
	}
	a.Replaces = &bot.Replacement{Bot: botGRN, Assignee: expected, Epoch: int(row.ExpectedEpoch.Int32)}
	epoch, err := admit(ctx, q, a, &exec, now)
	if err != nil {
		return 0, err
	}
	if err := q.EndCurrentSupervisor(ctx, db.EndCurrentSupervisorParams{BotGrn: row.BotGrn, EndedAt: now}); err != nil {
		return 0, storageError(err, "end supervisor", nil, nil)
	}
	return epoch, nil
}

// adopt assigns the bot a member's request created to the member's
// supervisor (ADR-0315): at epoch 1 while no one has held it, or at the
// next epoch from a supervisor whose registration ended, a host that
// gave it back. Anything else holding it is a conflict. Either way the
// bot moves to a's lineage, so nothing issued before is current. The
// caller holds the bot's execution row.
func adopt(ctx context.Context, q *db.Queries, a bot.IdentityAdmission, exec db.BotExecution, held bool, now pgtype.Timestamptz) (int32, error) {
	if !held {
		return 0, bot.ErrEnrollmentConflict
	}
	assignment, err := q.ShareAssignment(ctx, a.Bot.String())
	if errors.Is(err, pgx.ErrNoRows) {
		if exec.LatestActivationID.Valid {
			return 0, bot.ErrEnrollmentConflict
		}
		if err := q.MoveLineage(ctx, db.MoveLineageParams{
			BotGrn: a.Bot.String(), Lineage: pgUUID(uuid.UUID(a.Lineage)), UpdatedAt: now,
		}); err != nil {
			return 0, storageError(err, "move lineage", nil, nil)
		}
		epoch, err := q.AssignFirst(ctx, db.AssignFirstParams{BotGrn: a.Bot.String(), AssigneeGrn: a.Assignee.String(), CreatedAt: now})
		return epoch, storageError(err, "assign", nil, nil)
	}
	if err != nil {
		return 0, storageError(err, "read assignment", nil, nil)
	}
	holder, err := grn.Parse(assignment.AssigneeGrn)
	if err != nil {
		return 0, errorx.Wrap(err, "stored assignee", errorx.KindInternal)
	}
	if holder.ServiceType != bot.ServiceTypeSupervisor || assignment.SupervisorRegistered {
		return 0, bot.ErrEnrollmentConflict
	}
	a.Replaces = &bot.Replacement{Bot: a.Bot, Assignee: holder, Epoch: int(assignment.Epoch)}
	return admit(ctx, q, a, &exec, now)
}

// stillHostable refuses spending a member's approval, a replay's
// included, once its request is no longer accepted, its member has
// left, or the request names another bot (ADR-0315). It holds the
// membership until the commit, so a removal waits and its sweep finds
// the supervisor this spending registers.
func stillHostable(ctx context.Context, q *db.Queries, row db.BotEnrollment) error {
	if !row.BotRequestID.Valid {
		return nil
	}
	requested, err := q.HoldHostableRequest(ctx, db.HoldHostableRequestParams{ID: row.BotRequestID, PersonGrn: row.ApprovedBy})
	if err != nil {
		return storageError(err, "read request", bot.ErrHostingEnded, nil)
	}
	if requested != row.BotGrn {
		return bot.ErrHostingEnded
	}
	return nil
}

// stillCurrent refuses replaying a spent approval once its registration
// is no longer what holds the bot: ended, or the bot reassigned
// since. A replay never discloses a superseded result as current. The
// caller holds the bot's execution row.
func stillCurrent(ctx context.Context, q *db.Queries, row db.BotEnrollment) error {
	registered, err := q.GetSupervisor(ctx, row.SupervisorGrn)
	if err != nil {
		return storageError(err, "read supervisor", bot.ErrEnrollmentSuperseded, nil)
	}
	if registered.EndedAt.Valid {
		return bot.ErrEnrollmentSuperseded
	}
	assignment, err := q.ShareAssignment(ctx, row.BotGrn)
	if err != nil {
		return storageError(err, "read assignment", bot.ErrEnrollmentSuperseded, nil)
	}
	if assignment.AssigneeGrn != row.SupervisorGrn || assignment.Epoch != row.Epoch.Int32 {
		return bot.ErrEnrollmentSuperseded
	}
	return nil
}

func (s *ExecutionStore) GetSupervisor(ctx context.Context, g grn.GRN) (*bot.Supervisor, error) {
	row, err := s.q.GetSupervisor(ctx, g.String())
	if err != nil {
		return nil, storageError(err, "read supervisor", bot.ErrSupervisorNotFound, nil)
	}
	if row.EndedAt.Valid {
		return nil, bot.ErrSupervisorNotFound
	}
	return supervisorOf(row)
}

func (s *ExecutionStore) HostableRequest(ctx context.Context, person grn.GRN, id string) (grn.GRN, grn.GRN, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return grn.GRN{}, grn.GRN{}, bot.ErrNotHostable
	}
	row, err := s.q.HostableRequest(ctx, db.HostableRequestParams{ID: pgUUID(parsed), PersonGrn: person.String()})
	if err != nil {
		return grn.GRN{}, grn.GRN{}, storageError(err, "read request", bot.ErrNotHostable, nil)
	}
	org, err := grn.Parse(row.OrgGrn)
	if err != nil {
		return grn.GRN{}, grn.GRN{}, errorx.Wrap(err, "stored request org", errorx.KindInternal)
	}
	requested, err := grn.Parse(row.BotGrn)
	if err != nil {
		return grn.GRN{}, grn.GRN{}, errorx.Wrap(err, "stored request bot", errorx.KindInternal)
	}
	return org, requested, nil
}

func (s *ExecutionStore) CurrentHost(ctx context.Context, id string) (*bot.Supervisor, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return nil, bot.ErrSupervisorNotFound
	}
	row, err := s.q.CurrentHostOfRequest(ctx, pgUUID(parsed))
	if err != nil {
		return nil, storageError(err, "read supervisor", bot.ErrSupervisorNotFound, nil)
	}
	return supervisorOf(row)
}

func (s *ExecutionStore) HostsOf(ctx context.Context, org, person grn.GRN) ([]grn.GRN, error) {
	rows, err := s.q.HostsOfMember(ctx, db.HostsOfMemberParams{OrgGrn: org.String(), PersonGrn: person.String()})
	if err != nil {
		return nil, storageError(err, "list hosts", nil, nil)
	}
	out := make([]grn.GRN, 0, len(rows))
	for _, r := range rows {
		g, err := grn.Parse(r)
		if err != nil {
			return nil, errorx.Wrap(err, "stored supervisor", errorx.KindInternal)
		}
		out = append(out, g)
	}
	return out, nil
}

func (s *ExecutionStore) SetIsolation(ctx context.Context, g grn.GRN, isolation bot.Isolation) error {
	n, err := s.q.SetSupervisorIsolation(ctx, db.SetSupervisorIsolationParams{Grn: g.String(), Isolation: string(isolation)})
	if err != nil {
		return storageError(err, "set isolation", nil, nil)
	}
	if n == 0 {
		return bot.ErrSupervisorNotFound
	}
	return nil
}

func (s *ExecutionStore) Revoke(ctx context.Context, org, g grn.GRN) error {
	return s.inExecutionTx(ctx, "revoke supervisor", func(q *db.Queries) error {
		unlocked, err := q.GetSupervisor(ctx, g.String())
		if err != nil {
			return storageError(err, "read supervisor", bot.ErrSupervisorNotFound, nil)
		}
		botGRN, err := grn.Parse(unlocked.BotGrn)
		if err != nil {
			return errorx.Wrap(err, "stored supervisor bot", errorx.KindInternal)
		}
		if botGRN.Organization != org.Identifier {
			return bot.ErrSupervisorNotFound
		}
		exec, err := lockExecution(ctx, q, botGRN)
		if err != nil {
			return err
		}
		row, err := q.LockSupervisor(ctx, g.String())
		if err != nil {
			return storageError(err, "lock supervisor", bot.ErrSupervisorNotFound, nil)
		}
		if row.EndedAt.Valid {
			return bot.ErrSupervisorNotFound
		}
		now, err := q.Now(ctx)
		if err != nil {
			return storageError(err, "read clock", nil, nil)
		}
		if err := q.EndSupervisor(ctx, db.EndSupervisorParams{Grn: row.Grn, EndedAt: now}); err != nil {
			return storageError(err, "end supervisor", nil, nil)
		}
		// Only the registration holding the bot ends its activation;
		// one a replacement already ended holds nothing to end.
		assignment, err := q.ShareAssignment(ctx, row.BotGrn)
		if err != nil {
			return storageError(err, "read assignment", nil, nil)
		}
		if assignment.AssigneeGrn == row.Grn && exec.ActivationID.Valid {
			if err := end(ctx, q, exec.ActivationID, bot.EndDeactivated, now.Time); err != nil {
				return err
			}
			if err := q.ClearActivation(ctx, db.ClearActivationParams{BotGrn: row.BotGrn, UpdatedAt: now}); err != nil {
				return storageError(err, "clear activation", nil, nil)
			}
		}
		return storageError(q.WithdrawPendingEnrollments(ctx, db.WithdrawPendingEnrollmentsParams{BotGrn: row.BotGrn, WithdrawnAt: now}),
			"withdraw pending enrollments", nil, nil)
	})
}

// orNoRows reports a row read but not this caller's as absent.
func orNoRows(err error) error {
	if err == nil {
		return pgx.ErrNoRows
	}
	return err
}

// enrollmentOf reads a stored approval back. A value that no longer
// parses is data corruption, hence internal.
func enrollmentOf(row db.BotEnrollment) (*bot.Enrollment, error) {
	corrupt := func(err error) error { return errorx.Wrap(err, "stored enrollment", errorx.KindInternal) }
	org, err := grn.Parse(row.OrgGrn)
	if err != nil {
		return nil, corrupt(err)
	}
	botGRN, err := grn.Parse(row.BotGrn)
	if err != nil {
		return nil, corrupt(err)
	}
	supervisor, err := grn.Parse(row.SupervisorGrn)
	if err != nil {
		return nil, corrupt(err)
	}
	approver, err := grn.Parse(row.ApprovedBy)
	if err != nil {
		return nil, corrupt(err)
	}
	placement, err := bot.ParsePlacement(row.Placement)
	if err != nil {
		return nil, corrupt(err)
	}
	e := &bot.Enrollment{
		ID: bot.EnrollmentID(row.ID.Bytes), Org: org, Placement: placement, Bot: botGRN, Supervisor: supervisor,
		HostName: bot.Name(row.HostName), RequestID: bot.RequestID(row.RequestID),
		SecretSHA256: [32]byte(row.SecretSha256), ApprovedBy: approver,
		ExpiresAt: row.ExpiresAt.Time, CreatedAt: row.CreatedAt.Time, Withdrawn: row.WithdrawnAt.Valid,
	}
	if row.BotRequestID.Valid {
		e.BotRequest = uuid.UUID(row.BotRequestID.Bytes).String()
	}
	if row.ExpectedAssigneeGrn.Valid {
		assignee, err := grn.Parse(row.ExpectedAssigneeGrn.String)
		if err != nil {
			return nil, corrupt(err)
		}
		e.Replaces = &bot.Replacement{Bot: botGRN, Assignee: assignee, Epoch: int(row.ExpectedEpoch.Int32)}
	}
	if row.ConsumedAt.Valid {
		result, err := resultOf(row)
		if err != nil {
			return nil, err
		}
		e.Spent = &bot.SpentEnrollment{RequestSHA256: [32]byte(row.RequestSha256), Result: *result}
	}
	return e, nil
}

// resultOf reads the public answer a spent approval recorded.
func resultOf(row db.BotEnrollment) (*bot.EnrollmentResult, error) {
	botGRN, err := grn.Parse(row.BotGrn)
	if err != nil {
		return nil, errorx.Wrap(err, "stored enrollment bot", errorx.KindInternal)
	}
	supervisor, err := grn.Parse(row.SupervisorGrn)
	if err != nil {
		return nil, errorx.Wrap(err, "stored enrollment supervisor", errorx.KindInternal)
	}
	placement, err := bot.ParsePlacement(row.Placement)
	if err != nil {
		return nil, errorx.Wrap(err, "stored enrollment placement", errorx.KindInternal)
	}
	out := &bot.EnrollmentResult{
		Placement: placement, Bot: botGRN, Supervisor: supervisor, Epoch: int(row.Epoch.Int32),
		Lineage: bot.Lineage(row.Lineage.Bytes), Replaced: row.ExpectedAssigneeGrn.Valid || row.BotRequestID.Valid,
	}
	if row.ReplacedActivationID.Valid {
		replaced := bot.ActivationID(row.ReplacedActivationID.Bytes)
		out.ReplacesActivation = &replaced
	}
	return out, nil
}

func supervisorOf(row db.BotSupervisor) (*bot.Supervisor, error) {
	g, err := grn.Parse(row.Grn)
	if err != nil {
		return nil, errorx.Wrap(err, "stored supervisor", errorx.KindInternal)
	}
	botGRN, err := grn.Parse(row.BotGrn)
	if err != nil {
		return nil, errorx.Wrap(err, "stored supervisor bot", errorx.KindInternal)
	}
	return &bot.Supervisor{
		GRN: g, Bot: botGRN, Enrollment: bot.EnrollmentID(row.EnrollmentID.Bytes),
		HostName: bot.Name(row.HostName),
	}, nil
}
