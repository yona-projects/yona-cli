package gitutil

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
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

func TestRemote_HTTPCloneURL(t *testing.T) {
	owner, project, err := ownerAndProject("http://alice@yona.example.com:8080/acme/widgets.git", "")

	require.NoError(t, err)
	assert.Equal(t, "acme", owner)
	assert.Equal(t, "widgets", project)
}

func TestRemote_HTTPCloneURLWithoutUserOrGitSuffix(t *testing.T) {
	owner, project, err := ownerAndProject("https://yona.example.com/acme/widgets", "")

	require.NoError(t, err)
	assert.Equal(t, "acme", owner)
	assert.Equal(t, "widgets", project)
}

func TestRemote_ScpStyleSSHURL(t *testing.T) {
	owner, project, err := ownerAndProject("git@github.com:yona-projects/yona-cli.git", "")

	require.NoError(t, err)
	assert.Equal(t, "yona-projects", owner)
	assert.Equal(t, "yona-cli", project)
}

func TestRemote_ErrorsOnUnparseableURL(t *testing.T) {
	_, _, err := ownerAndProject("not-a-url", "")

	assert.Error(t, err)
}

func TestRemote_ErrorsOnEmptyURL(t *testing.T) {
	_, _, err := ownerAndProject("", "")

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

	owner, project, err := DetectRepo(context.Background(), "", nil, false)

	require.NoError(t, err)
	assert.Equal(t, "acme", owner)
	assert.Equal(t, "widgets", project)
}

func TestDetectRepo_ErrorsOutsideGitRepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git이 설치되어 있지 않습니다")
	}
	t.Chdir(t.TempDir())

	_, _, err := DetectRepo(context.Background(), "", nil, false)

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
func TestRemote_UsesServerPath(t *testing.T) {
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
		{"https://user:p%ss@y.example.com/acme/web", "https://y.example.com", "acme", "web"},
		{"https://user:p@s%zz@y.example.com/acme/web", "", "acme", "web"},
		{"git@y.example.com:yona/server.git", "https://y.example.com/yona", "yona", "server"},
		{"ssh://git@y.example.com:2222/yona/backend/web", "https://y.example.com/yona", "yona/backend", "web"},
	} {
		owner, project, err := ownerAndProject(c.remote, c.server)
		require.NoError(t, err, c.remote)
		assert.Equal(t, []string{c.owner, c.project}, []string{owner, project}, c.remote)
	}
	_, _, err := ownerAndProject("https://y.example.com/yona/web", "https://y.example.com/yona")
	assert.Error(t, err, "하위 경로를 떼면 소유자가 없다")
	_, _, err = ownerAndProject("https://bot:SECRET@y.example.com/web", "")
	assert.Error(t, err)
	assert.NotContains(t, err.Error(), "SECRET")
	_, _, err = ownerAndProject("https://SECRET@y.example.com/web", "")
	assert.Error(t, err)
	assert.NotContains(t, err.Error(), "SECRET")
	_, _, err = ownerAndProject("https://bot:SECRET@y.example.com:port/a/b", "")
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
	require.NoError(t, FetchBranch(context.Background(), io.Discard, io.Discard, origin, "--quiet", nil))
	assert.Equal(t, want, git(work, "rev-parse", "FETCH_HEAD"))
}

