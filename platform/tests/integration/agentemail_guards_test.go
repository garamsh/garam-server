package integration_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/memory"
	"github.com/garamsh/garam-server/platform/internal/org"
	orgpg "github.com/garamsh/garam-server/platform/internal/org/postgres"
	"github.com/garamsh/garam/lib/grn"
)

func TestAgentEmail_AnOrganizationMadeAgainReadsNoneOfTheFormerOnesDomains(t *testing.T) {
	w := newEmailWorld(t)
	d := w.connect(w.a, "agents.example")
	require.NoError(t, deleteOrg(t.Context(), orgpg.New(w.pool).WithKeys(keySpace(t, w.pool)), w.a))
	createOrgs(t, w.pool, "acme")

	listed, err := w.service.List(t.Context(), w.a, uuid.Nil, 50)
	require.NoError(t, err)
	assert.Empty(t, listed)
	_, err = w.service.Get(t.Context(), w.a, d.ID)
	assert.ErrorIs(t, err, agentemail.ErrNotFound)
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM email_domains`), "the row stays")
}

func TestAgentEmail_ConnectsNoSecondRowOfANameItStillHas(t *testing.T) {
	w := newEmailWorld(t)
	d := w.connect(w.a, "agents.example")

	_, err := w.service.Connect(t.Context(), w.a, by(w.a), "agents.example", true)
	require.ErrorIs(t, err, agentemail.ErrConnecting)

	require.NoError(t, w.service.Disconnect(t.Context(), w.a, d.ID))
	w.connect(w.a, "agents.example")
}

func TestAgentEmail_MovesAGivenAddressToTheDomainItIsChosenOn(t *testing.T) {
	w := newAddressWorld(t)
	w.turnOn(w.cluster, "support")
	first := w.domain
	require.NoError(t, w.service.Disconnect(t.Context(), w.a, first.ID))
	w.domain = w.connected("acme.example")
	// A row written between the reading of the domain and the insert of
	// its successor keeps naming the ended one.
	execSQL(t, w.pool, `UPDATE email_addresses SET domain_id = $1`, first.ID)

	_, err := w.set(w.cluster, agentemail.Request{On: true, Version: 1, Address: w.address("support")})

	require.NoError(t, err)
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM email_addresses WHERE domain_id = $1`, w.domain.ID))
}

