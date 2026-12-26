package webhook_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/webhook"
)

// The example GitHub's documentation gives of its signature.
const (
	githubSecret    = "It's a Secret to Everybody"
	githubBody      = "Hello, World!"
	githubSignature = "sha256=757107ea0eb2509fc211221cce984b8a37570b6d7586c22c46f4379c8b043e17"
)

func TestSignature_IsGitHubsOverTheBytesOfTheBody(t *testing.T) {
	given, right := webhook.Signature(githubSecret, githubSignature, []byte(githubBody))
	require.True(t, right)
	assert.Len(t, given, 32)

	for name, c := range map[string]struct{ secret, header, body string }{
		"another body":     {githubSecret, githubSignature, githubBody + " "},
		"another secret":   {"other", githubSignature, githubBody},
		"no signature":     {githubSecret, "", githubBody},
		"no prefix":        {githubSecret, strings.TrimPrefix(githubSignature, "sha256="), githubBody},
		"another prefix":   {githubSecret, "sha1=" + strings.TrimPrefix(githubSignature, "sha256="), githubBody},
		"a shorter one":    {githubSecret, githubSignature[:len(githubSignature)-2], githubBody},
		"more after it":    {githubSecret, githubSignature + "00", githubBody},
		"what is no hex":   {githubSecret, githubSignature + "zz", githubBody},
		"no webhook there": {"", githubSignature, githubBody},
	} {
		_, right := webhook.Signature(c.secret, c.header, []byte(c.body))
		assert.False(t, right, name)
	}
}

func TestNewSecret_Is32DrawnBytesInHex(t *testing.T) {
	a, b := webhook.NewSecret(), webhook.NewSecret()
	assert.Regexp(t, `^[0-9a-f]{64}$`, a)
	assert.NotEqual(t, a, b)
}

func TestEventOf_KeepsANameAlone(t *testing.T) {
	assert.Equal(t, "pull_request", webhook.EventOf("pull_request"))
	assert.Equal(t, strings.Repeat("a", 64), webhook.EventOf(strings.Repeat("a", 64)))
	for _, header := range []string{"", "Issues", "issues\n", "issues\nx", "is sues", "issue1", strings.Repeat("a", 65)} {
		assert.Empty(t, webhook.EventOf(header), "%q", header)
	}
}

func TestKeptBody_IsTextOfAtMost32KiB(t *testing.T) {
	const most = webhook.MaxKeptBody
	whole := strings.Repeat("a", most)
	for name, c := range map[string]struct {
		sent, kept string
		cut        bool
	}{
		"nothing":                {"", "", false},
		"as much as is kept":     {whole, whole, false},
		"a byte more":            {whole + "b", whole, true},
		"a character on the cut": {whole[1:] + "가", whole[1:], true},
		"one that ends there":    {whole[3:] + "가", whole[3:] + "가", false},
		"what is not UTF-8":      {"a\xff\xfeb\x00c", "a\uFFFD\uFFFDb\uFFFDc", false},
	} {
		kept, cut := webhook.KeptBody([]byte(c.sent))
		assert.Equal(t, c.kept, string(kept), name)
		assert.Equal(t, c.cut, cut, name)
	}
	kept, cut := webhook.KeptBody([]byte(strings.Repeat("\xff", most)))
	assert.True(t, cut, "what stands for a byte takes three")
	assert.LessOrEqual(t, len(kept), most)
	assert.True(t, utf8.Valid(kept))
}

func TestRates_BoundAClientAndEachOfItsWebhooksInAMinute(t *testing.T) {
	now := time.Unix(1000, 0)
	rates := webhook.NewRates(func() time.Time { return now })
	a, b := webhook.NewID(), webhook.NewID()
	for i := range webhook.MaxFromClientToOne {
		require.Zero(t, rates.Take("c1", "", a), i)
		require.Zero(t, rates.Take("c1", "", b), "each webhook has its own: %d", i)
	}
	now = now.Add(20 * time.Second)
	assert.Equal(t, 40*time.Second, rates.Take("c1", "", a))
	assert.Zero(t, rates.Take("c2", "", a), "another client's are its own")

	// The one refused for its webhook alone is not counted.
	for i := 2 * webhook.MaxFromClientToOne; i < webhook.MaxFromClient; i++ {
		require.Zero(t, rates.Take("c1", "", webhook.NewID()), i)
	}
	assert.Equal(t, 40*time.Second, rates.Take("c1", "", webhook.NewID()), "the client's own bound")
	assert.Zero(t, rates.Take("c2", "", webhook.NewID()))

	now = now.Add(40 * time.Second)
	assert.Zero(t, rates.Take("c1", "", a), "a new minute counts anew")
}

