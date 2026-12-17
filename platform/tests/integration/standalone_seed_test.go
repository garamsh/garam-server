package integration_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	machinegen "github.com/garamsh/garam-server/platform/api/machine"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/operator"
	"github.com/garamsh/garam-server/platform/internal/user"
	"github.com/garamsh/garam/lib/grn"
)

// A standalone host's approval and its spending have no route since
// garam ADR-0335, and the supervisors and approvals they left are
// listed, withdrawn, revoked and exchanged until garam#3062 decides
// them. These helpers write what an approval and its spending wrote,
// straight into the tables, so those routes are tested on the rows
// they meet.

// seededApproval is an approval of acme's owner as stored: its
// identifier, the bot and supervisor it binds, and the secret whose
// hash it holds.
type seededApproval struct {
	ID         string
	bot        grn.GRN
	supervisor grn.GRN
	secret     string
}

// standaloneBot is a supervisor holding its bot: the approval it
// spent, its credential, a client presenting the token it exchanged
// that credential for, and the bot's token for garam, which the
// supervisor minted and forwards on activation, with a client
// presenting it.
type standaloneBot struct {
	approval       seededApproval
	bot            grn.GRN
	supervisor     grn.GRN
	epoch          int
	credential     string
	supervisorTLS  *http.Client
	botTLS         *http.Client
	botAccessToken string
}

// randomHex is n random bytes in hex.
func randomHex(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n)
	_, err := rand.Read(b)
	require.NoError(t, err)
	return hex.EncodeToString(b)
}

// seedApproval writes an unspent approval of acme's owner, for a new
// bot or, with replaces, for the replacement of replaces' supervisor.
func (s *executionStack) seedApproval(t *testing.T, replaces *standaloneBot) seededApproval {
	t.Helper()
	a := seededApproval{
		ID: uuid.NewString(), secret: randomHex(t, 32),
		supervisor: grn.New(s.acme.Identifier, bot.ServiceTypeSupervisor, randomHex(t, 8)),
	}
	var expectedAssignee, expectedEpoch any
	if replaces != nil {
		a.bot, expectedAssignee, expectedEpoch = replaces.bot, replaces.supervisor.String(), replaces.epoch
	} else {
		minted, err := bot.NewGRN(s.acme)
		require.NoError(t, err)
		a.bot = minted
	}
	secret := sha256.Sum256([]byte(a.secret))
	_, err := s.pool.Exec(context.Background(), `INSERT INTO bot_enrollments (
		id, org_grn, bot_grn, supervisor_grn, host_name, expected_assignee_grn, expected_epoch, request_id,
		approved_by, secret_sha256, expires_at, created_at, placement)
		VALUES ($1, $2, $3, $4, 'laptop', $5, $6, $7, $8, $9, now() + interval '1 hour', clock_timestamp(), 'standalone')`,
		a.ID, s.acme.String(), a.bot.String(), a.supervisor.String(), expectedAssignee, expectedEpoch,
		"host-"+randomHex(t, 6), grn.New(grn.RootOwner, user.ServiceType, "ada").String(), secret[:])
	require.NoError(t, err)
	return a
}

// credentialed is a supervisor as a spent approval left it: its bot,
// itself and its credential.
type credentialed struct {
	bot, supervisor grn.GRN
	credential      string
}

