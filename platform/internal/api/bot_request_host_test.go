package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam/lib/grn"
)

// TestHostBotCreationRequest_ThePersonsAcceptanceIsTheApproval holds the
// member's routes of ADR-0315: hosting passes the signed-in person and
// the request to the service, asks no role, and answers where to spend
// the approval; giving back waits for the supervisor's delete; and an
// isolation outside the two a host reports is refused before the
// service is asked.
func TestHostBotCreationRequest_ThePersonsAcceptanceIsTheApproval(t *testing.T) {
	f := newFixture(t)
	person := f.sessionCookieFor(t, "ada-sub", "Ada")
	ada := userGRNOf("ada-sub")
	request := uuid.NewString()
	hosted := grn.New("acme", bot.ServiceType, "0a1b2c3d4e5f6071")
	supervisor := grn.New("acme", bot.ServiceTypeSupervisor, "1a1b2c3d4e5f6071")
	expires := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	f.standalone.EXPECT().Host(mock.Anything, mock.MatchedBy(func(in bot.HostInput) bool {
		return in.Actor == ada && in.BotRequest == request && in.RequestID == "pc-1" && in.HostName == "laptop"
	})).Return(&bot.Enrollment{
		ID: bot.EnrollmentID(uuid.New()), Placement: bot.PlacementDirect, Bot: hosted, Supervisor: supervisor,
		HostName: "laptop", ExpiresAt: expires,
	}, true, nil).Once()

	rec := f.do(t, "POST", "/me/bot-creation-requests/"+request+"/host", `{"requestId":"pc-1","hostName":"laptop",`+
		`"expiresAt":"`+expires.Format(time.RFC3339)+`","secretSha256":"`+strings.Repeat("ab", 32)+`"}`, person)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var got apigen.BotCreationHostEnrollment
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	assert.Equal(t, hosted.String(), got.BotGrn)
	assert.Equal(t, "https://machine.garam.test/bot-enrollments", got.EnrollmentUrl)

	gate := &recordingGate{}
	f.server.WithFeed(gate)
	f.standalone.EXPECT().Unhost(mock.Anything, ada, request).Return(supervisor, nil).Once()
	rec = f.do(t, "DELETE", "/me/bot-creation-requests/"+request+"/host", "", person)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	assert.Equal(t, [][]policyfeed.Entity{{{Type: policyfeed.SupervisorType, ID: supervisor.String()}}}, gate.marked)

	f.standalone.EXPECT().SetHostIsolation(mock.Anything, ada, request, bot.IsolationIsolated).Return(nil).Once()
	rec = f.do(t, "PUT", "/me/bot-creation-requests/"+request+"/host/isolation", `{"isolation":"isolated"}`, person)
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	rec = f.do(t, "PUT", "/me/bot-creation-requests/"+request+"/host/isolation", `{"isolation":"unknown"}`, person)
	assert.Equal(t, http.StatusBadRequest, rec.Code, "unknown is what no report leaves")
}
