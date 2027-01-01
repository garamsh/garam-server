package integration_test

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/connection"
	"github.com/garamsh/garam-server/platform/internal/org"
	registrationpg "github.com/garamsh/garam-server/platform/internal/registration/postgres"
	"github.com/garamsh/garam/lib/grn"
)

// connectionCall records a call of the connection "drive" by bot that
// asker asked for.
func (w *accessLogWorld) connectionCall(t *testing.T, at time.Time, bot, asker grn.GRN, tool string, reads bool,
	allowedBy any, outcome string,
) {
	t.Helper()
	execSQL(t, w.p, `INSERT INTO audit_connection_calls
		(call_id, org_grn, bot_grn, run_id, askers, connection, tool, reads, allowed_by, outcome, at)
		VALUES ($1, $2, $3, $4, ARRAY[$5], 'drive', $6, $7, $8, $9, $10)`,
		uuid.New(), w.org.String(), bot.String(), uuid.New(), asker.String(), tool, reads, allowedBy, outcome, at)
}

func tools(page apigen.AccessLogPage) []string {
	out := []string{}
	for _, l := range page.Lines {
		if l.Call != nil {
			out = append(out, l.Call.Tool)
		}
	}
	slices.Sort(out)
	return out
}

// TestAccessLog_ACallOfAConnectionIsALine holds ADR-0477 decision 12:
// each recorded call is a line, with who asked, who allowed and how it
// ended, and the log's conditions hold of it.
func TestAccessLog_ACallOfAConnectionIsALine(t *testing.T) {
	w := newAccessLogWorld(t)
	w.server.WithRegistrations(registrationpg.New(w.p, keySpace(t, w.p)))
	helper := w.bobsBot(t, w.org, "reg-1")
	execSQL(t, w.p, `DELETE FROM registered_bot_access_traces`)
	execSQL(t, w.p, `DELETE FROM org_changes`)
	at := time.Now().UTC().Add(-time.Minute).Truncate(time.Microsecond)
	shared := grn.New(w.org.Identifier, "bot", "shared")
	w.connectionCall(t, at, helper, w.bob, "read", true, nil, "done")
	w.connectionCall(t, at, helper, w.bob, "refused", false, w.ada.String(), "denied")
	w.connectionCall(t, at, shared, w.ada, "sent", false, w.ada.String(), "done")
	w.changed(t, at, "connectors", "drive")

	status, page := w.get(t, w.ada, url.Values{"kind": {"connectors"}})
	require.Equal(t, http.StatusOK, status)
	require.Len(t, page.Lines, 4)
	assert.Equal(t, []string{"read", "refused", "sent"}, tools(page))
	for _, l := range page.Lines {
		if l.Call == nil || l.Call.Tool != "refused" {
			continue
		}
		assert.Equal(t, "connection.call", l.Event)
		assert.Equal(t, apigen.AccessLogResultDenied, l.Result)
		assert.Equal(t, helper.String(), *l.Who.Grn)
		assert.Equal(t, w.bob.String(), l.Owner.Grn)
		require.NotNil(t, l.AskedBy)
		assert.Equal(t, w.bob.String(), (*l.AskedBy)[0].Grn)
		require.NotNil(t, l.Call.AllowedBy)
		assert.Equal(t, w.ada.String(), l.Call.AllowedBy.Grn)
		assert.Equal(t, "denied", *l.Call.State)
		assert.Nil(t, l.Call.Reads)
		require.NotNil(t, l.Item)
	}

	for name, c := range map[string]struct {
		query url.Values
		want  []string
	}{
		"a person and their bot":     {url.Values{"who": {w.bob.String()}}, []string{"read", "refused"}},
		"one bot":                    {url.Values{"who": {shared.String()}}, []string{"sent"}},
		"a person's own acts":        {url.Values{"whoKind": {"person"}}, []string{}},
		"bots":                       {url.Values{"whoKind": {"bot"}}, []string{"read", "refused", "sent"}},
		"refusals":                   {url.Values{"result": {"denied"}}, []string{"refused"}},
		"allowed":                    {url.Values{"result": {"allowed"}}, []string{"read", "sent"}},
		"another kind":               {url.Values{"kind": {"members"}}, []string{}},
		"a search for the bot":       {url.Values{"q": {"Helper"}}, []string{"read", "refused"}},
		"before the calls were made": {url.Values{"to": {at.Add(-time.Hour).Format(time.RFC3339)}}, []string{}},
	} {
		status, page := w.get(t, w.ada, c.query)
		require.Equal(t, http.StatusOK, status, name)
		assert.Equal(t, c.want, tools(page), name)
	}

	// Lines of one time are each answered once however the pages are cut.
	var ids []string
	query := url.Values{"pageSize": {"1"}}
	for range 10 {
		status, page := w.get(t, w.ada, query)
		require.Equal(t, http.StatusOK, status)
		for _, l := range page.Lines {
			ids = append(ids, l.Id)
		}
		if page.NextPageToken == nil {
			break
		}
		query.Set("pageToken", *page.NextPageToken)
	}
	assert.Len(t, ids, 4, "%v", ids)
	slices.Sort(ids)
	assert.Len(t, slices.Compact(ids), 4)
}

