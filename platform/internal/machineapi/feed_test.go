package machineapi_test

import (
	"context"
	"io"
	"net/http"
	neturl "net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/bot"
	"github.com/garamsh/garam-server/platform/internal/machineapi"
	"github.com/garamsh/garam-server/platform/internal/policyfeed"
	"github.com/garamsh/garam/lib/grn"
)

// markGate is the wait of a route that creates a bot, answering the
// error the test sets and recording the marks it was asked about.
type markGate struct {
	policyfeed.Gate
	err    error
	marked [][]policyfeed.Entity
}

func (g *markGate) AwaitMarks(_ context.Context, marks []policyfeed.Entity) error {
	g.marked = append(g.marked, marks)
	return g.err
}

type creating struct {
	bot.ExecutionService
	creation bot.ManagedCreation
	created  bool
}

func (c *creating) CreateManaged(context.Context, grn.GRN, bot.ManagedCreationInput) (*bot.ManagedCreation, bool, error) {
	return &c.creation, c.created, nil
}

type enrolling struct {
	bot.SupervisorService
	result  bot.EnrollmentResult
	created bool
}

func (e *enrolling) Enroll(context.Context, bot.EnrollmentInput) (*bot.EnrollmentResult, bool, error) {
	return &e.result, e.created, nil
}

type admitting struct {
	bot.AdmissionService
	approval bot.EnrollmentApproval
	created  bool
}

func (a *admitting) Admit(context.Context, grn.GRN, bot.ApprovalID, bot.EnrollmentBinding) (*bot.EnrollmentApproval, bool, error) {
	return &a.approval, a.created, nil
}

// post sends a JSON body with headers and returns the status.
func post(t *testing.T, client *http.Client, url, body string, headers map[string]string) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

