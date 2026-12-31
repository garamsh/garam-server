package org_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/garamsh/garam-server/platform/internal/org"
	"github.com/garamsh/garam/lib/grn"
)

// declared is every action the manifests declare, as grn.Actions
// holds them.
func declared() []string {
	var names []string
	for _, a := range grn.Actions() {
		names = append(names, a.Name)
	}
	return names
}

// undeclared returns the patterns that name no declared action: a
// literal the manifests do not hold, or a wildcard matching none.
func undeclared(patterns, declared []string) []string {
	var out []string
	for _, p := range patterns {
		prefix, wildcard := strings.CutSuffix(p, "*")
		if !slices.ContainsFunc(declared, func(name string) bool {
			if wildcard {
				return strings.HasPrefix(name, prefix)
			}
			return name == p
		}) {
			out = append(out, p)
		}
	}
	return out
}

// TestUndeclared_ReportsANameTheManifestsDoNotHold gives the check the
// other tests here rely on a name it must report and a control it must
// not, so a check that reports nothing fails.
func TestUndeclared_ReportsANameTheManifestsDoNotHold(t *testing.T) {
	assert.Equal(t, []string{"iam:org.frobnicate", "org.read", "iam:billing.*"},
		undeclared([]string{
			"iam:org.read", "iam:org.*", "iam:org.frobnicate", "org.read", "iam:billing.*",
		}, declared()))
}

// TestActions_AreDeclaredByTheManifests holds role.go to the manifests:
// every action it defines, and every pattern a role grants, is one
// grn.Actions holds.
func TestActions_AreDeclaredByTheManifests(t *testing.T) {
	assert.Empty(t, undeclared(org.Actions(), declared()))

	for _, r := range []org.Role{org.RoleOwner, org.RoleAdmin, org.RoleMember} {
		assert.Empty(t, undeclared(r.Actions(), declared()), string(r))
	}
}

// TestActions_OmitNoActionTheIamManifestDeclaresButThese holds that
// the actions of the `iam` service role.go does not define are the
// ones named here, those nothing asks yet, and no other.
// `iam:message.send` is the platform's
// own and belongs to no role; `iam:bot.activate` is a delegated
// operation the operator package names and no role holds;
// `iam:bot.host` is an installation's, by its owner's grant; the
// three a bot takes on its PC, `iam:bot.secret-use`,
// `iam:bot.site-reach` and `iam:bot.tool-call`, are asked of the
// organization's policy with the bot as principal and belong to no
// role (ADR-0248).
func TestActions_OmitNoActionTheIamManifestDeclaresButThese(t *testing.T) {
	var omitted []string
	for _, name := range declared() {
		if strings.HasPrefix(name, "iam:") && !org.IsAction(name) && !org.IsUnasked(name) {
			omitted = append(omitted, name)
		}
	}
	assert.Equal(t, []string{
		"iam:bot.activate", "iam:bot.host", "iam:bot.secret-use", "iam:bot.site-reach", "iam:bot.tool-call",
		"iam:message.send",
	}, omitted)
}

// notAsking are the files that name an unasked action and ask none: the
// list itself, and the grant that lets an operation of a later release
// ask it.
var notAsking = []string{"internal/org/unasked.go", "internal/app/grants.go"}

// TestUnasked_HoldsNoActionTheServerAsks reads the server's own source: a
// name on the list that an operation has come to ask would stay hidden
// from the rule editors, and be said to block nothing while it blocks.
func TestUnasked_HoldsNoActionTheServerAsks(t *testing.T) {
	assert.Empty(t, slices.DeleteFunc(org.Actions(), func(a string) bool { return !org.IsUnasked(a) }))

	var read int
	root := filepath.Join("..", "..")
	require.NoError(t, filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		name, err := filepath.Rel(root, path)
		if err != nil || slices.Contains(notAsking, filepath.ToSlash(name)) {
			return err
		}
		read++
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				value, _ := strconv.Unquote(lit.Value)
				assert.False(t, org.IsUnasked(value), "%s names %s: take it out of org's unasked list", name, value)
			}
			return true
		})
		return nil
	}))
	assert.NotZero(t, read)
}
