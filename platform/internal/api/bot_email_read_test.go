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

func (c countedEmail) Thread(context.Context, grn.GRN, grn.GRN, uuid.UUID, listfilter.Filter) (agentemail.Thread, []agentemail.Message, *listfilter.Cursor, error) {
	*c.read++
	return agentemail.Thread{ID: uuid.New()}, nil, nil, nil
}

// listedSends is a bot's sends, which tell how often they were read.
type listedSends struct {
	agentemail.Sends
	read *int
}

func (l listedSends) List(context.Context, grn.GRN, grn.GRN, agentemail.SendQuery) ([]agentemail.Send, error) {
	*l.read++
	return []agentemail.Send{{Key: uuid.New()}}, nil
}

func (l listedSends) Get(context.Context, grn.GRN, grn.GRN, uuid.UUID) (agentemail.Send, error) {
	*l.read++
	return agentemail.Send{}, nil
}

func (l listedSends) File(context.Context, grn.GRN, grn.GRN, uuid.UUID, int) (agentemail.OutFile, error) {
	*l.read++
	return agentemail.OutFile{Name: "a.txt", Content: []byte("sent")}, nil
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
	d.f.server.WithEmailSends(&agentemail.Outbound{Sends: listedSends{read: d.read}, Logger: slog.New(slog.DiscardHandler)})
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

// threadPaths are the reads of a bot's threads.
func (d emailRead) threadPaths() []string {
	base := "/bots/" + d.slug + "/email/"
	return []string{d.f.path(base + "threads"), d.f.path(base + "threads/" + uuid.NewString())}
}

// sendPaths are the reads of what a bot sent.
func (d emailRead) sendPaths() []string {
	one := "/bots/" + d.slug + "/email/sends"
	of := one + "/" + uuid.NewString()
	return []string{d.f.path(one), d.f.path(of), d.f.path(of + "/attachments/1")}
}

// emailPaths are the reads of a bot's email.
func (d emailRead) emailPaths() []string {
	return append(d.threadPaths(), d.sendPaths()...)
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

	sends := d.as(t, byItself, http.MethodGet, "/bots/"+d.slug+"/email/sends", "")
	require.Equal(t, http.StatusOK, sends.Code, sends.Body.String())
	assert.Empty(t, decodeBody[apigen.EmailSendPage](t, sends).Sends)
	assert.Equal(t, "1", sends.Header().Get(leftOut))

	one := "/bots/" + d.slug + "/email/sends/" + uuid.NewString()
	for _, path := range []string{one, one + "/attachments/1"} {
		rec := d.as(t, byItself, http.MethodGet, path, "")
		assert.Equal(t, http.StatusForbidden, rec.Code, "%s %s", path, rec.Body.String())
	}
}

// ADR-0482 decision 16: a bot's token reads what waits and answers none
// of it.
func TestBotEmailSends_ATokenAnswersNoSend(t *testing.T) {
	d := newEmailRead(t)
	run := botrun.Standing{ID: uuid.NewString(), Kind: botrun.KindOwner, ByPerson: true}
	d.runs.standing[run.ID] = run
	path := d.f.path("/bots/" + d.slug + "/email/sends/" + uuid.NewString() + "/answer")

	rec := d.send(t, http.MethodPost, path, `{"answer":"send","revision":1}`,
		d.issueRun(t, run.ID, org.ActionEmailRead, org.ActionEmailSend), d.proving)

	assert.Contains(t, []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound}, rec.Code, rec.Body.String())
	assert.Zero(t, *d.read)
}

func TestBotEmailThreads_APersonReadsWhatTheRowsAndThePolicyLetThem(t *testing.T) {
	member := userGRNOf("member-sub")
	for name, refuse := range map[string]func(emailRead){
		"a member the rows do not name": func(d emailRead) { delete(d.readers, member) },
		"a member the policy denies":    func(d emailRead) { d.denied[member] = true },
	} {
		t.Run(name, func(t *testing.T) {
			d := newEmailRead(t)
			paths := d.emailPaths()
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

	for _, path := range d.threadPaths() {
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
	paths := d.emailPaths()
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