func TestAgentEmail_MovesNoAddressToADomainThatOnlySends(t *testing.T) {
	w := newAddressWorld(t)
	w.turnOn(w.cluster, "support")
	require.NoError(t, w.service.Disconnect(t.Context(), w.a, w.domain.ID))

	_, err := w.service.Connect(t.Context(), w.a, by(w.a), "acme.example", false)

	require.NoError(t, err)
	assert.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM email_addresses WHERE domain_id = $1`, w.domain.ID))
}

// whileHeld runs configure while another transaction has written change
// and not committed it, and commits once configure waits for it.
func (w *addressWorld) whileHeld(change string, arg any, configure func() error) error {
	w.t.Helper()
	ctx := context.Background()
	tx, err := w.pool.BeginTx(ctx, pgx.TxOptions{})
	require.NoError(w.t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, change, arg)
	require.NoError(w.t, err)
	done := make(chan error, 1)
	go func() { done <- configure() }()
	for range 500 {
		select {
		case err := <-done:
			return errors.Join(errors.New("it did not wait"), err)
		case <-time.After(10 * time.Millisecond):
		}
		if countRows(w.t, w.pool, `SELECT count(*) FROM pg_stat_activity
			WHERE wait_event_type = 'Lock' AND datname = current_database()`) > 0 {
			break
		}
	}
	require.NoError(w.t, tx.Commit(ctx))
	return <-done
}

func TestAgentEmail_GivesNoAddressOnADomainThatIsEnding(t *testing.T) {
	w := newAddressWorld(t)

	err := w.whileHeld(`UPDATE email_domains SET state = 'ended' WHERE id = $1`, w.domain.ID, func() error {
		_, err := w.set(w.cluster, agentemail.Request{On: true, Address: w.address("support"), Responsible: w.ada})
		return err
	})

	assert.ErrorIs(t, err, agentemail.ErrDomainState)
}

func TestAgentEmail_SetsNothingOfARegistrationThatIsEnding(t *testing.T) {
	w := newAddressWorld(t)

	err := w.whileHeld(`UPDATE registered_bots SET state = 'ended', ended_at = now() WHERE grn = $1`, w.private.String(), func() error {
		_, err := w.set(w.private, agentemail.Request{On: true, Address: w.address("review")})
		return err
	})

	assert.ErrorIs(t, err, agentemail.ErrRegistrationEnded)
}

func TestAgentEmail_BeginsAtAllowAndGivesABotThatIsGoneNothingNew(t *testing.T) {
	w := newAddressWorld(t)
	never, err := w.mail.Read(t.Context(), w.a, w.cluster)
	require.NoError(t, err)
	assert.Equal(t, agentemail.PolicyAllow, never.Value)

	w.turnOn(w.cluster, "support")
	execSQL(t, w.pool, `DELETE FROM bots`)

	_, err = w.set(w.spare, agentemail.Request{On: true, Address: w.address("spare"), Responsible: w.ada})
	assert.ErrorIs(t, err, agentemail.ErrNoBot, "a new address")
	off, err := w.set(w.cluster, agentemail.Request{Version: 1})
	require.NoError(t, err, "what it had is turned off")
	_, err = w.set(w.cluster, agentemail.Request{On: true, Version: off.Version})
	assert.ErrorIs(t, err, agentemail.ErrNoBot, "and not on again")
	_, err = w.mail.Read(t.Context(), w.a, w.cluster)
	assert.NoError(t, err)
}

func TestAgentEmail_ListsTheEmailOfASuspendedOwnersBot(t *testing.T) {
	w := newAddressWorld(t)
	_, err := w.set(w.private, agentemail.Request{On: true, Address: w.address("review")})
	require.NoError(t, err)
	unowned, err := w.mail.Unowned(t.Context(), w.a, "", 10)
	require.NoError(t, err)
	require.Empty(t, unowned)

	execSQL(t, w.pool, `UPDATE org_members SET suspended_at = now() WHERE user_grn = $1`, w.owen.String())

	unowned, err = w.mail.Unowned(t.Context(), w.a, "", 10)
	require.NoError(t, err)
	require.Len(t, unowned, 1)
	assert.Equal(t, w.private, unowned[0].Bot)
}

func TestAgentEmail_NamingWhoAnswersChangesTheVersion(t *testing.T) {
	w := newAddressWorld(t)
	w.turnOn(w.cluster, "support")
	execSQL(t, w.pool, `DELETE FROM bot_answerers`)

	_, err := w.mail.Name(t.Context(), w.a, w.cluster, w.rae)
	require.NoError(t, err)

	_, err = w.set(w.cluster, agentemail.Request{On: true, Version: 1, Responsible: w.sam})
	assert.ErrorIs(t, err, agentemail.ErrSettingsChanged)
}

// keeping is a mail service that does not give a name up.
type keeping struct{ *memory.Domains }

func (keeping) Remove(context.Context, string) error { return errors.New("not now") }

func TestAgentEmail_EndsADomainWhoseNameTheServiceKeeps(t *testing.T) {
	w := newEmailWorld(t)
	d := w.connect(w.a, "agents.example")
	stuck := agentemail.NewService(w.store, keeping{w.domains}, w.dns,
		agentemail.Config{MaxPending: 5}, func() time.Time { return w.now })

	require.NoError(t, stuck.Disconnect(t.Context(), w.a, d.ID))

	assert.Equal(t, agentemail.StateEnded, w.state(d))
	w.sweep(0)
	assert.False(t, w.domains.Has("agents.example"), "the sweep takes it off")
}

func TestAgentEmailHTTP_ShowsWhatALookFound(t *testing.T) {
	h := newEmailHTTP(t)
	id := h.connected("acme.example")
	listed, err := h.service.List(t.Context(), h.acme, uuid.Nil, 50)
	require.NoError(t, err)
	signing := listed[0].Records.Signing[0]
	h.dns.cnames[signing.Name] = "elsewhere.test"
	h.now = h.now.Add(2 * time.Hour)
	require.NoError(t, h.service.Sweep(t.Context()))

	status, _, got := h.do("ada", http.MethodGet, domainsPath+"/"+id, nil)

	require.Equal(t, http.StatusOK, status, got)
	records := map[string]map[string]any{}
	for _, one := range got["records"].([]any) {
		record := one.(map[string]any)
		records[record["purpose"].(string)] = record
	}
	assert.Equal(t, "right", records["proof"]["found"])
	assert.Equal(t, "wrong", records["signing"]["found"])
	assert.Equal(t, []any{"elsewhere.test"}, records["signing"]["seen"])
	assert.EqualValues(t, 10, records["receiving"]["priority"])
}

func TestAgentEmailHTTP_TellsNothingOfABotToWhomMayReadNone(t *testing.T) {
	h := newEmailHTTP(t)
	status, _, seen := h.do("bob", http.MethodGet, botEmailPath, nil)
	require.Equal(t, http.StatusOK, status, seen)

	// What a rule of the organization's, or a suspension, answers.
	h.decisions.forbid(mustGRN(t, "grn:root/iam/user/bob"), string(org.ActionBotRead))

	status, _, seen = h.do("bob", http.MethodGet, botEmailPath, nil)
	assert.Equal(t, http.StatusNotFound, status, seen)
}

func TestAgentEmailHTTP_LogsWhatWasSetAndNoAddress(t *testing.T) {
	h := newEmailHTTP(t)
	domain := h.connected("acme.example")
	body := turnOnBody(domain, 0)
	body["readers"] = []string{"grn:root/iam/user/bob"}
	status, _, on := h.do("ada", http.MethodPut, botEmailPath, body)
	require.Equal(t, http.StatusOK, status, on)
	execSQL(t, h.p, `DELETE FROM bot_answerers`)
	status, _, named := h.do("ada", http.MethodPut, botEmailPath+"/responsible", map[string]any{"responsible": "grn:root/iam/user/bob"})
	require.Equal(t, http.StatusOK, status, named)

	line := func(operation, where string) int {
		return countRows(t, h.p, `SELECT count(*) FROM org_changes WHERE operation = $1 AND kind = 'organization'
			AND item = 'grn:acme/iam/bot/support' AND actor_grn = 'grn:root/iam/user/ada' AND `+where, operation)
	}
	assert.Equal(t, 1, line("setBotEmail", `before ->> 'on' = 'false' AND before ->> 'value' = 'allow'
		AND NOT before ? 'readers' AND after ->> 'on' = 'true' AND after ->> 'value' = 'ask'
		AND after ->> 'responsible' = 'grn:root/iam/user/ada' AND after -> 'readers' ? 'grn:root/iam/user/bob'`))
	assert.Equal(t, 1, line("nameBotEmailResponsible",
		`NOT before ? 'responsible' AND after ->> 'responsible' = 'grn:root/iam/user/bob'`))
	assert.Equal(t, 2, countRows(t, h.p, `SELECT count(*) FROM org_changes WHERE item = 'grn:acme/iam/bot/support'`))
	assert.Zero(t, countRows(t, h.p, `SELECT count(*) FROM org_changes WHERE kind = 'organization'
		AND item = 'grn:acme/iam/bot/support' AND (before::text || after::text) LIKE '%acme.example%'`))
}

func TestAccessLog_AnswersTheValueALineHolds(t *testing.T) {
	w := newAccessLogWorld(t)
	execSQL(t, w.p, `INSERT INTO org_changes (org_grn, operation, kind, item, actor_kind, actor_grn, before, after)
		VALUES ($1, 'setBotEmail', 'organization', $2, 'person', $3, '{"value": "allow"}', '{"value": "ask"}')`,
		w.org.String(), grn.New(w.org.Identifier, "bot", "support").String(), w.ada.String())

	status, page := w.get(t, w.ada, url.Values{})

	require.Equal(t, http.StatusOK, status)
	require.Len(t, page.Lines, 1)
	require.NotNil(t, page.Lines[0].Before)
	require.NotNil(t, page.Lines[0].After.Value)
	assert.Equal(t, "allow", *page.Lines[0].Before.Value)
	assert.Equal(t, "ask", *page.Lines[0].After.Value)
}

// A line names who was made responsible or a reader (ADR-0482 decision
// 25), and gives the name only to a caller who may read the person.
func TestAccessLog_AnswersWhoALineMadeResponsibleAndReader(t *testing.T) {
	w := newAccessLogWorld(t)
	execSQL(t, w.p, `INSERT INTO org_changes (org_grn, operation, kind, item, actor_kind, actor_grn, after)
		VALUES ($1, 'nameBotEmailResponsible', 'organization', $2, 'person', $3,
			jsonb_build_object('responsible', $3::text, 'readers', jsonb_build_array($4::text)))`,
		w.org.String(), grn.New(w.org.Identifier, "bot", "support").String(), w.ada.String(), w.bob.String())
	people := func() (apigen.AccessLogName, apigen.AccessLogName) {
		status, page := w.get(t, w.ada, url.Values{})
		require.Equal(t, http.StatusOK, status)
		require.Len(t, page.Lines, 1)
		after := page.Lines[0].After
		require.NotNil(t, after)
		require.NotNil(t, after.Responsible)
		require.NotNil(t, after.Readers)
		require.Len(t, *after.Readers, 1)
		return *after.Responsible, (*after.Readers)[0]
	}

	responsible, reader := people()

	assert.Equal(t, w.ada.String(), responsible.Grn)
	assert.NotNil(t, responsible.Name)
	assert.Equal(t, w.bob.String(), reader.Grn)
	assert.NotNil(t, reader.Name)

	w.decisions.forbid(w.ada, org.ActionOrgMemberList)
	responsible, reader = people()

	assert.Nil(t, responsible.Name)
	assert.Nil(t, reader.Name)
}

func TestAgentEmail_CountsEveryConnectingOfAnHourTheRefusedOnesToo(t *testing.T) {
	w := newEmailWorld(t)
	w.dns.mx["taken.example"] = "mail.elsewhere.test"
	for range agentemail.MaxConnectsHourly {
		_, err := w.service.Connect(t.Context(), w.a, by(w.a), "taken.example", true)
		require.ErrorIs(t, err, agentemail.ErrInUse)
	}

	_, err := w.service.Connect(t.Context(), w.a, by(w.a), "agents.example", true)
	require.ErrorIs(t, err, agentemail.ErrLimit)
	assert.False(t, w.domains.Has("agents.example"), "the service is not asked")
	w.connect(w.b, "other.example")

	w.now = w.now.Add(time.Hour)
	w.connect(w.a, "agents.example")
}

// meeting holds each name being added until as many as are expected are
// at it.
type meeting struct {
	*memory.Domains
	expected *sync.WaitGroup
}

func (m meeting) Add(ctx context.Context, name string) (bool, error) {
	m.expected.Done()
	all := make(chan struct{})
	go func() { m.expected.Wait(); close(all) }()
	select {
	case <-all:
	case <-ctx.Done():
		return false, ctx.Err()
	}
	return m.Domains.Add(ctx, name)
}

// The mail service is asked of two organizations' names at once: neither
// waits for the other's.
func TestAgentEmail_AsksTheServiceOfTwoNamesAtOnce(t *testing.T) {
	w := newEmailWorld(t)
	var expected sync.WaitGroup
	expected.Add(2)
	service := w.over(meeting{w.domains, &expected})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	answers := make(chan error, 2)
	for name, of := range map[string]grn.GRN{"a.example": w.a, "b.example": w.b} {
		go func() {
			_, err := service.Connect(ctx, of, by(of), name, false)
			answers <- err
		}()
	}

	assert.NoError(t, <-answers)
	assert.NoError(t, <-answers)
}

func TestAgentEmail_ListsDomainsAPageAtATime(t *testing.T) {
	w := newEmailWorld(t)
	first := w.connect(w.a, "one.example")
	// Two of one time, which their IDs order.
	w.now = w.now.Add(time.Minute)
	w.connect(w.a, "two.example")
	w.connect(w.a, "three.example")

	var names []string
	var after uuid.UUID
	for {
		page, err := w.service.List(t.Context(), w.a, after, 1)
		require.NoError(t, err)
		if len(page) == 0 {
			break
		}
		require.Len(t, page, 1)
		names, after = append(names, page[0].Name), page[0].ID
	}

	assert.ElementsMatch(t, []string{"one.example", "two.example", "three.example"}, names)
	assert.Equal(t, "one.example", names[2], "the newest first")
	_, err := w.service.List(t.Context(), w.b, first.ID, 1)
	assert.ErrorIs(t, err, agentemail.ErrNotFound, "another organization's row")
}

// bounded keeps how long the last name being added was given.
type bounded struct {
	*memory.Domains
	given *time.Duration
}

func (b bounded) Add(ctx context.Context, name string) (bool, error) {
	if until, ok := ctx.Deadline(); ok {
		*b.given = time.Until(until)
	}
	return b.Domains.Add(ctx, name)
}

// A name's lock and a connection are held while the service is asked,
// so a caller that waits without end does not hold them so.
func TestAgentEmail_BoundsWhatItAsksOfTheMailService(t *testing.T) {
	w := newEmailWorld(t)
	var given time.Duration
	service := agentemail.NewService(w.store, bounded{w.domains, &given}, w.dns,
		agentemail.Config{MaxPending: 1}, func() time.Time { return w.now })

	_, err := service.Connect(context.WithoutCancel(t.Context()), w.a, by(w.a), "a.example", false)

	require.NoError(t, err)
	assert.Positive(t, given)
	assert.LessOrEqual(t, given, time.Minute)
}