// 다른 서버의 저장소에서 부른 명령이 지금 서버의 이름이 같은 프로젝트를 다루지 않는다. SSH 별칭은 실제 호스트로 풀어 본다.
// 한 호스트에 서버가 여럿이면 웹 주소는 가장 길게 맞는 하위 경로로 고르고, 하위 경로가 없는 SSH 주소는 서버를 직접
// 정하지 않았으면 멈춘다.
func TestDetectRepo_StopsForOtherServer(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	require.NoError(t, exec.Command("git", "init", "-q").Run())
	require.NoError(t, exec.Command("git", "remote", "add", "origin", "x").Run())
	original := sshHost
	t.Cleanup(func() { sshHost = original })
	sshHost = func(_ context.Context, alias string) string {
		return map[string]string{"work": "x.example.com", "home": "z.example.com", "y.example.com": "10.0.0.5", "six": "fd00::5"}[alias]
	}
	x, y, y2, root := "https://x.example.com", "https://y.example.com/yona", "https://y.example.com/yona2", "https://y.example.com"
	for _, c := range []struct {
		origin, server string
		explicit       bool
		want           string
	}{
		{"https://x.example.com/acme/backend/web", x, false, "acme/backend/web"}, {"https://x.example.com/acme/web.wiki.git", x, false, "!-R acme/web"}, {"git@x.example.com:acme/web.wiki.git", x, false, "!-R acme/web"},
		{"[git@x.example.com:2222]:acme/web.git", x, false, "acme/web"}, {"[x.example.com:2222]:acme/web.git", x, false, "acme/web"}, {"git@[x.example.com]:acme/web.git", x, false, "acme/web"}, {"git@x.example.com:acme/web.git", x, false, "acme/web"}, {"git@work:acme/web.git", x, false, "acme/web"},
		{"https://y.example.com/yona/acme/web", x, false, "!" + y}, {"git@github.com:acme/web.git", x, false, "!github.com"}, {"git@home:acme/web.git", x, false, "!home"}, {"https://bot:SECRET@github.com/acme/web", x, true, "!github.com"},
		{"https://y.example.com/yona/acme/web", root, false, "!" + y}, {"https://y.example.com/yona2/acme/web", y2, false, "acme/web"}, {"https://y.example.com/acme/web", root, false, "acme/web"},
		{"http://x.example.com/acme/web", "http://x.example.com", false, "acme/web"}, {"https://x.example.com:443/acme/web", x, false, "acme/web"}, {"git@x.example.com:acme/web.git", "http://x.example.com/", false, "acme/web"}, {"/srv/mirror/acme/web.git", x, false, "!srv/mirror/acme/web"},
		{"git@y.example.com:acme/web.git", x, false, "!" + y2}, {"git@y.example.com:acme/web.git", x, true, "!" + y2}, {"git@[::1]:acme/web.git", "http://[::1]:9000", false, "acme/web"}, {"[::1]:acme/web.git", "http://[::1]:9000", false, "acme/web"}, {"git@github.com:acme/web.git", x, true, "!-R"},
		{"https://y.example.com/yona/acme/web", x, true, "!YONA_HOST"}, {"https://y.example.com/yona/web", root, false, "yona/web"}, {"https://y.example.com/yona/acme/web", root, true, "yona/acme/web"}, {"git@six:acme/web.git", "http://[fd00::5]:9000", false, "acme/web"},
		{"git@y.example.com:acme/web.git", y, false, "!--server"}, {"git@y.example.com:acme/web.git", y, true, "acme/web"}, {"git@github.com:acme/web.git", "", false, "acme/web"},
	} {
		require.NoError(t, exec.Command("git", "remote", "set-url", "origin", c.origin).Run())
		owner, project, err := DetectRepo(context.Background(), c.server, []string{x, "http://x.example.com", x + ":443", y, y2, root}, c.explicit)
		if want, stop := strings.CutPrefix(c.want, "!"); stop {
			if assert.ErrorContains(t, err, want, c.origin+" "+c.server) {
				assert.NotContains(t, err.Error(), "SECRET")
			}
			continue
		}
		require.NoError(t, err, c.origin)
		assert.Equal(t, c.want, owner+"/"+project)
	}
}

// 다른 사람이 정한 브랜치의 이름에 든 숨은 문자가 오류의 글을 뒤집지 않는다.
func TestCheckoutErrors_ShowHiddenCharacters(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, exec.Command("git", "init", "-q").Run())
	err := FetchBranch(context.Background(), io.Discard, io.Discard, ".", "x\u202ey", nil)
	assert.ErrorContains(t, err, "x<U+202E>y")
	err = CheckoutNewBranchFromFetchHead(context.Background(), io.Discard, io.Discard, ".", "x\u202ey", false, nil)
	assert.ErrorContains(t, err, "x<U+202E>y")
}