// seedSupervisor writes a new bot held by a supervisor, as a spent
// approval of acme's owner left it, and answers the approval and the
// supervisor.
func (s *executionStack) seedSupervisor(t *testing.T) (seededApproval, credentialed) {
	t.Helper()
	ctx := context.Background()
	a := s.seedApproval(t, nil)
	identity, err := bot.New(a.bot, s.acme)
	require.NoError(t, err)
	lineage := uuid.UUID(bot.NewLineage())
	credential := bot.SupervisorCredentialPrefix + randomHex(t, 32)

	tx, err := s.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	for _, w := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO bots (grn, org_grn, provisioning_state, runtime_state, created_at, updated_at)
			VALUES ($1, $2, $3, $4, now(), now())`,
			[]any{a.bot.String(), s.acme.String(), string(identity.ProvisioningState), string(identity.RuntimeState)}},
		{`INSERT INTO bot_executions (bot_grn, lineage, updated_at) VALUES ($1, $2, now())`, []any{a.bot.String(), lineage}},
		{`INSERT INTO bot_assignments (bot_grn, assignee_grn, epoch, created_at, updated_at) VALUES ($1, $2, 1, now(), now())`,
			[]any{a.bot.String(), a.supervisor.String()}},
		{`UPDATE bot_enrollments SET consumed_at = now(), request_sha256 = $2, epoch = 1, lineage = $3 WHERE id = $1`,
			[]any{a.ID, randomBytes(t, 32), lineage}},
		{`INSERT INTO bot_supervisors (grn, bot_grn, enrollment_id, host_name, registered_at)
			VALUES ($1, $2, $3, 'laptop', clock_timestamp())`, []any{a.supervisor.String(), a.bot.String(), a.ID}},
		{`INSERT INTO supervisor_credentials (supervisor_grn, credential_hash, issued_at) VALUES ($1, $2, now())`,
			[]any{a.supervisor.String(), bot.HashSupervisorSecret(credential)}},
	} {
		_, err := tx.Exec(ctx, w.sql, w.args...)
		require.NoError(t, err, w.sql)
	}
	require.NoError(t, tx.Commit(ctx))
	return a, credentialed{bot: a.bot, supervisor: a.supervisor, credential: credential}
}

// standaloneOf writes a new bot held by a supervisor, has the
// supervisor mint the bot's token, and points the stack's bot at it,
// so the protected-call helpers act on it.
func (s *executionStack) standaloneOf(t *testing.T) standaloneBot {
	t.Helper()
	a, c := s.seedSupervisor(t)
	supervisor := s.supervisorToken(t, c.credential)
	minted := s.send(t, tokenPresenting(t, supervisor), http.MethodPost, "/bots/"+pathEscape(a.bot.String())+"/tokens",
		operator.TokenContractVersion, "", `{}`)
	require.Equal(t, http.StatusCreated, minted.status, minted.body)
	var own machinegen.BotAccessToken
	require.NoError(t, json.Unmarshal([]byte(minted.body), &own))
	s.bot, s.epoch = a.bot, 1
	return standaloneBot{
		approval: a, bot: a.bot, supervisor: a.supervisor, epoch: 1, credential: c.credential,
		supervisorTLS: tokenPresenting(t, supervisor), botTLS: tokenPresenting(t, own.Token), botAccessToken: own.Token,
	}
}

// randomBytes is n random bytes.
func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	_, err := rand.Read(b)
	require.NoError(t, err)
	return b
}

// supervisorToken exchanges credential for the supervisor's token.
func (s *executionStack) supervisorToken(t *testing.T, credential string) string {
	t.Helper()
	got := s.send(t, s.client, http.MethodPost, "/tokens", operator.TokenContractVersion, "Garam-Credential "+credential, `{}`)
	require.Equal(t, http.StatusCreated, got.status, got.body)
	var token machinegen.MachineToken
	require.NoError(t, json.Unmarshal([]byte(got.body), &token))
	return token.Token
}

// browse makes one browser request as cookie's user.
func (s *executionStack) browse(t *testing.T, method, path string, cookie *http.Cookie, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, s.browser+path, strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(cookie)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	got, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(got)
}

// supervisorExchange exchanges credential for a supervisor token and
// answers the status and the token.
func (s *tokenStack) supervisorExchange(t *testing.T, credential, body string) (int, string) {
	t.Helper()
	got := s.tokenSend(t, http.MethodPost, "/tokens", map[string]string{
		"Authorization": "Garam-Credential " + credential, operator.ContractVersionHeader: operator.TokenContractVersion,
	}, body)
	if got.status != http.StatusCreated {
		return got.status, ""
	}
	var token machinegen.MachineToken
	require.NoError(t, json.Unmarshal([]byte(got.body), &token))
	return got.status, token.Token
}