// TestBotCreatingRoutes_AnswerAfterThePolicyServiceHoldsTheBot
// holds that each machine route that writes asks the gate about
// exactly the marks its write raised and answers 503 at the bound
// while the change stays stored (ADR-0165), whether the request made
// the change or replayed it: a new bot's entity, a standalone
// enrollment's supervisor (a replacement's and a replay's included,
// ADR-0164), and the supervisor an admission's replacement takes the
// bot from. A replacement of an operator's bot raises no mark and
// asks nothing, so an older mark of the bot is not its answer to
// give.
//
// The clear gate is the control: the same request answers its own
// status, so the 503 is the wait and not the route. Without a gate the
// routes answer as before.
func TestBotCreatingRoutes_AnswerAfterThePolicyServiceHoldsTheBot(t *testing.T) {
	controller := operatorGRN("acme")
	newBot := botGRN("acme", "0a1b2c3d4e5f6071")
	botMark := policyfeed.Entity{Type: policyfeed.BotType, ID: newBot.String()}
	supervisor := grn.New("acme", "supervisor", "0a1b2c3d4e5f6071")
	supervisorMark := policyfeed.Entity{Type: policyfeed.SupervisorType, ID: supervisor.String()}
	approval := uuid.NewString()
	binding := `{"requestId":"r-1","placement":"managed","assignee":"` + controller.String() +
		`","operationRef":"ref-1"}`
	replacing := `{"requestId":"r-1","placement":"managed","assignee":"` + controller.String() +
		`","operationRef":"ref-1","replaces":{"bot":"` + newBot.String() +
		`","expectedAssignee":"` + controller.String() + `","expectedEpoch":"1"}}`
	enrollment := bot.EnrollmentResult{Placement: bot.PlacementManaged, Bot: newBot,
		Supervisor: supervisor, Epoch: 1}
	replaced := bot.ActivationID(uuid.New())

	type route struct {
		name    string
		build   func(created bool) *machineapi.Server
		path    string
		body    string
		headers map[string]string
		marks   []policyfeed.Entity
		status  int
	}
	creation := bot.ManagedCreation{Bot: newBot, Controller: controller, Epoch: 1}
	admitted := func(replaces *bot.Replacement) bot.EnrollmentApproval {
		return bot.EnrollmentApproval{
			Binding:  bot.EnrollmentBinding{Placement: bot.PlacementManaged, Replaces: replaces},
			Admitted: &creation,
		}
	}
	table := []route{
		{name: "createManagedBot", marks: []policyfeed.Entity{botMark}, status: http.StatusCreated,
			path:    "/operators/" + neturl.PathEscape(controller.String()) + "/managed-bots",
			body:    `{"requestId":"r-1","operationRef":"ref-1"}`,
			headers: map[string]string{"Garam-Contract-Version": bot.TokenEnrollmentContractVersion},
			build: func(created bool) *machineapi.Server {
				return machineapi.NewServer(nil, nil, nil, nil, nil, &recheck{}, nil, &creating{creation: creation, created: created}, nil, nil, nil)
			}},
		{name: "admitBotEnrollment new bot", marks: []policyfeed.Entity{botMark}, status: http.StatusCreated,
			path: "/bot-enrollment-approvals/" + approval + "/admission", body: binding,
			headers: map[string]string{"Garam-Contract-Version": bot.AdmissionContractVersion},
			build: func(created bool) *machineapi.Server {
				return machineapi.NewServer(nil, nil, nil, nil, nil, &recheck{}, nil, nil, nil, &admitting{approval: admitted(nil), created: created}, nil)
			}},
		{name: "admitBotEnrollment replacement of an operator", marks: nil, status: http.StatusCreated,
			path: "/bot-enrollment-approvals/" + approval + "/admission", body: replacing,
			headers: map[string]string{"Garam-Contract-Version": bot.AdmissionContractVersion},
			build: func(created bool) *machineapi.Server {
				return machineapi.NewServer(nil, nil, nil, nil, nil, &recheck{}, nil, nil, nil, &admitting{approval: admitted(&bot.Replacement{Bot: newBot, Assignee: controller, Epoch: 1}),
					created: created}, nil)
			}},
		{name: "admitBotEnrollment replacement of a supervisor", marks: []policyfeed.Entity{supervisorMark},
			status: http.StatusCreated,
			path:   "/bot-enrollment-approvals/" + approval + "/admission", body: replacing,
			headers: map[string]string{"Garam-Contract-Version": bot.AdmissionContractVersion},
			build: func(created bool) *machineapi.Server {
				return machineapi.NewServer(nil, nil, nil, nil, nil, &recheck{}, nil, nil, nil, &admitting{approval: admitted(&bot.Replacement{Bot: newBot, Assignee: supervisor, Epoch: 1}),
					created: created}, nil)
			}},
		{name: "enrollStandaloneBot new bot", marks: []policyfeed.Entity{supervisorMark, botMark}, status: http.StatusCreated,
			path: "/bot-enrollments", body: `{"requestId":"r-1"}`,
			headers: map[string]string{"Garam-Contract-Version": bot.CredentialStandaloneContractVersion,
				"Authorization": "Garam-Bootstrap secret"},
			build: func(created bool) *machineapi.Server {
				return machineapi.NewServer(nil, nil, nil, nil, nil, nil, nil, nil, &enrolling{result: enrollment, created: created}, nil, nil)
			}},
		{name: "enrollStandaloneBot replacement", marks: []policyfeed.Entity{supervisorMark}, status: http.StatusCreated,
			path: "/bot-enrollments", body: `{"requestId":"r-1"}`,
			headers: map[string]string{"Garam-Contract-Version": bot.CredentialStandaloneContractVersion,
				"Authorization": "Garam-Bootstrap secret"},
			build: func(created bool) *machineapi.Server {
				moved := enrollment
				moved.Replaced, moved.ReplacesActivation = true, &replaced
				return machineapi.NewServer(nil, nil, nil, nil, nil, nil, nil, nil, &enrolling{result: moved, created: created}, nil, nil)
			}},
		// A bot never activated has no activation to name, so the
		// answer's ReplacesActivation is nil as a new bot's is: the
		// store's Replaced is what tells them apart.
		{name: "enrollStandaloneBot replacement of a bot never activated",
			marks:  []policyfeed.Entity{supervisorMark},
			status: http.StatusCreated,
			path:   "/bot-enrollments", body: `{"requestId":"r-1"}`,
			headers: map[string]string{"Garam-Contract-Version": bot.CredentialStandaloneContractVersion,
				"Authorization": "Garam-Bootstrap secret"},
			build: func(created bool) *machineapi.Server {
				moved := enrollment
				moved.Replaced = true
				return machineapi.NewServer(nil, nil, nil, nil, nil, nil, nil, nil, &enrolling{result: moved, created: created}, nil, nil)
			}},
	}
	for _, r := range table {
		t.Run(r.name, func(t *testing.T) {
			gate := &markGate{}
			url, client := serveTLS(t, r.build(true).WithFeed(gate), controller)
			status := post(t, client, url+r.path, r.body, r.headers)
			require.Equal(t, r.status, status, "the change is in force")
			if len(r.marks) > 0 {
				assert.Equal(t, [][]policyfeed.Entity{r.marks}, gate.marked)
			} else {
				assert.Empty(t, gate.marked, "a move of an operator's bot raises nothing")
			}

			gate.err = policyfeed.ErrNotApplied
			status = post(t, client, url+r.path, r.body, r.headers)
			if len(r.marks) > 0 {
				assert.Equal(t, http.StatusServiceUnavailable, status, "the change is stored, not applied")
			} else {
				assert.Equal(t, r.status, status, "answered at once whatever an older mark says")
			}

			if len(r.marks) > 0 {
				replayURL, replayClient := serveTLS(t, r.build(false).WithFeed(gate), controller)
				assert.Equal(t, http.StatusServiceUnavailable,
					post(t, replayClient, replayURL+r.path, r.body, r.headers),
					"a replay waits too: the first request may have timed out")
			}

			noFeedURL, noFeed := serveTLS(t, r.build(true), controller)
			assert.Equal(t, r.status, post(t, noFeed, noFeedURL+r.path, r.body, r.headers), "without a gate")
		})
	}
}