// 다시 받을 때 로컬에만 있는 커밋을 말없이 버리지 않는다.
func TestCheckout_KeepsLocalCommits(t *testing.T) {
	t.Chdir(t.TempDir())
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-c", "user.name=a", "-c", "user.email=a@b"}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "master")
	git("commit", "-q", "--allow-empty", "-m", "one")
	git("checkout", "-q", "-b", "feature")
	ctx := context.Background()
	checkout := func(force bool) error {
		require.NoError(t, FetchBranch(ctx, io.Discard, io.Discard, ".", "feature", nil))
		return CheckoutNewBranchFromFetchHead(ctx, io.Discard, io.Discard, ".", "pr-7", force, nil)
	}
	require.NoError(t, checkout(false))
	git("checkout", "-q", "feature")
	git("commit", "-q", "--allow-empty", "-m", "two")
	require.NoError(t, checkout(false), "앞선 커밋만 있으면 따라간다")
	assert.Equal(t, git("rev-parse", "feature"), git("rev-parse", "pr-7"))
	git("commit", "-q", "--allow-empty", "-m", "mine")
	mine := git("rev-parse", "pr-7")
	assert.ErrorContains(t, checkout(false), "--force")
	assert.Equal(t, mine, git("rev-parse", "pr-7"))
	require.NoError(t, checkout(true))
	assert.Equal(t, git("rev-parse", "feature"), git("rev-parse", "pr-7"))
}

// 이 호출에만 준 토큰은 그 서버에만 보낸다. 넘겨지는 다른 호스트나 하위 모듈의 호스트가 물어도 주지 않는다.
func TestFetchBranch_GivesTokenOnlyToServer(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	t.Chdir(t.TempDir())
	require.NoError(t, exec.Command("git", "init", "-q").Run())
	var leaked []string
	stranger := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, secret, ok := r.BasicAuth(); ok {
			leaked = append(leaked, secret)
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="x"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(stranger.Close)
	// 인증을 묻지 않고 바로 넘긴다. 먼저 물으면 git은 이미 받은 토큰을 다른 호스트에 보내지 않아 새지 않는다
	asked := 0
	elsewhere := strings.Replace(stranger.URL, "127.0.0.1", "localhost", 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		http.Redirect(w, r, elsewhere+r.URL.RequestURI(), http.StatusFound)
	}))
	t.Cleanup(server.Close)
	err := FetchBranch(context.Background(), io.Discard, io.Discard, server.URL+"/acme/web", "x", &Login{User: "jiho", Token: "SECRET"})
	assert.Error(t, err)
	assert.NotZero(t, asked)
	assert.Empty(t, leaked)
}

// 받은 뒤의 체크아웃도 LFS 파일을 내려받으며 자격 증명을 묻는다. http로 적은 서버가 https로 넘기는 것까지 준다.
func TestLogin_ReachesCheckoutAndHTTPS(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	t.Chdir(t.TempDir())
	for _, args := range [][]string{{"init", "-q", "-b", "master"}, {"-c", "user.name=a", "-c", "user.email=a@b", "commit", "-q", "--allow-empty", "-m", "one"}, {"fetch", "-q", ".", "master"}} {
		require.NoError(t, exec.Command("git", args...).Run())
	}
	hook := "#!/bin/sh\nfor at in http://h https://h https://other http://h:81 http://a_b; do echo \"$at\"; printf 'url=%s\\n\\n' \"$at\" | git credential fill 2>/dev/null | grep password; done > seen; exit 0\n"
	require.NoError(t, os.WriteFile(".git/hooks/post-checkout", []byte(hook), 0o755))
	require.NoError(t, CheckoutNewBranchFromFetchHead(context.Background(), io.Discard, io.Discard, "http://h/acme/web", "pr-7", false, &Login{User: "u", Token: "SECRET"}))
	seen, err := os.ReadFile("seen")
	require.NoError(t, err)
	assert.Equal(t, "http://h\npassword=SECRET\nhttps://h\npassword=SECRET\nhttps://other\nhttp://h:81\nhttp://a_b\n", string(seen))
	require.NoError(t, CheckoutNewBranchFromFetchHead(context.Background(), io.Discard, io.Discard, "http://a_b/acme/web", "pr-7", false, &Login{User: "u", Token: "SECRET"}))
	seen, err = os.ReadFile("seen")
	require.NoError(t, err)
	assert.Equal(t, "http://h\nhttps://h\nhttps://other\nhttp://h:81\nhttp://a_b\npassword=SECRET\n", string(seen), "밑줄이 있는 호스트")
	// 하위 경로의 서버이면 같은 호스트의 다른 서비스에는 주지 않는다
	hook = "#!/bin/sh\nfor at in http://$1/yona/acme/lib http://$1/gitlab/x/y http://$1/yonaother/x/y; do echo \"$at\"; printf 'url=%s\\n\\n' \"$at\" | git credential fill 2>/dev/null | grep password; done > seen; exit 0\n"
	for _, host := range []string{"h", "a_b"} {
		require.NoError(t, os.WriteFile(".git/hooks/post-checkout", []byte(strings.ReplaceAll(hook, "$1", host)), 0o755))
		require.NoError(t, CheckoutNewBranchFromFetchHead(context.Background(), io.Discard, io.Discard, "http://"+host+"/yona/acme/web", "pr-7", false, &Login{User: "u", Token: "SECRET"}))
		seen, err = os.ReadFile("seen")
		require.NoError(t, err)
		assert.Equal(t, "http://"+host+"/yona/acme/lib\npassword=SECRET\nhttp://"+host+"/gitlab/x/y\nhttp://"+host+"/yonaother/x/y\n", string(seen))
	}
}

