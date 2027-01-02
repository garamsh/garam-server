package api_test

import (
	"context"
	"log/slog"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/botrun"
	"github.com/garamsh/garam-server/platform/internal/listfilter"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam-server/platform/internal/registration"
	"github.com/garamsh/garam/lib/grn"
)

// namedReaders is the rows that say who reads a bot's email.
type namedReaders struct {
	agentemail.Mailboxes
	named, gone map[grn.GRN]bool
}

func (n namedReaders) PolicyKnows(_ context.Context, bot grn.GRN) (bool, error) {
	return !n.gone[bot], nil
}

func (n namedReaders) MayRead(_ context.Context, _, _, person grn.GRN) (bool, error) {
	return n.named[person], nil
}

// countedEmail is a bot's email that tells how often it was read.
type countedEmail struct{ read *int }

func (c countedEmail) Threads(context.Context, grn.GRN, grn.GRN, agentemail.Folder, listfilter.Filter) ([]agentemail.Thread, error) {
	*c.read++
	return []agentemail.Thread{{ID: uuid.New()}}, nil
}

func (c countedEmail) Thread(context.Context, grn.GRN, grn.GRN, uuid.UUID, listfilter.Filter) (agentemail.Thread, []agentemail.Message, bool, error) {
	*c.read++
	return agentemail.Thread{ID: uuid.New()}, nil, false, nil
}

// listedSends is the sends of a bot that has none.
type listedSends struct{ agentemail.Sends }

func (listedSends) List(context.Context, grn.GRN, grn.GRN, agentemail.SendQuery) ([]agentemail.Send, error) {
	return nil, nil
}

// emailRead is a bot whose email member-sub reads, and a run of it that
// member-sub asked in.
type emailRead struct {
	runReading
	readers map[grn.GRN]bool
	read    *int
	denied  map[grn.GRN]bool
	gone    map[grn.GRN]bool
}

func newEmailRead(t *testing.T) emailRead {
	t.Helper()
	d := newEmailReadSendingNone(t)
	d.f.server.WithEmailSends(&agentemail.Outbound{Sends: listedSends{}, Logger: slog.New(slog.DiscardHandler)})
	return d
}

// newEmailReadSendingNone is newEmailRead of a server that sends no email.
func newEmailReadSendingNone(t *testing.T) emailRead {
	t.Helper()
	d := emailRead{runReading: newRunReading(t), readers: map[grn.GRN]bool{}, read: new(int), denied: map[grn.GRN]bool{}, gone: map[grn.GRN]bool{}}
	d.readers[userGRNOf("member-sub")] = true
	d.f.probe = func(q policydecision.Question) bool {
		return q.Action != org.ActionEmailRead || !d.denied[q.Subject]
	}
	d.f.grants = d.f.probe
	d.held.askers = []string{userGRNOf("member-sub").String()}
	d.f.server.
		WithAgentEmail(agentemail.NewRecipients(namedReaders{named: d.readers, gone: d.gone}), nil).
		WithEmailReading(countedEmail{read: d.read})
	return d
}

// emailPaths are the reads of a bot's email.
func (d emailRead) emailPaths() []string {
	base := "/bots/" + d.slug + "/email/"
	return []string{d.f.path(base + "threads"), d.f.path(base + "threads/" + uuid.NewString())}
}

// asBot is the status of the bot's own read in a run a person began.
func (d emailRead) asBot(t *testing.T, path string) int {
	t.Helper()
	run := botrun.Standing{ID: uuid.NewString(), Kind: botrun.KindOwner, ByPerson: true}
	d.runs.standing[run.ID] = run
	return d.send(t, http.MethodGet, path, "", d.issueRun(t, run.ID, org.ActionEmailRead), d.proving).Code
}

// ADR-0476 decision 20: a bot reads its email in a run only where every
// one who asked in it reads it, by the rows and by the policy, and to
// anybody else there is no thread.
func TestBotEmailThreads_ATokenReadsWhatEveryAskerOfItsRunReads(t *testing.T) {
	second := userGRNOf("reader-sub")
	for name, refuse := range map[string]func(emailRead){
		"an asker the rows do not name": func(d emailRead) { delete(d.readers, userGRNOf("member-sub")) },
		"an asker the policy denies":    func(d emailRead) { d.denied[userGRNOf("member-sub")] = true },
		"a second asker the rows do not name": func(d emailRead) {
			d.held.askers = append(d.held.askers, second.String())
		},
		"a second asker the policy denies": func(d emailRead) {
			d.held.askers = append(d.held.askers, second.String())
			d.readers[second], d.denied[second] = true, true
		},
		"a run nobody asked in": func(d emailRead) { d.held.askers = nil },
		"the bot itself, which the policy denies": func(d emailRead) {
			probe := func(q policydecision.Question) bool {
				return q.Action != org.ActionEmailRead || (q.Subject != d.bot && q.Actor != d.bot)
			}
			d.f.probe, d.f.grants = probe, probe
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := newEmailRead(t)
			for _, path := range d.emailPaths() {
				require.Equal(t, http.StatusOK, d.asBot(t, path), "control: %s", path)
			}
			refuse(d)
			*d.read = 0
			for _, path := range d.emailPaths() {
				assert.Equal(t, http.StatusNotFound, d.asBot(t, path), path)
			}
			assert.Zero(t, *d.read)
		})
	}
}