// TestEnrollStandaloneBot_WaitsOnTheMarksTheEnrollmentRaised holds
// what the route waits on in each case, whole: the supervisor's mark
// always, and the bot's only when the enrollment created the bot,
// the replay of a creation included (the store's Replaced says which).
func TestEnrollStandaloneBot_WaitsOnTheMarksTheEnrollmentRaised(t *testing.T) {
	controller := operatorGRN("acme")
	newBot := botGRN("acme", "0a1b2c3d4e5f6071")
	supervisor := grn.New("acme", "supervisor", "0a1b2c3d4e5f6071")
	supervisorMark := policyfeed.Entity{Type: policyfeed.SupervisorType, ID: supervisor.String()}
	botMark := policyfeed.Entity{Type: policyfeed.BotType, ID: newBot.String()}
	enrollment := bot.EnrollmentResult{Placement: bot.PlacementStandalone, Bot: newBot,
		Supervisor: supervisor, Epoch: 1}
	replacement := enrollment
	replacement.Replaced = true

	table := []struct {
		name    string
		result  bot.EnrollmentResult
		created bool
		marks   []policyfeed.Entity
	}{
		{name: "new", result: enrollment, created: true, marks: []policyfeed.Entity{supervisorMark, botMark}},
		{name: "replaced", result: replacement, created: true, marks: []policyfeed.Entity{supervisorMark}},
		{name: "replayed new", result: enrollment, marks: []policyfeed.Entity{supervisorMark, botMark}},
		{name: "replayed replacement", result: replacement, marks: []policyfeed.Entity{supervisorMark}},
	}
	for _, c := range table {
		t.Run(c.name, func(t *testing.T) {
			gate := &markGate{}
			srv := machineapi.NewServer(nil, nil, nil, nil, nil, nil, nil, nil, &enrolling{result: c.result, created: c.created}, nil, nil).WithFeed(gate)
			url, client := serveTLS(t, srv, controller)
			status := post(t, client, url+"/bot-enrollments", `{"requestId":"r-1"}`,
				map[string]string{"Garam-Contract-Version": bot.CredentialStandaloneContractVersion,
					"Authorization": "Garam-Bootstrap secret"})
			assert.Contains(t, []int{http.StatusOK, http.StatusCreated}, status)
			assert.Equal(t, [][]policyfeed.Entity{c.marks}, gate.marked)
		})
	}
}