// GitHub sends the webhooks of many people from one address.
func TestRates_ALoudWebhookSpendsNothingOfItsClientsBoundNorItsNetworks(t *testing.T) {
	for _, network := range []string{"", "n1"} {
		rates := webhook.NewRates(func() time.Time { return time.Unix(1000, 0) })
		loud := webhook.NewID()
		for range webhook.MaxFromClientToOne {
			require.Zero(t, rates.Take("shared", network, loud))
		}
		for range 2 * webhook.MaxFromNetwork {
			require.NotZero(t, rates.Take("shared", network, loud))
		}
		for i := webhook.MaxFromClientToOne; i < webhook.MaxFromClient; i++ {
			require.Zero(t, rates.Take("shared", network, webhook.NewID()), "%q %d", network, i)
		}
		assert.NotZero(t, rates.Take("shared", network, webhook.NewID()), "control: the client's own bound")
		assert.Zero(t, rates.Take("another", network, webhook.NewID()))
	}
}

func TestRates_ANetworksClientsShareABound(t *testing.T) {
	rates := webhook.NewRates(func() time.Time { return time.Unix(1000, 0) })
	for i := range webhook.MaxFromNetwork {
		require.Zero(t, rates.Take(fmt.Sprint("c", i%100), "n1", webhook.NewID()), i)
	}
	assert.Equal(t, time.Minute, rates.Take("another", "n1", webhook.NewID()))
	assert.Zero(t, rates.Take("another", "n2", webhook.NewID()))
	assert.Zero(t, rates.Take("another", "", webhook.NewID()), "an address of no network has its own bound alone")
}

// The addresses of a few networks are more than a minute holds clients,
// and those past a network's bound are not kept.
func TestRates_AFewNetworksDoNotTakeTheClientsRoom(t *testing.T) {
	rates := webhook.NewRates(func() time.Time { return time.Unix(1000, 0) })
	flood := func(networks int) {
		for n := range networks {
			for i := range 2 * webhook.MaxFromNetwork {
				rates.Take(fmt.Sprint("n", n, "c", i), fmt.Sprint("n", n), webhook.NewID())
			}
		}
	}
	flood(4)
	// Each has a count of its own, which one that shares would not.
	for _, client := range []string{"v4a", "v4b"} {
		for i := range webhook.MaxFromClient {
			require.Zero(t, rates.Take(client, "", webhook.NewID()), "%s %d", client, i)
		}
	}
}

func TestRates_AFloodOfIPv6LeavesAnIPv4ClientItsPlace(t *testing.T) {
	rates := webhook.NewRates(func() time.Time { return time.Unix(1000, 0) })
	// Eight networks fill the clients' room, and the last is refused.
	for n := range 8 {
		for i := range webhook.MaxFromNetwork {
			rates.Take(fmt.Sprint("n", n, "c", i), fmt.Sprint("n", n), webhook.NewID())
		}
	}
	require.NotZero(t, rates.Take("n9c1", "n9", webhook.NewID()), "control: the room is taken and IPv6's shared count spent")
	assert.Zero(t, rates.Take("v4", "", webhook.NewID()))
}

func TestRates_AClientPastItsBoundSpendsNothingOfItsNetworks(t *testing.T) {
	rates := webhook.NewRates(func() time.Time { return time.Unix(1000, 0) })
	for range 2 * webhook.MaxFromNetwork {
		rates.Take("loud", "n1", webhook.NewID())
	}
	assert.Zero(t, rates.Take("quiet", "n1", webhook.NewID()))
}

// Past as many clients as a minute holds, those that come are not
// refused for it: they are counted as one.
func TestRates_ClientsPastWhatAMinuteHoldsAreCountedAsOne(t *testing.T) {
	rates := webhook.NewRates(func() time.Time { return time.Unix(1000, 0) })
	held := webhook.NewID()
	for i := range 200_000 {
		require.Zero(t, rates.Take(fmt.Sprint("c", i), "", held))
	}
	for i := range webhook.MaxFromClient {
		require.Zero(t, rates.Take(fmt.Sprint("late", i), "", webhook.NewID()), i)
	}
	assert.Equal(t, time.Minute, rates.Take("later", "", webhook.NewID()))
	assert.Zero(t, rates.Take("c7", "", held), "one that was held has its own")
}
