package skill_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/skill"
	"github.com/garamsh/garam/lib/skilltext"
)

// served is an address that answers what the test set last.
type served struct {
	status int
	body   []byte
	url    string
}

func serveList(t *testing.T) *served {
	t.Helper()
	s := &served{status: http.StatusOK}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(s.status)
		_, _ = w.Write(s.body)
	}))
	t.Cleanup(server.Close)
	s.url = server.URL
	return s
}

// entry is one entry that is as the list says.
func entry(id string) skill.PublicSkill {
	body := "Ask before " + id + ".\n"
	return skill.PublicSkill{
		ID: id, Version: 1,
		Name:       skill.Words{Ko: "환불", En: "Refunds"},
		Summary:    skill.Words{Ko: "환불을 묻습니다.", En: "How money is asked back."},
		Categories: []string{"money"},
		Body:       body, SHA256: skilltext.Sum(body),
		Source: skill.PublicSource{
			Author: "Author", Repository: "https://example.test/skills", Path: "skills/" + id,
			Commit: strings.Repeat("a", 40),
		},
		License: skill.License{SPDX: "MIT", Text: "Permission is granted.\n"},
	}
}

func listOf(t *testing.T, format int, items ...skill.PublicSkill) []byte {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"format": format, "items": items})
	require.NoError(t, err)
	return raw
}

func ids(items []skill.PublicSkill) []string {
	out := []string{}
	for _, item := range items {
		out = append(out, item.ID)
	}
	return out
}

func TestCatalog_ReadsTheListAsItIs(t *testing.T) {
	s := serveList(t)
	s.body = listOf(t, 1, entry("refunds"), entry("returns"))
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	c := skill.NewCatalog(s.url, func() time.Time { return at })
	_, _, err := c.Listed()
	require.ErrorIs(t, err, skill.ErrListUnread)
	_, err = c.Addable("refunds")
	require.ErrorIs(t, err, skill.ErrListUnread)

	require.NoError(t, c.Read(context.Background()))

	items, asOf, err := c.Listed()
	require.NoError(t, err)
	assert.Equal(t, at, asOf)
	assert.Equal(t, []skill.PublicSkill{entry("refunds"), entry("returns")}, items)
	got, err := c.Addable("returns")
	require.NoError(t, err)
	assert.Equal(t, entry("returns"), got)
	_, err = c.Addable("exchanges")
	assert.ErrorIs(t, err, skill.ErrNotListed)
}

// A list published before the one held is not taken, else what was
// taken off the list could be put back by serving an earlier file again.
func TestCatalog_TakesNoListPublishedBeforeTheOneHeld(t *testing.T) {
	ctx := context.Background()
	at := func(sequence int64, id string) []byte {
		raw, err := json.Marshal(map[string]any{"format": 1, "sequence": sequence, "items": []skill.PublicSkill{entry(id)}})
		require.NoError(t, err)
		return raw
	}
	s := serveList(t)
	s.body = at(20, "refunds")
	c := skill.NewCatalog(s.url, time.Now)
	require.NoError(t, c.Read(ctx))

	for name, older := range map[string][]byte{
		"a lower sequence": at(19, "returns"),
		"no sequence":      listOf(t, 1, entry("returns")),
	} {
		s.body = older
		assert.Error(t, c.Read(ctx), name)
		items, _, err := c.Listed()
		require.NoError(t, err, name)
		assert.Equal(t, []string{"refunds"}, ids(items), name)
	}

	for _, sequence := range []int64{20, 21} {
		s.body = at(sequence, "returns")
		require.NoError(t, c.Read(ctx), sequence)
		items, _, err := c.Listed()
		require.NoError(t, err)
		assert.Equal(t, []string{"returns"}, ids(items), sequence)
	}
}

// A read that fails leaves the last list in place. Each case answers
// another list than the one held, so taking it would be seen.
func TestCatalog_AReadThatFailsKeepsTheLastList(t *testing.T) {
	ctx := context.Background()
	newer := listOf(t, 1, entry("returns"))
	elsewhere := serveList(t)
	elsewhere.body = newer
	redirect := httptest.NewServer(http.RedirectHandler(elsewhere.url, http.StatusFound))
	t.Cleanup(redirect.Close)
	padded := func(size int) []byte {
		return append(bytes.Repeat([]byte(" "), size-len(newer)), newer...)
	}

	for name, answer := range map[string]served{
		"not found":      {status: http.StatusNotFound, body: newer},
		"over 4 MiB":     {status: http.StatusOK, body: padded(4<<20 + 1)},
		"not JSON":       {status: http.StatusOK, body: []byte("<html>")},
		"another format": {status: http.StatusOK, body: listOf(t, 2, entry("returns"))},
		"no items list":  {status: http.StatusOK, body: []byte(`{"format":1,"items":{}}`)},
	} {
		s := serveList(t)
		s.body = listOf(t, 1, entry("refunds"))
		c := skill.NewCatalog(s.url, time.Now)
		require.NoError(t, c.Read(ctx), name)
		s.status, s.body = answer.status, answer.body

		assert.Error(t, c.Read(ctx), name)

		items, _, err := c.Listed()
		require.NoError(t, err, name)
		assert.Equal(t, []string{"refunds"}, ids(items), name)
	}

	c := skill.NewCatalog(redirect.URL, time.Now)
	assert.Error(t, c.Read(ctx), "a redirect is not followed")
	_, _, err := c.Listed()
	assert.ErrorIs(t, err, skill.ErrListUnread)

	s := serveList(t)
	s.body = padded(4 << 20)
	c = skill.NewCatalog(s.url, time.Now)
	assert.NoError(t, c.Read(ctx), "4 MiB is read")
}

