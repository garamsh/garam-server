package webhook_test

import (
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
		require.Zero(t, rates.Take("c1", a), i)
		require.Zero(t, rates.Take("c1", b), "each webhook has its own: %d", i)
	}
	now = now.Add(20 * time.Second)
	assert.Equal(t, 40*time.Second, rates.Take("c1", a))
	assert.Zero(t, rates.Take("c2", a), "another client's are its own")

	// The one refused for its webhook alone counts all the same.
	for i := 2*webhook.MaxFromClientToOne + 1; i < webhook.MaxFromClient; i++ {
		require.Zero(t, rates.Take("c1", webhook.NewID()), i)
	}
	assert.Equal(t, 40*time.Second, rates.Take("c1", webhook.NewID()), "the client's own bound")
	assert.Zero(t, rates.Take("c2", webhook.NewID()))

	now = now.Add(40 * time.Second)
	assert.Zero(t, rates.Take("c1", a), "a new minute counts anew")
}
