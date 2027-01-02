package integration_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	outboxmemory "github.com/garamsh/garam-server/platform/internal/agentemail/outbox/memory"
	agentemailpg "github.com/garamsh/garam-server/platform/internal/agentemail/postgres"
	blobmemory "github.com/garamsh/garam-server/platform/internal/blob/memory"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/org"
)

func TestAgentEmailSend_ReadsTheRunAsItStandsWhenItRecords(t *testing.T) {
	w := newSendWorld(t, roomy)
	run := func(kind string, outside, byPerson bool) string {
		var id uuid.UUID
		require.NoError(t, w.pool.QueryRow(t.Context(), `INSERT INTO bot_runs (org_grn, bot_grn, kind, outside, by_person)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`, w.a.String(), w.cluster.String(), kind, outside, byPerson).Scan(&id))
		return id.String()
	}
	// The request says a person began it and nothing came from outside,
	// and the run's row decides.
	asking := func(id string) agentemail.Making {
		m := w.making("kim@elsewhere.test")
		m.Asking = agentemail.Asking{Run: id, PersonBegan: true}
		return m
	}
	for name, of := range map[string]struct {
		id   string
		want agentemail.SendState
	}{
		"an automation of the desktop's": {run("owner", false, false), agentemail.SendWaiting},
		"the owner's own words":          {run("owner", false, true), agentemail.SendSending},
		"a chat":                         {run("chat", false, false), agentemail.SendSending},
		"a chat marked since":            {run("chat", true, false), agentemail.SendWaiting},
	} {
		got := w.sent(asking(of.id))
		assert.Equal(t, of.want, got.State, name)
		assert.Equal(t, of.want == agentemail.SendWaiting, got.Automatic || len(got.Why) > 0, name)
	}
	ended := run("chat", false, false)
	execSQL(t, w.pool, `UPDATE bot_runs SET ended_at = now(), ended = 'done' WHERE id = $1`, ended)
	_, _, err := w.ask(asking(ended))
	assert.ErrorIs(t, err, botrun.ErrOver)
}

func TestAgentEmailSend_HoldsHowManyWaitAtOnce(t *testing.T) {
	w := newSendWorld(t, roomy)
	waiting := func() error {
		m := w.making("kim@elsewhere.test")
		m.Asking = agentemail.Asking{}
		_, _, err := w.ask(m)
		return err
	}
	for range agentemail.MaxWaitingPerBot {
		require.NoError(t, waiting())
	}
	var limited *agentemail.SendLimited
	require.ErrorAs(t, waiting(), &limited, "the bot's")
	assert.InDelta(t, agentemail.LapsesAfter.Seconds(), limited.RetryAfter.Seconds(), 60)
	w.sent(w.making("kim@elsewhere.test"))

	// The organization's: other bots have as many between them.
	execSQL(t, w.pool, `UPDATE email_sends SET bot_grn = 'grn:acme/iam/bot/other0' WHERE state = 'waiting'`)
	execSQL(t, w.pool, `INSERT INTO email_sends SELECT (jsonb_populate_record(s, jsonb_build_object(
			'key', gen_random_uuid(), 'id', gen_random_uuid(), 'bot_grn', 'grn:acme/iam/bot/other' || n))).*
		FROM email_sends s, generate_series(1, 9) AS n WHERE s.state = 'waiting'`)
	require.Equal(t, agentemail.MaxWaitingPerOrg, w.count(`email_sends WHERE state = 'waiting'`))
	require.ErrorAs(t, waiting(), &limited, "the organization's")
	assert.Equal(t, agentemail.MaxWaitingPerOrg, w.count(`email_sends WHERE state = 'waiting'`))
}