// TestAccessLog_ACallGaramRefusedIsTheOnlyRefusal holds `result` to what
// is known: one ended otherwise may have reached the service.
func TestAccessLog_ACallGaramRefusedIsTheOnlyRefusal(t *testing.T) {
	w := newAccessLogWorld(t)
	at := time.Now().UTC().Add(-time.Minute).Truncate(time.Microsecond)
	shared := grn.New(w.org.Identifier, "bot", "shared")
	for tool, c := range map[string]struct{ outcome, reason string }{
		"waiting":       {"waiting", ""},
		"lapsed":        {"lapsed", ""},
		"sent_again":    {"ended", "blocked"},
		"bot_gone":      {"canceled", "bot_gone"},
		"no_rule":       {"canceled", "blocked"},
		"no_person":     {"canceled", "person_only"},
		"never_allowed": {"denied", "person_only"},
	} {
		w.connectionCall(t, at, shared, w.bob, tool, false, w.ada.String(), c.outcome)
		execSQL(t, w.p, `UPDATE audit_connection_calls SET reason = nullif($2, '') WHERE tool = $1`, tool, c.reason)
	}

	for result, want := range map[string][]string{
		"denied":  {"never_allowed", "no_person", "no_rule"},
		"allowed": {"bot_gone", "lapsed", "sent_again", "waiting"},
	} {
		status, page := w.get(t, w.ada, url.Values{"kind": {"connectors"}, "result": {result}})
		require.Equal(t, http.StatusOK, status)
		assert.Equal(t, want, tools(page), result)
		for _, l := range page.Lines {
			assert.Equal(t, result, string(l.Result), l.Call.Tool)
		}
	}

	// Who allowed a call finds it, whoever's bot made it.
	status, page := w.get(t, w.ada, url.Values{"who": {w.ada.String()}, "kind": {"connectors"}})
	require.Equal(t, http.StatusOK, status)
	assert.Len(t, page.Lines, 7)
}

// driveAlone is a store of connections that has "drive".
type driveAlone struct{ connection.Store }

func (driveAlone) List(context.Context, grn.GRN) ([]connection.Record, error) {
	return []connection.Record{{Name: "drive"}}, nil
}

// TestAccessLog_ACallsConnectionIsNamedToWhoReadsIt holds the item of a
// call, and the search for it, to who may read the connection.
func TestAccessLog_ACallsConnectionIsNamedToWhoReadsIt(t *testing.T) {
	w := newAccessLogWorld(t)
	w.server.WithConnections(connection.NewService(driveAlone{}, connection.Config{}))
	shared := grn.New(w.org.Identifier, "bot", "shared")
	w.connectionCall(t, time.Now().UTC().Add(-time.Minute), shared, w.bob, "sent", false, nil, "done")
	query := url.Values{"kind": {"connectors"}, "q": {"drive"}}

	status, page := w.get(t, w.ada, query)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, []string{"sent"}, tools(page))
	require.NotNil(t, page.Lines[0].Item)

	w.decisions.forbid(w.ada, org.ActionOrgRead)
	status, page = w.get(t, w.ada, query)
	require.Equal(t, http.StatusOK, status)
	assert.Empty(t, page.Lines)
	status, page = w.get(t, w.ada, url.Values{"kind": {"connectors"}})
	require.Equal(t, http.StatusOK, status)
	require.Len(t, page.Lines, 1)
	assert.Nil(t, page.Lines[0].Item)
}
