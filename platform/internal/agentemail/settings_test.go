package agentemail_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam/lib/grn"
)

func person(t *testing.T, name string) grn.GRN {
	t.Helper()
	g, err := grn.Parse("grn:root/iam/user/" + name)
	require.NoError(t, err)
	return g
}

func TestLocalName(t *testing.T) {
	for _, name := range []string{"a", "support", "sales.kr", "no-reply", strings.Repeat("a", 40)} {
		assert.NoError(t, agentemail.LocalName(name), name)
	}
	for _, name := range []string{"", "A", "a_b", ".a", "a.", "a..b", "a@b", strings.Repeat("a", 41)} {
		assert.Error(t, agentemail.LocalName(name), name)
	}
	for _, name := range []string{
		"postmaster", "abuse", "admin", "administrator", "webmaster",
		"hostmaster", "security", "noreply", "mailer-daemon",
	} {
		assert.ErrorIs(t, agentemail.LocalName(name), agentemail.ErrAddressReserved, name)
	}
}

func TestDecide(t *testing.T) {
	ada, owen := person(t, "ada"), person(t, "owen")
	// A cluster's bot turned on with its first address.
	on := agentemail.Request{On: true, Value: agentemail.PolicyAsk, Address: &agentemail.Choice{Name: "support"}, Responsible: ada}
	facts := agentemail.Facts{Chosen: "support@acme.example", DomainReceives: true, ActiveResponsible: true, ReadersKnown: true}

	plan, err := agentemail.Decide(on, facts)
	require.NoError(t, err)
	assert.Equal(t, agentemail.Plan{Give: true, Answerer: ada}, plan)

	for name, c := range map[string]struct {
		change func(*agentemail.Request, *agentemail.Facts)
		want   error
	}{
		"a version read before a change": {func(_ *agentemail.Request, f *agentemail.Facts) { f.Version = 1 }, agentemail.ErrSettingsChanged},
		"an ended registration":          {func(_ *agentemail.Request, f *agentemail.Facts) { f.Registration.Ended = true }, agentemail.ErrRegistrationEnded},
		"an address another bot had":     {func(_ *agentemail.Request, f *agentemail.Facts) { f.TakenBefore = true }, agentemail.ErrAddressUsed},
		"a second address of its own":    {func(_ *agentemail.Request, f *agentemail.Facts) { f.Own = "help@acme.example" }, agentemail.ErrAddressUsed},
		"a domain that does not receive": {func(_ *agentemail.Request, f *agentemail.Facts) { f.DomainReceives = false }, agentemail.ErrDomainState},
		"a reader who is no member":      {func(_ *agentemail.Request, f *agentemail.Facts) { f.ReadersKnown = false }, agentemail.ErrReader},
		"a person who is no member":      {func(_ *agentemail.Request, f *agentemail.Facts) { f.ActiveResponsible = false }, agentemail.ErrResponsible},
		"a cluster's bot with nobody":    {func(r *agentemail.Request, _ *agentemail.Facts) { r.Responsible = grn.GRN{} }, agentemail.ErrResponsible},
		"another than a registered bot's owner": {func(_ *agentemail.Request, f *agentemail.Facts) {
			f.Registration = agentemail.Registration{Registered: true, Owner: owen}
		}, agentemail.ErrResponsible},
	} {
		r, f := on, facts
		c.change(&r, &f)
		_, err := agentemail.Decide(r, f)
		assert.ErrorIs(t, err, c.want, name)
	}

	// Left out, who answers does not change, and a registered bot's owner
	// needs no row.
	kept := agentemail.Request{On: true, Value: agentemail.PolicyAllow}
	plan, err = agentemail.Decide(kept, agentemail.Facts{Own: "support@acme.example", Answerer: ada, ReadersKnown: true})
	require.NoError(t, err)
	assert.Equal(t, agentemail.Plan{}, plan)
	plan, err = agentemail.Decide(on, agentemail.Facts{
		Registration: agentemail.Registration{Registered: true, Owner: ada},
		Chosen:       "support@acme.example", DomainReceives: true, ActiveResponsible: true, ReadersKnown: true,
	})
	require.NoError(t, err)
	assert.Equal(t, agentemail.Plan{Give: true}, plan)
}

func TestRecipients_RefusesTooManyReadersBeforeTheStore(t *testing.T) {
	// A store that is asked would panic: there is none.
	_, err := agentemail.NewRecipients(nil).Configure(t.Context(), grn.GRN{}, grn.GRN{}, agentemail.Request{Readers: readers(101)})

	require.ErrorIs(t, err, agentemail.ErrReader)
}

// readers are n people.
func readers(n int) []grn.GRN {
	out := make([]grn.GRN, n)
	for i := range out {
		out[i] = grn.New(grn.RootOwner, "user", strconv.Itoa(i))
	}
	return out
}
