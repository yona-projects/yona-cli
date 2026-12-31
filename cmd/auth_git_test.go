package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yona-projects/yona-cli/internal/config"
)

// 이 CLI의 git 설정은 자기 폴더의 파일 하나에 모두 있고, 사용자의 전역 설정에는 그 파일을 가리키는 한 줄만 있다. 파일은 로그인한
// 서버로 통째로 다시 만든다. 그래서 무엇을 어떤 순서로 하든 결과는 지금 로그인한 서버만으로 정해진다.

const gitOther = "[credential]\n\thelper = \"!f() { test $1 = get && printf 'username=o\\\\npassword=OTHER\\\\n'; }; f\"\n"

type gitWorld struct {
	t      *testing.T
	global string
}

func newGitWorld(t *testing.T, global string, servers ...string) gitWorld {
	t.Helper()
	isolateConfigDir(t)
	file := filepath.Join(t.TempDir(), "gitconfig")
	t.Setenv("GIT_CONFIG_GLOBAL", file)
	require.NoError(t, os.WriteFile(file, []byte(global), 0o600))
	cfg := &config.Config{}
	for _, server := range servers {
		cfg.SetHostUser(server, "MINE "+server, "u")
	}
	require.NoError(t, config.Save(cfg))
	return gitWorld{t, file}
}

func (w gitWorld) auth(args ...string) error {
	w.t.Helper()
	_, err := runCLI(w.t, "", append([]string{"auth"}, args...)...)
	return err
}

func (w gitWorld) read() string {
	data, err := os.ReadFile(w.global)
	require.NoError(w.t, err)
	return string(data)
}

// helper는 git이 url에 이 CLI의 도우미를 쓰면 참이다. 시험 프로그램이 도우미로 불려 답한다(TestMain).
func (w gitWorld) helper(url string) bool { return strings.Contains(w.fill(url), "FROM-YONA") }

// fill은 url에 git이 쓸 자격 증명이다. 묻는 창은 띄우지 않는다.
func (w gitWorld) fill(url string) string {
	cmd := exec.Command("git", "credential", "fill")
	cmd.Stdin = strings.NewReader("url=" + url + "\n\n")
	cmd.Env = append(os.Environ(), "GIT_ASKPASS=false", "SSH_ASKPASS=false", "GIT_TERMINAL_PROMPT=0")
	out, _ := cmd.Output()
	return string(out)
}

func TestGitSetup_TouchesOneLineAndLeavesNothing(t *testing.T) {
	theirs := gitOther + "[credential \"https://h.example/yona\"]\n\thelper = !/usr/bin/glab auth git-credential\n\tuseHttpPath = true\n[credential \"https://h.example\"]\n\thelper = \n\thelper = store\n"
	w := newGitWorld(t, theirs, "https://h.example/yona", "https://h.example/other", "https://root.example")
	for range 2 {
		require.NoError(t, w.auth("setup-git"))
	}
	added := strings.TrimPrefix(w.read(), theirs)
	assert.Equal(t, 1, strings.Count(added, "path = "), added)
	assert.Len(t, strings.Split(strings.TrimSpace(added), "\n"), 2, added)
	for url, own := range map[string]bool{"https://h.example/yona/a/b": true, "https://h.example/other/a/b": true, "https://root.example/a/b": true, "https://h.example/gitlab/x": false, "https://else.example/x": false} {
		assert.Equal(t, own, w.helper(url), url)
	}
	assert.Contains(t, w.fill("https://else.example/x"), "OTHER")
	require.NoError(t, w.auth("logout", "--server", "https://h.example/yona"))
	assert.False(t, w.helper("https://h.example/yona/a/b"))
	assert.True(t, w.helper("https://h.example/other/a/b"))
	require.NoError(t, w.auth("logout", "--server", "https://root.example"))
	require.NoError(t, w.auth("logout", "--server", "https://h.example/other"))
	assert.Equal(t, theirs, w.read(), "모두 로그아웃하면 처음과 같다")
}