func TestCatalog_AReadIsGivenUpAfterTwentySeconds(t *testing.T) {
	t.Parallel()
	done := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-done:
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(done) })
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	started := time.Now()

	err := skill.NewCatalog(server.URL, time.Now).Read(ctx)

	assert.Error(t, err)
	assert.InDelta(t, 20, time.Since(started).Seconds(), 5)
}

func TestCatalog_AnEntryThatIsNotAsItSaysIsLeftOut(t *testing.T) {
	var logged bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	with := func(change func(*skill.PublicSkill)) skill.PublicSkill {
		p := entry("returns")
		change(&p)
		return p
	}
	body := func(text string) func(*skill.PublicSkill) {
		return func(p *skill.PublicSkill) { p.Body, p.SHA256 = text, skilltext.Sum(text) }
	}

	for name, bad := range map[string]skill.PublicSkill{
		"an ID with a slash":          with(func(p *skill.PublicSkill) { p.ID = "a/b" }),
		"an ID over 64":               with(func(p *skill.PublicSkill) { p.ID = strings.Repeat("a", 65) }),
		"an ID taken":                 entry("refunds"),
		"no version":                  with(func(p *skill.PublicSkill) { p.Version = 0 }),
		"fewer than no files":         with(func(p *skill.PublicSkill) { p.Left = -1 }),
		"another text than its hash":  with(func(p *skill.PublicSkill) { p.Body += "And pay.\n" }),
		"a repository not over https": with(func(p *skill.PublicSkill) { p.Source.Repository = "http://example.test" }),
		"a short commit":              with(func(p *skill.PublicSkill) { p.Source.Commit = "abc123" }),
		"a carriage return":           with(body("Ask.\r\n")),
		"a licence with no text":      with(func(p *skill.PublicSkill) { p.License.Text = " " }),
		"an unseen licence character": with(func(p *skill.PublicSkill) { p.License.Text = "Granted\u200b." }),
		"an author of two lines":      with(func(p *skill.PublicSkill) { p.Source.Author = "a\nb" }),
		"a category of two lines":     with(func(p *skill.PublicSkill) { p.Categories = []string{"a\nb"} }),
		"no Korean name":              with(func(p *skill.PublicSkill) { p.Name.Ko = "" }),
		"no English name":             with(func(p *skill.PublicSkill) { p.Name.En = "" }),
		"no text":                     with(body("")),
	} {
		s := serveList(t)
		s.body = listOf(t, 1, entry("refunds"), bad)
		c := skill.NewCatalog(s.url, time.Now)

		require.NoError(t, c.Read(context.Background()), name)

		items, _, err := c.Listed()
		require.NoError(t, err, name)
		assert.Equal(t, []skill.PublicSkill{entry("refunds")}, items, name)
	}

	assert.Contains(t, logged.String(), "id=returns")
	for _, words := range []string{"Ask before", "Refunds", "환불", "money is asked", "a/b"} {
		assert.NotContains(t, logged.String(), words)
	}
}

func TestCatalog_AddsNothingFromAReadOlderThanADay(t *testing.T) {
	s := serveList(t)
	s.body = listOf(t, 1, entry("refunds"))
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	c := skill.NewCatalog(s.url, func() time.Time { return at })
	require.NoError(t, c.Read(context.Background()))

	at = at.Add(24 * time.Hour)
	_, err := c.Addable("refunds")
	require.NoError(t, err)
	at = at.Add(time.Second)

	_, err = c.Addable("refunds")
	assert.ErrorIs(t, err, skill.ErrListUnread)
	items, _, err := c.Listed()
	require.NoError(t, err, "the last list is still shown")
	assert.Len(t, items, 1)
}

func TestCatalog_RunReadsAtOnceAndEndsWithItsContext(t *testing.T) {
	s := serveList(t)
	s.status = http.StatusNotFound
	c := skill.NewCatalog(s.url, time.Now)
	ctx, cancel := context.WithCancel(context.Background())
	failed := make(chan error, 1)
	ended := make(chan struct{})

	go func() {
		defer close(ended)
		c.Run(ctx, func(err error) { failed <- err })
	}()

	select {
	case err := <-failed:
		assert.Error(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("the list was not read at once")
	}
	cancel()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the reading did not end")
	}
}
