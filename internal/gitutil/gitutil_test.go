package gitutil

import (
	"context"
	"io"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yona-projects/yona-cli/internal/config"
)

func isolateConfigDir(t *testing.T) {
	t.Helper()
	t.Setenv(config.ConfigDirEnvVar, t.TempDir())
	t.Setenv(config.ServerEnvVar, "")
	t.Setenv(config.TokenEnvVar, "")
}

func TestParseOwnerProject_HTTPCloneURL(t *testing.T) {
	owner, project, err := ParseOwnerProject("http://alice@yona.example.com:8080/acme/widgets.git", "")

	require.NoError(t, err)
	assert.Equal(t, "acme", owner)
	assert.Equal(t, "widgets", project)
}

func TestParseOwnerProject_HTTPCloneURLWithoutUserOrGitSuffix(t *testing.T) {
	owner, project, err := ParseOwnerProject("https://yona.example.com/acme/widgets", "")

	require.NoError(t, err)
	assert.Equal(t, "acme", owner)
	assert.Equal(t, "widgets", project)
}

func TestParseOwnerProject_ScpStyleSSHURL(t *testing.T) {
	owner, project, err := ParseOwnerProject("git@github.com:yona-projects/yona-cli.git", "")

	require.NoError(t, err)
	assert.Equal(t, "yona-projects", owner)
	assert.Equal(t, "yona-cli", project)
}

func TestParseOwnerProject_ErrorsOnUnparseableURL(t *testing.T) {
	_, _, err := ParseOwnerProject("not-a-url", "")

	assert.Error(t, err)
}

func TestParseOwnerProject_ErrorsOnEmptyURL(t *testing.T) {
	_, _, err := ParseOwnerProject("", "")

	assert.Error(t, err)
}

func TestDetectRepo_ReadsOriginRemoteOfCurrentDirectory(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git이 설치되어 있지 않습니다")
	}
	dir := t.TempDir()
	t.Chdir(dir)
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		require.NoError(t, cmd.Run())
	}
	run("init", "-q")
	run("remote", "add", "origin", "http://yona.example.com/acme/widgets.git")

	owner, project, err := DetectRepo(context.Background(), "")

	require.NoError(t, err)
	assert.Equal(t, "acme", owner)
	assert.Equal(t, "widgets", project)
}

func TestDetectRepo_ErrorsOutsideGitRepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git이 설치되어 있지 않습니다")
	}
	t.Chdir(t.TempDir())

	_, _, err := DetectRepo(context.Background(), "")

	assert.Error(t, err)
}

func TestBrowserOverride_PrefersEnvOverConfig(t *testing.T) {
	isolateConfigDir(t)
	cfg, err := config.Load()
	require.NoError(t, err)
	cfg.SetSetting("browser", "chromium")
	require.NoError(t, config.Save(cfg))
	t.Setenv("BROWSER", "firefox")

	assert.Equal(t, "firefox", browserOverride())
}

func TestBrowserOverride_FallsBackToConfigWhenEnvUnset(t *testing.T) {
	isolateConfigDir(t)
	t.Setenv("BROWSER", "")
	cfg, err := config.Load()
	require.NoError(t, err)
	cfg.SetSetting("browser", "chromium --new-window")
	require.NoError(t, config.Save(cfg))

	assert.Equal(t, "chromium --new-window", browserOverride())
}

func TestBrowserOverride_EmptyWhenNothingConfigured(t *testing.T) {
	isolateConfigDir(t)
	t.Setenv("BROWSER", "")

	assert.Empty(t, browserOverride())
}

// 로그인한 서버의 하위 경로를 떼고 남은 것에서 마지막이 프로젝트, 앞의 모두가 소유자다. 서브 조직과 하위 경로에
// 설치한 서버를 구분한다. 모르는 서버이면 마지막 둘만 본다.
func TestParseOwnerProject_UsesServerPath(t *testing.T) {
	for _, c := range []struct{ remote, server, owner, project string }{
		{"https://y.example.com/acme/backend/web.git", "https://y.example.com", "acme/backend", "web"},
		{"https://jiho@y.example.com/yona/acme/web", "https://y.example.com/yona", "acme", "web"},
		{"https://y.example.com/yona/acme/backend/web", "https://y.example.com/yona/", "acme/backend", "web"},
		{"ssh://git@y.example.com:2222/acme/backend/web.git", "https://y.example.com", "acme/backend", "web"},
		{"git@y.example.com:acme/backend/web.git", "https://y.example.com", "acme/backend", "web"},
		{"https://other.example.com/yona/acme/web", "https://y.example.com", "acme", "web"},
		{"https://y.example.com/acme/%EC%9B%B9", "https://y.example.com", "acme", "웹"},
		{"git@y.example.com:acme/%EC%9B%B9.git", "https://y.example.com", "acme", "웹"},
		{"https://y.example.com/yona2/acme/web", "https://y.example.com/yona1", "acme", "web"},
		{"https://y.example.com:8443/scm/acme/web", "https://y.example.com", "acme", "web"},
		{"http://y.example.com/acme/backend/web", "https://y.example.com:443", "acme/backend", "web"},
		{"git@y.example.com:yona/server.git", "https://y.example.com/yona", "yona", "server"},
		{"ssh://git@y.example.com:2222/yona/backend/web", "https://y.example.com/yona", "yona/backend", "web"},
	} {
		owner, project, err := ParseOwnerProject(c.remote, c.server)
		require.NoError(t, err, c.remote)
		assert.Equal(t, []string{c.owner, c.project}, []string{owner, project}, c.remote)
	}
	_, _, err := ParseOwnerProject("https://y.example.com/yona/web", "https://y.example.com/yona")
	assert.Error(t, err, "하위 경로를 떼면 소유자가 없다")
	_, _, err = ParseOwnerProject("https://bot:SECRET@y.example.com/web", "")
	assert.Error(t, err)
	assert.NotContains(t, err.Error(), "SECRET")
	_, _, err = ParseOwnerProject("https://SECRET@y.example.com/web", "")
	assert.Error(t, err)
	assert.NotContains(t, err.Error(), "SECRET")
	_, _, err = ParseOwnerProject("https://bot:SECRET@y.example.com:port/a/b", "")
	assert.Error(t, err)
	assert.NotContains(t, err.Error(), "SECRET")
}

// 브랜치 이름이 `-`로 시작해도 git이 옵션으로 읽지 않는다.
func TestFetchBranch_DoesNotReadBranchAsOption(t *testing.T) {
	origin, work := t.TempDir(), t.TempDir()
	git := func(dir string, args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=a@example.com", "-c", "user.name=a"}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
		return strings.TrimSpace(string(out))
	}
	git(origin, "init", "-q", "-b", "main")
	git(origin, "commit", "-q", "--allow-empty", "-m", "main")
	git(origin, "commit", "-q", "--allow-empty", "-m", "branch")
	want := git(origin, "rev-parse", "HEAD")
	git(origin, "update-ref", "refs/heads/--quiet", want)
	git(origin, "reset", "-q", "--hard", "HEAD~1")
	git(work, "init", "-q")
	t.Chdir(work)
	require.NoError(t, FetchBranch(context.Background(), io.Discard, io.Discard, origin, "--quiet"))
	assert.Equal(t, want, git(work, "rev-parse", "FETCH_HEAD"))
}
