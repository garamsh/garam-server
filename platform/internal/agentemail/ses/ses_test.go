package ses_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/agentemail"
	"github.com/garamsh/garam-server/platform/internal/agentemail/ses"
	"github.com/garamsh/garam-server/platform/tests/emaildomains"
	"github.com/garamsh/garam/lib/errorx"
)

// fake is the service's three operations on identities. Anything else
// is refused, as a credential of those three would have it.
type fake struct {
	mu     sync.Mutex
	names  map[string]bool // whether its keys were seen
	zone   string
	broken bool
	// unsigned leaves a verified name's keys unseen.
	unsigned bool
	// status replaces what is said of the keys of a name.
	status string
	tagged map[string]bool
	signed []string // what each request was signed with
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.signed = append(f.signed, r.Header.Get("Authorization"))
	refuse := func(status int, kind string) {
		w.Header().Set("X-Amzn-Errortype", kind)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"message":"refused"}`))
	}
	if f.broken {
		refuse(http.StatusForbidden, "AccessDeniedException")
		return
	}
	name, one := strings.CutPrefix(r.URL.Path, "/v2/email/identities/")
	dkim := func(name string, seen bool) map[string]any {
		status := "PENDING"
		if seen {
			status = "SUCCESS"
		}
		out := map[string]any{"Status": status, "Tokens": []string{"one-" + name, "two-" + name}}
		if f.zone != "" {
			out["SigningHostedZone"] = f.zone
		}
		return out
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v2/email/identities":
		var in struct {
			EmailIdentity string
			Tags          []struct{ Key, Value string }
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			refuse(http.StatusBadRequest, "BadRequestException")
			return
		}
		if _, there := f.names[in.EmailIdentity]; there {
			refuse(http.StatusBadRequest, "AlreadyExistsException")
			return
		}
		f.names[in.EmailIdentity] = false
		f.tagged[in.EmailIdentity] = len(in.Tags) == 1 && in.Tags[0].Key == "made-by"
		_ = json.NewEncoder(w).Encode(map[string]any{"DkimAttributes": dkim(in.EmailIdentity, false)})
	case r.Method == http.MethodGet && one:
		seen, there := f.names[name]
		if !there {
			refuse(http.StatusNotFound, "NotFoundException")
			return
		}
		keys := dkim(name, seen && !f.unsigned)
		if f.status != "" {
			keys["Status"] = f.status
		}
		out := map[string]any{"VerifiedForSendingStatus": seen, "DkimAttributes": keys}
		if f.tagged[name] {
			out["Tags"] = []map[string]string{{"Key": "made-by", "Value": "garam"}}
		}
		_ = json.NewEncoder(w).Encode(out)
	case r.Method == http.MethodDelete && one:
		if _, there := f.names[name]; !there {
			refuse(http.StatusNotFound, "NotFoundException")
			return
		}
		delete(f.names, name)
		_, _ = w.Write([]byte(`{}`))
	default:
		refuse(http.StatusForbidden, "AccessDeniedException")
	}
}

func served(t *testing.T) (*ses.Domains, *fake) {
	t.Helper()
	f := &fake{names: map[string]bool{}, tagged: map[string]bool{}}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	d, err := ses.New(ses.Config{
		Region: "eu-test-1", AccessKey: "test-access", SecretKey: "test-secret", Endpoint: server.URL,
	})
	require.NoError(t, err)
	return d, f
}

func TestDomains_Contract(t *testing.T) {
	d, _ := served(t)
	emaildomains.Run(t, d, "agents.example.com")
}

func TestDomains_SeesANameWhenTheServiceSaysItDoes(t *testing.T) {
	d, f := served(t)
	_, err := d.Add(t.Context(), "acme.example")
	require.NoError(t, err)
	f.names["acme.example"] = true

	seen, err := d.Seen(t.Context(), "acme.example")

	require.NoError(t, err)
	assert.Equal(t, agentemail.SightSeen, seen)
}

func TestDomains_SeesNoNameWhoseKeysTheServiceHasNot(t *testing.T) {
	d, f := served(t)
	_, err := d.Add(t.Context(), "acme.example")
	require.NoError(t, err)
	f.names["acme.example"], f.unsigned = true, true

	seen, err := d.Seen(t.Context(), "acme.example")

	require.NoError(t, err)
	assert.Equal(t, agentemail.SightPending, seen)
}

func TestDomains_TellsWhatToPointAtTheService(t *testing.T) {
	d, f := served(t)
	_, err := d.Add(t.Context(), "acme.example")
	require.NoError(t, err)

	records, err := d.Records(t.Context(), "acme.example")
	require.NoError(t, err)
	assert.Equal(t, agentemail.Record{
		Type: agentemail.RecordCNAME, Name: "one-acme.example._domainkey.acme.example",
		Value: "one-acme.example.dkim.amazonses.com",
	}, records.Signing[0])
	assert.Equal(t, "inbound-smtp.eu-test-1.amazonaws.com", records.Receiving[0].Value)

	f.zone = "dkim.eu-test-1.example"
	records, err = d.Records(t.Context(), "acme.example")
	require.NoError(t, err)
	assert.Equal(t, "one-acme.example.dkim.eu-test-1.example", records.Signing[0].Value)

	for _, signed := range f.signed {
		assert.Contains(t, signed, "Credential=test-access/")
		assert.Contains(t, signed, "/eu-test-1/ses/")
	}
}

func TestDomains_SaysTheServiceRefusedRatherThanThatNothingIsThere(t *testing.T) {
	d, f := served(t)
	f.broken = true

	_, added := d.Add(t.Context(), "acme.example")
	_, read := d.Records(t.Context(), "acme.example")
	seen, looked := d.Seen(t.Context(), "acme.example")
	removed := d.Remove(t.Context(), "acme.example")

	assert.Empty(t, seen)
	for _, err := range []error{added, read, looked, removed} {
		assert.True(t, errorx.IsKind(err, errorx.KindUnavailable), "%v", err)
	}
}

func TestDomains_AsksNothingOfAnAddress(t *testing.T) {
	d, f := served(t)

	_, added := d.Add(t.Context(), "somebody@acme.example")
	removed := d.Remove(t.Context(), "somebody@acme.example")

	assert.Error(t, added)
	assert.Error(t, removed)
	assert.Empty(t, f.signed)
}

func TestNew_WantsARegionAndACredential(t *testing.T) {
	for _, cfg := range []ses.Config{
		{AccessKey: "a", SecretKey: "b"},
		{Region: "eu-test-1", SecretKey: "b"},
		{Region: "eu-test-1", AccessKey: "a"},
		{Region: "elsewhere.example/", AccessKey: "a", SecretKey: "b"},
	} {
		_, err := ses.New(cfg)
		assert.Error(t, err, "%+v", cfg.Region)
	}
}

func TestDomains_SaysItWasNotToldOfAName(t *testing.T) {
	d, _ := served(t)

	_, read := d.Records(t.Context(), "acme.example")
	_, looked := d.Seen(t.Context(), "acme.example")

	assert.True(t, errorx.IsKind(read, errorx.KindNotFound), "%v", read)
	assert.True(t, errorx.IsKind(looked, errorx.KindNotFound), "%v", looked)
}

func TestDomains_LeavesANameSomebodyElsePutThere(t *testing.T) {
	d, f := served(t)
	f.names["theirs.example"] = true

	made, err := d.Add(t.Context(), "theirs.example")
	require.NoError(t, err)
	require.NoError(t, d.Remove(t.Context(), "theirs.example"))

	assert.False(t, made)
	assert.Contains(t, f.names, "theirs.example")
}

func TestDomains_TellsAGivingUpFromAWaiting(t *testing.T) {
	d, f := served(t)
	_, err := d.Add(t.Context(), "acme.example")
	require.NoError(t, err)

	for said, want := range map[string]agentemail.Sight{
		"FAILED": agentemail.SightFailed, "TEMPORARY_FAILURE": agentemail.SightUnsure,
		"NOT_STARTED": agentemail.SightPending,
	} {
		f.status = said
		seen, err := d.Seen(t.Context(), "acme.example")
		require.NoError(t, err)
		assert.Equal(t, want, seen, said)
	}
}