func TestAgentEmailSend_KeepsWithinTheStorageAndKeysTheRequestsDigest(t *testing.T) {
	w := newSendWorld(t, roomy)
	space := &room{left: 1 << 30, limit: 1 << 30}
	w.sends = w.sends.WithFiles(blobmemory.New(), space)
	m := w.making("kim@elsewhere.test")
	w.sent(m)

	asked, err := json.Marshal(m.Asked)
	require.NoError(t, err)
	plain := sha256.Sum256(asked)
	var stored []byte
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT request_digest FROM email_sends`).Scan(&stored))
	assert.NotEqual(t, plain[:], stored)
	// Nor is it the digest anyone could make without the organization's key.
	unkeyed := hmac.New(sha256.New, nil)
	unkeyed.Write(append([]byte("send request\n"), asked...))
	assert.NotEqual(t, unkeyed.Sum(nil), stored)

	// An email with nothing attached takes storage too.
	space.left = 10
	_, _, err = w.ask(w.making("kim@elsewhere.test"))
	assert.ErrorIs(t, err, agentemail.ErrNoRoom)
	assert.Equal(t, 1, w.count(`email_sends`))
	assert.Equal(t, 1, w.count(`email_threads`))
}

func TestAgentEmailSend_AtMostOnceForRequestsAtOnce(t *testing.T) {
	w := newSendWorld(t, agentemail.SendLimits{Bot: 2, Org: 100, Deployment: 100})
	together := func(of ...agentemail.Making) (made, refused int) {
		t.Helper()
		type answer struct {
			created bool
			err     error
		}
		answers := make(chan answer)
		for _, m := range of {
			go func() {
				_, created, err := w.ask(m)
				answers <- answer{created, err}
			}()
		}
		for range of {
			a := <-answers
			switch {
			case a.err != nil:
				refused++
			case a.created:
				made++
			}
		}
		return made, refused
	}
	same := w.making("kim@elsewhere.test")
	made, refused := together(same, same)
	assert.Equal(t, 1, made)
	assert.Zero(t, refused)

	made, refused = together(w.making("lee@elsewhere.test"), w.making("sam@elsewhere.test"))
	assert.Equal(t, 1, made, "one address is left of the day's two")
	assert.Equal(t, 1, refused)
}

func TestAgentEmailSend_ClosesWhatHasNotGoneWhenItsDomainEnds(t *testing.T) {
	w := newSendWorld(t, roomy)
	m := w.making("kim@elsewhere.test")
	m.Asking = agentemail.Asking{}
	w.sent(m)
	execSQL(t, w.pool, `UPDATE email_domains SET state = 'doubted'`)
	require.Equal(t, agentemail.SendDelayed, w.sent(w.making("lee@elsewhere.test")).State)

	_, err := w.store.End(t.Context(), w.a, w.domain.ID, time.Now())
	require.NoError(t, err)

	assert.Equal(t, 2, w.count(`email_sends WHERE state = 'refused'`), "a domain connected again sends neither")
	assert.Zero(t, w.count(`inbox_rows WHERE kind = 'request'`))
	assert.Equal(t, 2, w.count(`inbox_rows WHERE kind = 'event' AND owner_grn = '`+w.cluster.String()+`'`),
		"the bot is told of what waited and of what was delayed")
}

// One organization's sends that keep failing do not keep another's from
// being looked at.
func TestAgentEmailSend_TakesAnOrganizationInTurnWithTheRest(t *testing.T) {
	w := newSendWorld(t, roomy)
	for range 3 {
		m := w.making("kim@elsewhere.test")
		m.Asking = agentemail.Asking{}
		w.sent(m)
	}
	execSQL(t, w.pool, `UPDATE email_sends SET created_at = now() - interval '9 days', state_at = now() - interval '9 days'`)
	// Another organization's, waiting since after all of them.
	// Only the row is read, so a copy of a key stands for its own.
	execSQL(t, w.pool, `INSERT INTO cowork_space_keys (org_grn, version, wrapped)
		SELECT $1, version, wrapped FROM cowork_space_keys WHERE owner_grn = $2
		ON CONFLICT DO NOTHING`, w.b.String(), w.a.String())
	execSQL(t, w.pool, `WITH thread AS (
			INSERT INTO email_threads (id, org_grn, bot_grn, created_at, last_at)
			VALUES (gen_random_uuid(), $1::text, 'grn:globex/iam/bot/one', now(), now()) RETURNING id)
		INSERT INTO email_sends SELECT (jsonb_populate_record(s, jsonb_build_object('key', gen_random_uuid(),
			'id', gen_random_uuid(), 'org_grn', $1::text, 'bot_grn', 'grn:globex/iam/bot/one', 'thread_id', thread.id,
			'created_at', now() - interval '8 days', 'state_at', now() - interval '8 days'))).*
		FROM email_sends s, thread LIMIT 1`, w.b.String())

	due, err := w.sends.Due(t.Context())

	require.NoError(t, err)
	require.Len(t, due, 4)
	assert.Equal(t, w.b, due[1].Org, "its first comes before the others' second")
}

func TestAgentEmailSend_LetsADelayedSendGoOnlyAsThePolicySays(t *testing.T) {
	w := newSendWorld(t, roomy)
	execSQL(t, w.pool, `UPDATE email_domains SET state = 'doubted'`)
	m := w.making("kim@elsewhere.test")
	require.Equal(t, agentemail.SendDelayed, w.sent(m).State)
	execSQL(t, w.pool, `UPDATE email_domains SET state = 'connected'`)
	advance := func(permit agentemail.Permit) (bool, agentemail.SendState) {
		_, handOver, err := w.sends.Advance(t.Context(), agentemail.DueSend{
			Org: w.a, Bot: w.cluster, ID: m.Asked.ID, Delayed: true, Permit: permit,
		})
		require.NoError(t, err)
		got, err := w.sends.Get(t.Context(), w.a, w.cluster, m.Asked.ID)
		require.NoError(t, err)
		return handOver, got.State
	}

	handOver, state := advance(agentemail.PermitUnasked)
	assert.False(t, handOver)
	assert.Equal(t, agentemail.SendDelayed, state)
	handOver, state = advance(agentemail.PermitRefused)
	assert.False(t, handOver)
	assert.Equal(t, agentemail.SendFailed, state)
}

func TestAgentEmailSend_NamesItsOrganizationToTheServiceByNoNameOfIts(t *testing.T) {
	w := newSendWorld(t, roomy)
	one, err := w.sends.Division(t.Context(), w.a)
	require.NoError(t, err)
	again, err := w.sends.Division(t.Context(), w.a)
	require.NoError(t, err)
	other, err := w.sends.Division(t.Context(), w.b)
	require.NoError(t, err)

	assert.Equal(t, one, again)
	assert.NotEqual(t, one, other)
	assert.True(t, strings.HasPrefix(one, "garam-"), one)
	assert.NotContains(t, one, "acme")
}

func TestAgentEmailHTTP_ThePolicyIsAskedOfTheBotWithItsOwnerEachTimeAnEmailMayGo(t *testing.T) {
	h := newEmailHTTP(t)
	outbox := outboxmemory.New()
	sends := agentemailpg.NewSends(h.p, keySpace(t, h.p),
		agentemail.SendLimits{Bot: 100, Org: 100, Deployment: 100}, stopAt, time.Now)
	out := &agentemail.Outbound{Sends: sends, Standing: sends, Outbox: outbox, Logger: slog.New(slog.DiscardHandler)}
	h.api.WithEmailSends(out)
	_, body := h.privateBot("allow", nil)
	ask := func() (int, map[string]any) {
		status, _, got := h.do("bot", http.MethodPost, privateSends, body("kim@elsewhere.test"))
		return status, got
	}
	press := func(id any) (int, map[string]any) {
		status, _, got := h.do("ada", http.MethodPost, privateSends+"/"+id.(string)+"/answer",
			map[string]any{"answer": "send", "revision": 1})
		return status, got
	}
	status, held := ask()
	require.Equal(t, http.StatusCreated, status, held)
	execSQL(t, h.p, `UPDATE email_domains SET state = 'doubted'`)
	status, delayed := ask()
	require.Equal(t, http.StatusCreated, status, delayed)
	status, pressed := press(delayed["id"])
	require.Equal(t, http.StatusOK, status, pressed)
	require.Equal(t, "delayed", pressed["state"])
	execSQL(t, h.p, `UPDATE email_domains SET state = 'connected'`)

	h.decisions.forbid(mustGRN(t, adaGRN), org.ActionEmailSend)

	status, got := ask()
	assert.Equal(t, http.StatusForbidden, status, "asked: %v", got)
	status, got = press(held["id"])
	assert.Equal(t, http.StatusForbidden, status, "pressed: %v", got)
	// One pass of the sweep runs and the next is an hour away.
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	out.Sweep(ctx, time.Hour, func(err error) { t.Error(err) })

	assert.Empty(t, outbox.Sent())
	states := map[string]int{}
	rows, err := h.p.Query(t.Context(), `SELECT state FROM email_sends`)
	require.NoError(t, err)
	for rows.Next() {
		var state string
		require.NoError(t, rows.Scan(&state))
		states[state]++
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, map[string]int{"waiting": 1, "failed": 1}, states)
}
