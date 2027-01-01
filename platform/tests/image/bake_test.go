package image_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	root     = "../../.."
	revision = "0123456789abcdef0123456789abcdef01234567"
	registry = "registry.invalid"
)

type bakeTarget struct {
	Args map[string]string `json:"args"`
	Tags []string          `json:"tags"`
}

// printBake returns the targets docker-bake.hcl resolves to under env
// and nothing of the caller's own IMAGE_ variables. It builds nothing.
func printBake(t *testing.T, env ...string) (map[string]bakeTarget, string, error) {
	t.Helper()
	cmd := exec.Command("docker", "buildx", "bake", "--print")
	cmd.Dir = root
	cmd.Env = append(slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "IMAGE_") }), env...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, stderr.String(), err
	}
	var file struct {
		Target map[string]bakeTarget `json:"target"`
	}
	require.NoError(t, json.Unmarshal(out, &file))
	return file.Target, stderr.String(), nil
}

func development(tag string) []string {
	return []string{"IMAGE_REGISTRY=" + registry, "IMAGE_REVISION=" + revision, "IMAGE_TAG=" + tag}
}

func TestBake_DevelopmentBuild_TakesOnlyATagNoReleaseTakes(t *testing.T) {
	for _, tag := range []string{
		"", revision, revision[:7], "1.2.3-wip.1", "1.2.3-0.dev.x-1",
		"0.1.0-wip.1", "0.1.0-devx.1", "0.1.1-wip.1", "1.0.0-devx.1",
	} {
		targets, stderr, err := printBake(t, development(tag)...)
		require.NoError(t, err, "tag %q: %s", tag, stderr)
		want := tag
		if want == "" {
			want = revision[:12]
		}
		assert.Equal(t, []string{registry + "/garam/server:" + want}, targets["server"].Tags, "tag %q", tag)
		assert.Equal(t, map[string]string{"IMAGE_REVISION": revision, "IMAGE_VERSION": want}, targets["server"].Args, "tag %q", tag)
	}

	refused := map[string][]string{
		"is a release version": {"1.2.3", "v1.2.3", "0.1.0", "0.9.0"},
		"is a release tag form": {
			"0.1.0-dev.16", "0.1.0-rc.1", "0.1.0-dev.0", "0.1.0-dev.1.2", "0.1.0-rc.x",
			"0.1.1-dev.1", "0.1.12-rc.3", "0.2.0-dev.1", "0.2.0-rc.1", "1.0.0-dev.1",
		},
		"is neither a prefix of HEAD": {
			"0000000", "latest", "ci", "dev", "1.2.3-01", "1.2.3+build", "1.2.3-",
			"v1.2.3-rc.1", "1.2", revision[:6], strings.ToUpper(revision[10:18]),
		},
	}
	for reason, tags := range refused {
		for _, tag := range tags {
			_, stderr, err := printBake(t, development(tag)...)
			require.Error(t, err, "tag %q was accepted", tag)
			assert.Contains(t, stderr, reason, "tag %q", tag)
		}
	}
}

func TestBake_Registry_IsAHostAloneAndATagNeedsIt(t *testing.T) {
	for reason, env := range map[string][]string{
		"names the registry it is for": {"IMAGE_TAG=1.2.3-wip.1"},
		"is not a host[:port]":         {"IMAGE_REGISTRY=" + registry + "/garam", "IMAGE_REVISION=" + revision},
		"needs IMAGE_REVISION":         {"IMAGE_REGISTRY=" + registry},
		"takes read or write":          {"IMAGE_BUILD_CACHE=gha"},
	} {
		_, stderr, err := printBake(t, env...)
		require.Error(t, err, "%v was accepted", env)
		assert.Contains(t, stderr, reason)
	}
}

// Every image a release publishes is one the release pushes and one a
// pull request builds, and the check's build claims no commit.
func TestBake_EveryImage_IsPushedByReleaseAndBuiltOnAPullRequest(t *testing.T) {
	check, stderr, err := printBake(t)
	require.NoError(t, err, stderr)
	release, stderr, err := printBake(t, "IMAGE_RELEASE=true", "IMAGE_REGISTRY="+registry,
		"IMAGE_REVISION="+revision, "IMAGE_TAG=1.2.3", "IMAGE_VERSION=1.2.3")
	require.NoError(t, err, stderr)

	makefile, err := os.ReadFile(root + "/Makefile")
	require.NoError(t, err)
	workflow, err := os.ReadFile(root + "/.github/workflows/release.yml")
	require.NoError(t, err)
	// Only the step that pushes is read: an image another step names is
	// not pushed by being named there.
	_, after, found := strings.Cut(string(workflow), "- id: push\n")
	require.True(t, found, "release.yml has no push step")
	push, _, found := strings.Cut(after, "run: tooling/image-push.sh ")
	require.True(t, found, "the push step runs tooling/image-push.sh")
	pushed := regexp.MustCompile(`steps\.registry\.outputs\.registry \}\}/(garam/\w+):\$\{\{ steps\.version`).
		FindAllStringSubmatch(push, -1)

	require.Len(t, pushed, len(release), "release.yml pushes other images than docker-bake.hcl builds")
	for _, ref := range pushed {
		name := strings.TrimPrefix(ref[1], "garam/")
		assert.Equal(t, []string{registry + "/" + ref[1] + ":1.2.3"}, release[name].Tags)
		assert.Equal(t, []string{ref[1] + ":ci"}, check[name].Tags)
		assert.NotContains(t, check[name].Args, "IMAGE_REVISION")
		assert.Regexp(t, `(?m)^IMAGE_CHECK_`+name+` := .*IMAGE_ONLY=`+ref[1]+`$`, string(makefile))
	}
}

// The registry's layer cache is public to whoever reads the package: the
// web images, whose layers hold the keys Next.js makes, stay out of it,
// a release reads no layer cache, and cache.yml alone writes one.
func TestBake_LayerCache_KeepsTheWebImagesAndReleasesOutOfTheRegistry(t *testing.T) {
	cmd := exec.Command("docker", "buildx", "bake", "--print", "default", "test")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "IMAGE_BUILD_CACHE=write", "IMAGE_REVISION="+revision)
	out, err := cmd.Output()
	require.NoError(t, err)
	var file struct {
		Target map[string]struct {
			CacheFrom json.RawMessage `json:"cache-from"`
			CacheTo   json.RawMessage `json:"cache-to"`
		} `json:"target"`
	}
	require.NoError(t, json.Unmarshal(out, &file))

	inRegistry := map[string]bool{"server": true, "policy": true, "test": true, "console": false, "site": false}
	require.Len(t, file.Target, len(inRegistry))
	for name, want := range inRegistry {
		for _, cache := range []json.RawMessage{file.Target[name].CacheFrom, file.Target[name].CacheTo} {
			require.NotEmpty(t, cache, name)
			assert.Equal(t, want, strings.Contains(string(cache), "ghcr.io"), "%s: %s", name, cache)
		}
	}

	workflows, err := filepath.Glob(root + "/.github/workflows/*.yml")
	require.NoError(t, err)
	require.NotEmpty(t, workflows)
	for _, path := range workflows {
		workflow, err := os.ReadFile(path)
		require.NoError(t, err)
		name := filepath.Base(path)
		if name == "release.yml" {
			assert.NotContains(t, string(workflow), "IMAGE_BUILD_CACHE", name)
		}
		if name != "cache.yml" {
			assert.NotRegexp(t, `IMAGE_BUILD_CACHE(=|: *)write`, string(workflow), name)
		}
	}
}