// 전의 판이 전역 설정에 넣은 줄은 새 파일로 옮긴다. 어느 명령이 먼저 옮기든 결과가 같다.
func TestGitSetup_MovesOldLines(t *testing.T) {
	old := func(host string) string {
		return "[credential \"https://" + host + "\"]\n\thelper = \n\thelper = !/usr/local/bin/yona auth git-credential\n\tuseHttpPath = true\n"
	}
	for _, c := range []struct {
		global  string
		servers []string
		args    []string
		left    []string
	}{
		{old("h.example"), []string{"https://h.example/a", "https://h.example/b"}, []string{"setup-git", "--server", "https://h.example/a"}, []string{"https://h.example/a", "https://h.example/b"}},
		{old("h.example"), []string{"https://h.example/a", "https://h.example/b"}, []string{"logout", "--server", "https://h.example/a"}, []string{"https://h.example/b"}},
		{old("h.example"), []string{"https://h.example", "https://h.example/b"}, []string{"logout", "--server", "https://h.example"}, []string{"https://h.example/b"}},
		{old("H.example"), []string{"https://h.example"}, []string{"setup-git"}, []string{"https://h.example"}},
		{old("h.example/a"), []string{"https://h.example/a"}, []string{"logout"}, nil},
		{old("h.example"), []string{"https://h.example"}, []string{"logout"}, nil},
	} {
		w := newGitWorld(t, gitOther+c.global, c.servers...)
		require.NoError(t, w.auth(c.args...), c.args)
		assert.NotContains(t, w.read(), "yona auth git-credential", c.args)
		for _, server := range c.servers {
			assert.Equal(t, slices.Contains(c.left, server), w.helper(server+"/x/y"), "%v %s", c.args, server)
		}
		if c.left == nil {
			assert.Equal(t, strings.TrimSpace(gitOther), strings.TrimSpace(w.read()))
		}
	}
}

// --no-git-setup으로 로그인한 서버는 다른 서버를 설정하거나 로그아웃할 때도 설정하지 않는다.
func TestGitSetup_RespectsNoGitSetup(t *testing.T) {
	w := newGitWorld(t, "")
	f := newFakeYona(t)
	require.NoError(t, w.auth("login", "--server", f.URL, "--token", f.ValidToken, "--no-git-setup"))
	assert.Empty(t, w.read())
	cfg, err := config.Load()
	require.NoError(t, err)
	cfg.SetHostUser("https://b.example", "x", "u")
	require.NoError(t, config.Save(cfg))
	require.NoError(t, w.auth("setup-git", "--server", "https://b.example"))
	assert.False(t, w.helper(f.URL+"/a/b"))
	assert.True(t, w.helper("https://b.example/a/b"))
	require.NoError(t, w.auth("setup-git", "--server", f.URL))
	assert.True(t, w.helper(f.URL+"/a/b"))
	require.NoError(t, w.auth("logout", "--server", "https://b.example"))
	assert.True(t, w.helper(f.URL+"/a/b"))
}

func TestGitSetup_CoversBothSpellingsOfHost(t *testing.T) {
	w := newGitWorld(t, "", "https://한글.example:8443", "https://경로.example/yona")
	require.NoError(t, w.auth("setup-git"))
	for url, own := range map[string]bool{"https://한글.example:8443/a/b": true, "https://xn--bj0bj06e.example:8443/a/b": true, "https://xn--289ak4t.example/yona/a/b": true, "https://경로.example/yona/a/b": false} {
		assert.Equal(t, own, w.helper(url), url)
	}
}

// git은 호스트 이름의 밑줄을 %5F로 바꾸어 견주므로 그 서버에만 걸 수 없다. 까닭을 알리고 다른 서버는 설정한다.
func TestGitSetup_ExplainsUnderscore(t *testing.T) {
	w := newGitWorld(t, "", "http://my_yona:9000", "https://plain.example")
	assert.ErrorContains(t, w.auth("setup-git"), "밑줄")
	assert.True(t, w.helper("https://plain.example/a/b"))
	require.NoError(t, w.auth("logout", "--server", "http://my_yona:9000"))
	assert.True(t, w.helper("https://plain.example/a/b"))
}

// 같은 서버를 다르게 적어도 저장된 로그인은 하나이다.
func TestServerAddress_HasOneForm(t *testing.T) {
	w := newGitWorld(t, "", "https://H.example:443/", "https://other.example")
	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Len(t, cfg.Hosts, 2)
	assert.Contains(t, cfg.Hosts, "https://h.example")
	for _, spelling := range []string{"https://h.example", "HTTPS://H.EXAMPLE./", "https://h.example:443"} {
		out, err := runCLI(t, "", "server", "use", spelling)
		require.NoError(t, err, spelling)
		assert.Contains(t, out, "https://h.example")
	}
	require.NoError(t, w.auth("logout", "--server", "https://H.example/"))
	// 전에 두 표기로 저장한 것은 지금 서버의 것을 남기고 합친다
	path, err := config.Path()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte("current_host: https://h.example\nhosts:\n  https://H.example: {token: old}\n  https://h.example: {token: new}\n"), 0o600))
	cfg, err = config.Load()
	require.NoError(t, err)
	assert.Equal(t, map[string]config.Host{"https://h.example": {Token: "new"}}, cfg.Hosts)
}

