package cmd

import (
	"os/exec"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 로그인하지 않았으면 -R을 주라고 하기 전에 로그인부터 알린다.
func TestNotLoggedIn_IsToldFirst(t *testing.T) {
	isolateConfigDir(t)
	t.Chdir(t.TempDir())
	_, err := runCLI(t, "", "issue", "list")
	assert.ErrorContains(t, err, "로그인")
	assert.NotContains(t, err.Error(), "--repo")
}

// 토큰은 주었는데 서버를 모르면 -R이 있든 없든 서버를 정하라고 알린다.
func TestTokenWithoutServer_AsksForServer(t *testing.T) {
	isolateConfigDir(t)
	t.Chdir(t.TempDir())
	t.Setenv("YONA_TOKEN", "t")
	for _, args := range [][]string{{"issue", "list"}, {"issue", "list", "-R", "a/b"}} {
		_, err := runCLI(t, "", args...)
		assert.ErrorContains(t, err, "어느 서버의 것인지", args)
	}
}

// 웹 화면만 여는 명령은 그 서버에 로그인하지 않아도 복제본에서 프로젝트를 알아낸다.
func TestWeb_NeedsNoLogin(t *testing.T) {
	isolateConfigDir(t)
	t.Setenv("BROWSER", "true")
	dir := t.TempDir()
	t.Chdir(dir)
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "https://yona.example.com/acme/widgets.git"}} {
		require.NoError(t, exec.Command("git", args...).Run())
	}
	for _, args := range [][]string{{"browse"}, {"issue", "list", "--web"}, {"pr", "list", "--web"}} {
		_, err := runCLI(t, "", append(args, "--server", "https://yona.example.com")...)
		assert.NoError(t, err, args)
	}
}
