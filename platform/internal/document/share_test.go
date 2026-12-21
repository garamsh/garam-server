package document_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/document"
)

func TestShareable_PagesOutsideTheTrashAndTheMemory(t *testing.T) {
	assert.NoError(t, document.Shareable(document.NodePage, false, false))
	assert.ErrorIs(t, document.Shareable(document.NodeFile, false, false), document.ErrNotShareable)
	assert.ErrorIs(t, document.Shareable(document.NodeCanvas, false, false), document.ErrNotShareable)
	assert.ErrorIs(t, document.Shareable(document.NodePage, true, false), document.ErrNotShareable)
	assert.ErrorIs(t, document.Shareable(document.NodePage, false, true), document.ErrNotShareable)
}

func TestShareDrafts_EachRecipientOnceNeverTheSharer(t *testing.T) {
	ada, bob := "grn:acme/iam/user/ada", "grn:acme/iam/user/bob"
	got, err := document.ShareDrafts(ada, []document.ShareDraft{{Recipient: bob}})
	require.NoError(t, err)
	assert.Equal(t, document.RoleComment, got[0].Role, "comment is the default")
	_, err = document.ShareDrafts(ada, []document.ShareDraft{{Recipient: ada}})
	assert.ErrorIs(t, err, document.ErrRecipient)
	_, err = document.ShareDrafts(ada, []document.ShareDraft{{Recipient: bob}, {Recipient: bob}})
	assert.ErrorIs(t, err, document.ErrRecipient)
	_, err = document.ShareDrafts(ada, []document.ShareDraft{{Recipient: "bob"}})
	assert.ErrorIs(t, err, document.ErrRecipient)
	_, err = document.ShareDrafts(ada, []document.ShareDraft{{Recipient: bob, Role: "own"}})
	assert.ErrorIs(t, err, document.ErrRole)
	many := make([]document.ShareDraft, 0, document.MaxShares+1)
	for i := range document.MaxShares + 1 {
		many = append(many, document.ShareDraft{Recipient: "grn:acme/iam/user/u" + strings.Repeat("x", i+1)})
	}
	_, err = document.ShareDrafts(ada, many)
	assert.ErrorIs(t, err, document.ErrShares)
}

func TestCopySourceAndComment_AreChecked(t *testing.T) {
	_, err := document.CopySource("")
	assert.ErrorIs(t, err, document.ErrCopySource)
	_, err = document.CopySource("a/b")
	assert.ErrorIs(t, err, document.ErrCopySource)
	got, err := document.CopySource("0193-node")
	require.NoError(t, err)
	assert.Equal(t, "0193-node", got)
	_, err = document.CommentBody("   ")
	assert.ErrorIs(t, err, document.ErrComment)
	_, err = document.CommentBody(strings.Repeat("x", document.MaxCommentBytes+1))
	assert.ErrorIs(t, err, document.ErrComment)
	_, err = document.CopyWrite{Name: "", Body: "x"}.Valid()
	assert.NoError(t, err, "a title may be empty")
	_, err = document.CopyWrite{Name: strings.Repeat("x", 101), Body: "x"}.Valid()
	assert.Error(t, err)
}

func TestNewToken_IsLongAndUnique(t *testing.T) {
	a, err := document.NewToken()
	require.NoError(t, err)
	b, err := document.NewToken()
	require.NoError(t, err)
	assert.GreaterOrEqual(t, len(a), 16)
	assert.NotEqual(t, a, b)
}

func TestExport_MarkdownAndHTMLWithNothingThatRuns(t *testing.T) {
	body := "## Steps\n\n- [x] done\n\n<script>alert(1)</script>\n\n[link](javascript:alert(1))\n"
	md, media, name, err := document.Export("Recovery: plan", body, document.ExportMarkdown)
	require.NoError(t, err)
	assert.Equal(t, "text/markdown; charset=utf-8", media)
	assert.Equal(t, "Recovery- plan.md", name)
	assert.True(t, strings.HasPrefix(string(md), "# Recovery: plan\n\n## Steps"))

	html, media, name, err := document.Export("<b>Recovery</b>", body, document.ExportHTML)
	require.NoError(t, err)
	assert.Equal(t, "text/html; charset=utf-8", media)
	assert.Equal(t, "-b-Recovery--b-.html", name)
	out := string(html)
	assert.Contains(t, out, "<title>&lt;b&gt;Recovery&lt;/b&gt;</title>")
	assert.Contains(t, out, "<h2")
	assert.NotContains(t, out, "<script")
	assert.NotContains(t, out, "javascript:")

	_, _, _, err = document.Export("x", body, "pdf")
	assert.ErrorIs(t, err, document.ErrExportFormat)
}
