package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yona-projects/yona-cli/internal/config"
)

// 별칭의 뒤에서 도움말을 물으면 별칭의 끝 옵션이 그것을 값으로 읽지 않는다.
func TestAlias_HelpAfterName(t *testing.T) {
	isolateConfigDir(t)
	sent := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		sent++
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	_, err := runCLI(t, "", "alias", "set", "say", "issue comment 5 -R a/b --body")
	require.NoError(t, err)
	for _, flag := range []string{"--help", "-h"} {
		out, err := runCLI(t, "", "say", flag, "--server", server.URL, "--token", "t")
		require.NoError(t, err)
		assert.Contains(t, out, "yona issue comment")
	}
	assert.Zero(t, sent)
	_, _ = runCLI(t, "", "say", "본문", "--server", server.URL, "--token", "t")
	assert.NotZero(t, sent)
}

func TestAlias_BrokenConfigIsReported(t *testing.T) {
	isolateConfigDir(t)
	require.NoError(t, os.WriteFile(filepath.Join(os.Getenv(config.ConfigDirEnvVar), "config.yml"), []byte("aliases: [\n"), 0o600))
	_, err := runCLI(t, "", "pv", "12")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "config.yml")
	_, err = runCLI(t, "", "--version")
	assert.NoError(t, err)
}

// Git Bash는 `/`로 시작하는 인자를 Windows의 경로로 바꾼 뒤 넘긴다.
func TestAPI_ExplainsGitBashPath(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "api", "C:/Program Files/Git/-_-api/v1/user", "--server", "http://127.0.0.1:1", "--token", "t")
	assert.ErrorContains(t, err, "MSYS_NO_PATHCONV=1")
}
