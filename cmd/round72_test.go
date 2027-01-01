package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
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