func TestBotEmailThreads_ATokenReadsAsItsOwnBotWithTheActionInARun(t *testing.T) {
	d := newEmailRead(t)
	theirs := d.f.path("/bots/theirs/email/threads")

	assert.Equal(t, http.StatusNotFound, d.asBot(t, theirs), "another bot's")
	for _, path := range d.emailPaths() {
		assert.Equal(t, http.StatusNotFound,
			d.send(t, http.MethodGet, path, "", d.issueFor(t, d.bot, org.ActionEmailRead), d.proving).Code, "no run")
		run := botrun.Standing{ID: uuid.NewString(), Kind: botrun.KindOwner, ByPerson: true}
		d.runs.standing[run.ID] = run
		assert.Equal(t, http.StatusForbidden,
			d.send(t, http.MethodGet, path, "", d.issueRun(t, run.ID, org.ActionEmailSend), d.proving).Code,
			"a scope without the action")
	}
	assert.Zero(t, *d.read)
}

// A run that goes by itself is given no email, which bears the mark of
// outside words: a list says how much it left out and a thread is
// refused.
func TestBotEmailThreads_ARunThatGoesByItselfIsGivenNone(t *testing.T) {
	d := newEmailRead(t)

	list := d.as(t, byItself, http.MethodGet, "/bots/"+d.slug+"/email/threads", "")
	require.Equal(t, http.StatusOK, list.Code, list.Body.String())
	assert.Empty(t, decodeBody[apigen.EmailThreadPage](t, list).Threads)
	assert.Equal(t, "1", list.Header().Get(leftOut))

	thread := d.as(t, byItself, http.MethodGet, "/bots/"+d.slug+"/email/threads/"+uuid.NewString(), "")
	assert.Equal(t, http.StatusForbidden, thread.Code, thread.Body.String())
}

func TestBotEmailThreads_APersonReadsWhatTheRowsAndThePolicyLetThem(t *testing.T) {
	member := userGRNOf("member-sub")
	for name, refuse := range map[string]func(emailRead){
		"a member the rows do not name": func(d emailRead) { delete(d.readers, member) },
		"a member the policy denies":    func(d emailRead) { d.denied[member] = true },
	} {
		t.Run(name, func(t *testing.T) {
			d := newEmailRead(t)
			paths := append(d.emailPaths(), d.f.path("/bots/"+d.slug+"/email/sends"))
			for _, path := range paths {
				rec := d.f.do(t, http.MethodGet, path, "", d.f.member)
				require.Equal(t, http.StatusOK, rec.Code, "control: %s %s", path, rec.Body.String())
			}
			refuse(d)
			*d.read = 0
			for _, path := range paths {
				rec := d.f.do(t, http.MethodGet, path, "", d.f.member)
				assert.Equal(t, http.StatusNotFound, rec.Code, "%s %s", path, rec.Body.String())
			}
			assert.Zero(t, *d.read)
		})
	}
}

// A server that sends none still answers what came.
func TestBotEmailThreads_AreReadWhereNothingIsSent(t *testing.T) {
	d := newEmailReadSendingNone(t)

	for _, path := range d.emailPaths() {
		rec := d.f.do(t, http.MethodGet, path, "", d.f.member)
		assert.Equal(t, http.StatusOK, rec.Code, "%s %s", path, rec.Body.String())
	}
}

// The policy decides nothing on a bot that is gone: its email is asked
// on the organization, where a rule that forbids still holds.
func TestBotEmailThreads_OfABotThatIsGoneAreAskedOnTheOrganization(t *testing.T) {
	d := newEmailRead(t)
	o := grn.Org(d.f.slug)
	bot := registration.NewBotGRN(o, d.slug)
	var denyOrg bool
	probe := func(q policydecision.Question) bool {
		if q.Action != org.ActionEmailRead {
			return true
		}
		return q.Resource == o && !denyOrg
	}
	d.f.probe, d.f.grants = probe, probe
	paths := append(d.emailPaths(), d.f.path("/bots/"+d.slug+"/email/sends"))
	status := func(path string) int { return d.f.do(t, http.MethodGet, path, "", d.f.member).Code }

	for _, path := range paths {
		assert.Equal(t, http.StatusNotFound, status(path), "a bot that is there is asked of itself: %s", path)
	}
	d.gone[bot] = true
	for _, path := range paths {
		assert.Equal(t, http.StatusOK, status(path), path)
	}
	denyOrg = true
	for _, path := range paths {
		assert.Equal(t, http.StatusNotFound, status(path), path)
	}
}