// ownerAndProject는 [DetectRepo]와 같은 순서로 주소를 읽고 나눈다.
func ownerAndProject(address, server string) (string, string, error) {
	r, err := parseRemote(address)
	if err != nil {
		return "", "", err
	}
	return r.split(server)
}

// ~/.netrc에 같은 서버가 있어도 준 토큰을 쓴다. git은 401을 받으면 도우미보다 .netrc를 먼저 본다.
func TestFetchBranch_PrefersLoginToNetrc(t *testing.T) {
	version, err := exec.Command("git", "version").Output()
	require.NoError(t, err)
	var major, minor int
	if _, err := fmt.Sscanf(string(version), "git version %d.%d", &major, &minor); err != nil || major < 2 || major == 2 && minor < 46 {
		t.Skipf("git 2.46부터 있는 http.proactiveAuth가 필요하다: %s", version)
	}
	var users []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, password, ok := r.BasicAuth(); ok {
			users = append(users, user+":"+password)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="yona"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	home := t.TempDir()
	t.Setenv("HOME", home)
	require.NoError(t, os.WriteFile(filepath.Join(home, ".netrc"), []byte("machine 127.0.0.1 login other password NETRC\n"), 0o600))
	t.Chdir(t.TempDir())
	require.NoError(t, exec.Command("git", "init", "-q").Run())
	require.Error(t, FetchBranch(context.Background(), io.Discard, io.Discard, server.URL+"/acme/web", "x", &Login{User: "jiho", Token: "SECRET"}))
	assert.NotEmpty(t, users)
	assert.NotContains(t, users, "other:NETRC")
	assert.Contains(t, users, "jiho:SECRET")
}

// 다른 서버의 하위 모듈은 사용자의 자격 증명 설정을 그대로 쓴다.
func TestLogin_LeavesOtherHostsAlone(t *testing.T) {
	cmd, err := (&Login{User: "u", Token: "t"}).command(context.Background(), "https://y.example.com/a/b", "config", "--get-urlmatch", "credential.useHttpPath", "https://github.com/o/sub.git")
	require.NoError(t, err)
	out, _ := cmd.Output()
	assert.Empty(t, string(out))
	cmd, err = (&Login{User: "u", Token: "t"}).command(context.Background(), "https://y.example.com/a/b", "config", "--get-urlmatch", "credential.useHttpPath", "https://y.example.com/a/b")
	require.NoError(t, err)
	out, err = cmd.Output()
	require.NoError(t, err)
	assert.Equal(t, "true\n", string(out))
}

// TestMain은 개발자의 전역 Git 설정(커밋 서명 등)이 시험에 닿지 않게 한다.
func TestMain(m *testing.M) {
	_ = os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	_ = os.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	os.Exit(m.Run())
}
