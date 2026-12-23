package api_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apigen "github.com/garamsh/garam-server/platform/api"
	"github.com/garamsh/garam-server/platform/internal/message"
	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam-server/platform/internal/policydecision"
	"github.com/garamsh/garam/lib/grn"
)

// mailingBots is a declared bot of the organization that mails its
// registered one, and whom the policy service refuses.
type mailingBots struct {
	delegatedRead
	declaredBot grn.GRN
	asked       []policydecision.Question
	// refused is the action the policy service refuses, or "".
	refused string
}

func newMailingBots(t *testing.T) *mailingBots {
	t.Helper()
	b := &mailingBots{delegatedRead: newDelegatedRead(t, deskSession{})}
	b.declared.live = true
	b.declaredBot = grn.New(b.f.slug, "bot", "decl-1")
	b.f.store.declared = map[grn.GRN]bool{b.declaredBot: true}
	b.f.grants = func(q policydecision.Question) bool {
		if q.Action != message.ActionSend && q.Action != org.ActionBotRead {
			return false
		}
		b.asked = append(b.asked, q)
		return b.refused != q.Action && q.Resource.ServiceType == "bot"
	}
	return b
}

// as is a request of the bot named slug with its token for scope.
func (b *mailingBots) as(t *testing.T, bot grn.GRN, method, rest, body string, scope ...string) *httptest.ResponseRecorder {
	t.Helper()
	token := b.issueDeclaredFor(t, scope...)
	if bot == b.bot {
		token = b.issueFor(t, bot, scope...)
	}
	return b.send(t, method, b.f.path("/registered-bots/"+rest), body, token, b.proving)
}

// TestBotMail_ADeclaredAndARegisteredBotMailEachOther holds ADR-0388:
// the mail is stored for the bot the path names alone, the policy
// service is asked for the owner and the bot, on the way there and on
// the answer, and the owner is marked for the record of the send.
func TestBotMail_ADeclaredAndARegisteredBotMailEachOther(t *testing.T) {
	b := newMailingBots(t)

	rec := b.as(t, b.declaredBot, "POST", b.slug+"/mail", `{"body":"Ship it?"}`, message.ActionSend)

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Equal(t, []policydecision.Question{
		{Subject: orgGRNOf(b.f.slug), Actor: b.declaredBot, Action: org.ActionBotRead, Resource: b.bot},
		{Subject: orgGRNOf(b.f.slug), Actor: b.declaredBot, Action: message.ActionSend, Resource: b.bot},
	}, b.asked)
	assert.Equal(t, []grn.GRN{orgGRNOf(b.f.slug)}, b.f.store.owners)

	rec = b.as(t, b.bot, "GET", b.slug+"/mail", "", message.ActionSend)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	waiting := decodeBody[apigen.BotMailList](t, rec).Mail
	require.Len(t, waiting, 1)
	assert.Equal(t, b.declaredBot.String(), waiting[0].Person)
	assert.Equal(t, apigen.BotMailStandingInOrg, waiting[0].Standing)
	rec = b.as(t, b.declaredBot, "GET", "decl-1/mail", "", message.ActionSend)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Empty(t, decodeBody[apigen.BotMailList](t, rec).Mail, "the mail is not its writer's to read")

	reply := b.slug + "/mail/" + waiting[0].Id + "/reply"
	b.refused = message.ActionSend
	rec = b.as(t, b.bot, "POST", reply, `{"body":"Yes."}`, message.ActionSend)
	assert.Contains(t, []int{http.StatusForbidden, http.StatusNotFound}, rec.Code, "an answer to a bot is asked as mail to it")
	b.refused = ""
	rec = b.as(t, b.bot, "POST", reply, `{"body":"Yes."}`, message.ActionSend)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	rec = b.as(t, b.declaredBot, "GET", "decl-1/mail", "", message.ActionSend)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	answers := decodeBody[apigen.BotMailList](t, rec).Mail
	require.Len(t, answers, 1)
	assert.Equal(t, b.bot.String(), answers[0].Person)
	assert.Equal(t, waiting[0].Id, *answers[0].InReplyTo)
}

func TestBotMail_ABotReachesNoOtherBotsMailAndNoOtherOrganization(t *testing.T) {
	b := newMailingBots(t)
	for name, c := range map[string]struct {
		method, rest, body string
		scope              string
		want               int
	}{
		"another bot's mail":      {"GET", b.slug + "/mail", "", message.ActionSend, http.StatusNotFound},
		"taking another bot's":    {"POST", b.slug + "/mail/m1/taking", "", message.ActionSend, http.StatusNotFound},
		"answering another bot's": {"POST", b.slug + "/mail/m1/reply", `{"body":"x"}`, message.ActionSend, http.StatusNotFound},
		"itself":                  {"POST", "decl-1/mail", `{"body":"x"}`, message.ActionSend, http.StatusBadRequest},
		"a bot that is not there": {"POST", "nobody/mail", `{"body":"x"}`, message.ActionSend, http.StatusNotFound},
		"another action's token":  {"POST", b.slug + "/mail", `{"body":"x"}`, "iam:document.write", http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			rec := b.as(t, b.declaredBot, c.method, c.rest, c.body, c.scope)
			assert.Equal(t, c.want, rec.Code, rec.Body.String())
		})
	}
	rec := b.send(t, "POST", "/orgs/another/registered-bots/"+b.slug+"/mail", `{"body":"x"}`,
		b.issueDeclaredFor(t, message.ActionSend), b.proving)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Empty(t, b.f.store.mail, "nothing was stored")

	rec = b.as(t, b.declaredBot, "POST", b.slug+"/mail", `{"body":"x"}`, message.ActionSend)
	assert.Equal(t, http.StatusCreated, rec.Code, "the control: %s", rec.Body)
}

func TestBotMail_ABotRefusedOrGoneSendsNothing(t *testing.T) {
	b := newMailingBots(t)
	missing := b.as(t, b.declaredBot, "POST", "reg-0000000000000000/mail", `{"body":"x"}`, message.ActionSend)
	require.Equal(t, http.StatusNotFound, missing.Code)
	var rec *httptest.ResponseRecorder
	for _, b.refused = range []string{message.ActionSend, org.ActionBotRead} {
		rec = b.as(t, b.declaredBot, "POST", b.slug+"/mail", `{"body":"x"}`, message.ActionSend)
		assert.Equal(t, http.StatusNotFound, rec.Code, "refused %s", b.refused)
		assert.JSONEq(t, missing.Body.String(), rec.Body.String(), "what one that is not there is told (ADR-0409)")
	}
	b.refused = ""
	token := b.issueDeclaredFor(t, message.ActionSend)
	b.declared.live, b.f.fault = false, policydecision.ErrActorNotSubjects
	rec = b.send(t, "POST", b.f.path("/registered-bots/"+b.slug+"/mail"), `{"body":"x"}`, token, b.proving)
	assert.Equal(t, http.StatusUnauthorized, rec.Code, "a token of a bot whose declaration is gone")
	assert.Empty(t, b.f.store.mail)
}
