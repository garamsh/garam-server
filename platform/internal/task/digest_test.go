package task_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/garamsh/garam-server/platform/internal/task"
	rules "github.com/garamsh/garam/lib/task"
)

// The digest is kept with each task, so what goes into it does not move:
// a resend of a task made by an earlier build is told from another by it.
func TestDraft_DigestKeepsItsForm(t *testing.T) {
	d := task.Draft{
		ID: "not in it", Title: "t", Text: "x", Due: "2026-01-02", Origin: "page/1",
		Assignee: "a", Accountable: "b", RequestedBy: "c",
		Ask: &rules.Question{Text: "q", Buttons: []rules.Button{{Label: "l", Kind: rules.ButtonPrimary, Note: "n"}}},
	}
	assert.Equal(t, "3677dcdf0b8ec0b0a37efa1ba8eb69d410f6dc41cbcf0bc06fc95323d7fe2e59", d.Digest())
}

func TestDraft_DigestOfLinksKeepsItsForm(t *testing.T) {
	d := task.Draft{Title: "t", Links: []task.Link{
		{Service: "cowork", Target: "grn:o:cowork:page/1"},
		{Service: "cowork", Target: "grn:o:cowork:page/2", Locator: "b"},
	}}
	assert.Equal(t, "efa1741669dfa535c69a2ee0c1903329a145165a7a6fa767a2f043dbdbc09a46", d.Digest())
}

// The digest of a comment's first body is kept with it, so what it is of
// does not move.
func TestCommentDigest_KeepsItsForm(t *testing.T) {
	assert.Equal(t, "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824", task.CommentDigest("hello"))
}

func TestDraft_DigestTellsLinksApart(t *testing.T) {
	d := task.Draft{Title: "t"}
	linked := d
	linked.Links = []task.Link{{Service: "cowork", Target: "grn:o:cowork:page/1"}}
	assert.NotEqual(t, d.Digest(), linked.Digest())
}
