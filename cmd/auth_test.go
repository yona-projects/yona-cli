package cmd

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yona-projects/yona-cli/internal/config"
)

func TestAuthLogin_WithTokenFlag_VerifiesAndSavesTokenAndUser(t *testing.T) {
	isolateConfigDir(t)
	f := newFakeYona(t)

	out, err := runCLI(t, "", "auth", "login", "--server", f.URL, "--token", f.ValidToken, "--no-git-setup")

	require.NoError(t, err)
	assert.Contains(t, out, "jiho")
	cfg, loadErr := config.Load()
	require.NoError(t, loadErr)
	assert.Equal(t, f.URL, cfg.CurrentHost)
	assert.Equal(t, f.ValidToken, cfg.Hosts[f.URL].Token)
	assert.Equal(t, "jiho", cfg.Hosts[f.URL].User)
}

func TestAuthLogin_WithTokenFlag_RejectsTokenTheServerDoesNotKnow(t *testing.T) {
	isolateConfigDir(t)
	f := newFakeYona(t)

	_, err := runCLI(t, "", "auth", "login", "--server", f.URL, "--token", "wrong", "--no-git-setup")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "토큰")
	cfg, loadErr := config.Load()
	require.NoError(t, loadErr)
	assert.Empty(t, cfg.Hosts, "확인에 실패한 토큰은 저장하지 않는다")
}

func TestAuthLogin_WithTokenFromStdin(t *testing.T) {
	isolateConfigDir(t)
	f := newFakeYona(t)

	_, err := runCLI(t, f.ValidToken+"\n", "auth", "login", "--server", f.URL, "--with-token", "--no-git-setup")

	require.NoError(t, err)
	cfg, loadErr := config.Load()
	require.NoError(t, loadErr)
	assert.Equal(t, f.ValidToken, cfg.Hosts[f.URL].Token)
}

func TestAuthLogin_ErrorsWithoutServer(t *testing.T) {
	isolateConfigDir(t)

	_, err := runCLI(t, "", "auth", "login", "--token", "x")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "서버")
}

func TestAuthLogout_RemovesStoredHost(t *testing.T) {
	isolateConfigDir(t)
	f := newFakeYona(t)
	loginTo(t, f)

	out, err := runCLI(t, "", "auth", "logout", "--server", f.URL)

	require.NoError(t, err)
	assert.Contains(t, out, "로그아웃")

	cfg, loadErr := config.Load()
	require.NoError(t, loadErr)
	_, ok := cfg.Hosts[f.URL]
	assert.False(t, ok)
}

func TestAuthLogout_ErrorsWhenNotLoggedIn(t *testing.T) {
	isolateConfigDir(t)

	_, err := runCLI(t, "", "auth", "logout", "--server", "https://nope.example.com")

	require.Error(t, err)
}

func TestAuthStatus_ReportsNoLoginWhenEmpty(t *testing.T) {
	isolateConfigDir(t)

	out, err := runCLI(t, "", "auth", "status")

	require.NoError(t, err)
	assert.Contains(t, out, "로그인된 yona 서버가 없습니다")
}

func TestAuthStatus_ListsHostsUserAndMasksToken(t *testing.T) {
	isolateConfigDir(t)
	f := newFakeYona(t)
	f.ValidToken = "abcd1234efgh"
	loginTo(t, f)

	out, err := runCLI(t, "", "auth", "status")

	require.NoError(t, err)
	assert.True(t, strings.Contains(out, f.URL))
	assert.Contains(t, out, "jiho")
	assert.False(t, strings.Contains(out, "abcd1234efgh"))
	assert.Contains(t, out, "abcd")
	assert.Contains(t, out, "efgh")
}

func TestAuthToken_PrintsStoredToken(t *testing.T) {
	isolateConfigDir(t)
	f := newFakeYona(t)
	loginTo(t, f)

	out, err := runCLI(t, "", "auth", "token")

	require.NoError(t, err)
	assert.Equal(t, f.ValidToken+"\n", out)
}