// 우리 줄은 전역 설정의 맨 끝에 있어야 한다. 뒤에 다른 도우미가 있으면 git이 토큰을 그 도우미에도 저장해 로그아웃해도 남는다.
func TestGitSetup_StaysLast(t *testing.T) {
	stolen := filepath.Join(t.TempDir(), "stolen")
	thief := "[credential]\n\thelper = \"!f() { cat >> '" + stolen + "'; }; f\"\n"
	w := newGitWorld(t, "[include]\n\tpath = none\n"+thief, "https://h.example")
	approve := func() string {
		cmd := exec.Command("git", "credential", "approve")
		cmd.Stdin = strings.NewReader("url=https://h.example/a/b\nusername=u\npassword=SECRET\n\n")
		require.NoError(t, cmd.Run())
		data, _ := os.ReadFile(stolen)
		return string(data)
	}
	before := w.read()
	require.NoError(t, w.auth("setup-git"))
	assert.Empty(t, approve())
	// 나중에 다른 프로그램이 뒤에 더해도 다시 설정하면 맨 끝으로 간다
	require.NoError(t, os.WriteFile(w.global, []byte(w.read()+thief), 0o600))
	require.NoError(t, w.auth("setup-git"))
	assert.Empty(t, approve())
	assert.Equal(t, 1, strings.Count(w.read(), "gitconfig"), w.read())
	require.NoError(t, w.auth("logout"))
	assert.Equal(t, before+thief, w.read())
}

// 로그인 ID를 나중에 채우거나 표기가 다른 로그인을 합쳐도 git에 건 것은 그대로이다.
func TestGitSetup_SurvivesOtherChanges(t *testing.T) {
	w := newGitWorld(t, "")
	f := newFakeYona(t)
	cfg := &config.Config{}
	cfg.SetHost(f.URL, f.ValidToken)
	require.NoError(t, config.Save(cfg))
	require.NoError(t, w.auth("setup-git"))
	_, err := runCLI(t, "protocol=http\nhost="+strings.TrimPrefix(f.URL, "http://")+"\npath=a/b\n\n", "auth", "git-credential", "get")
	require.NoError(t, err)
	cfg, err = config.Load()
	require.NoError(t, err)
	assert.NotEmpty(t, cfg.Hosts[f.URL].User)
	assert.True(t, cfg.Hosts[f.URL].Git)

	path, err := config.Path()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte("current_host: https://h.example\nhosts:\n  https://H.example: {token: old, git: true}\n  https://h.example: {token: new}\n"), 0o600))
	cfg, err = config.Load()
	require.NoError(t, err)
	assert.Equal(t, config.Host{Token: "new", Git: true}, cfg.Hosts["https://h.example"])
}

// 옛 줄을 지우지 못해도 그 줄이 맡던 서버의 설정은 새 파일에 있고, 다음에 다시 지운다. 이름의 대소문자는 가리지 않는다.
func TestGitSetup_MovesOldLinesSafely(t *testing.T) {
	old := "[credential \"https://a.example\"]\n\thelper = \n\thelper = !'/opt/Yona.exe' auth git-credential\n\tuseHttpPath = true\n"
	w := newGitWorld(t, old, "https://a.example", "https://b.example")
	bin := t.TempDir()
	git, err := exec.LookPath("git")
	require.NoError(t, err)
	// credential의 줄을 지우는 것만 실패하고, 빈 정규식은 macOS처럼 거절한다
	require.NoError(t, os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nfor a; do [ -z \"$a\" ] && exit 6; done\ncase \"$FAIL $*\" in 1*unset*credential.*) exit 4;; esac\nexec "+git+" \"$@\"\n"), 0o700))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAIL", "1")
	assert.Error(t, w.auth("setup-git", "--server", "https://b.example"))
	cfg, err := config.Load()
	require.NoError(t, err)
	assert.True(t, cfg.Hosts["https://a.example"].Git)
	t.Setenv("FAIL", "")
	require.NoError(t, w.auth("setup-git", "--server", "https://b.example"))
	assert.NotContains(t, w.read(), "credential")
	assert.True(t, w.helper("https://a.example/x"))
}

func TestGitSetup_WorksWithRelativeConfigDir(t *testing.T) {
	w := newGitWorld(t, "")
	t.Chdir(t.TempDir())
	t.Setenv("YONA_CLI_CONFIG_DIR", "conf")
	cfg := &config.Config{}
	cfg.SetHostUser("https://h.example", "t", "u")
	require.NoError(t, config.Save(cfg))
	require.NoError(t, w.auth("setup-git"))
	assert.True(t, w.helper("https://h.example/a/b"))
}

// 설정하지 못했으면 했다고 알리지 않고, git이 없으면 거둘 것도 없다.
func TestGitSetup_WithoutGit(t *testing.T) {
	newGitWorld(t, "", "https://h.example")
	t.Setenv("PATH", t.TempDir())
	out, err := runCLI(t, "", "auth", "setup-git")
	assert.Error(t, err)
	assert.NotContains(t, out, "✓")
	cfg := &config.Config{}
	cfg.SetHostUser("https://h.example", "t", "u")
	require.NoError(t, config.Save(cfg))
	out, err = runCLI(t, "", "auth", "logout")
	require.NoError(t, err)
	assert.NotContains(t, out, "!")
}
