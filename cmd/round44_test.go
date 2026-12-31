package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yona-projects/yona-cli/internal/config"
)

// 읽을 수 없는 주소여도 거기 적힌 비밀번호는 보이지 않는다.
func TestServerAddress_ErrorHidesPassword(t *testing.T) {
	isolateConfigDir(t)
	for _, given := range []string{"https://jiho:SE%CRET@y.example.com:port", "https://jiho:SE/CRET@y.example.com", "ftp://jiho:SECRET@y.example.com", "jiho:SECRET@y.example.com"} {
		_, err := config.ResolveServer(given)
		require.Error(t, err, given)
		assert.NotContains(t, err.Error(), "CRET")
	}
	server, err := config.ResolveServer("https://jiho:p%ss@y.example.com")
	require.NoError(t, err)
	assert.Equal(t, "https://y.example.com", server)
}

func TestAPI_ExplainsLeadingSlashAndRepeatedHeader(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "api", "-_-api/v1/user", "--server", "http://h", "--token", "t")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "/-_-api/v1/user")
	_, err = runCLI(t, "", "api", "/x", "-H", "Cookie: a=1", "-H", "cookie: b=2", "--server", "http://h", "--token", "t")
	assert.ErrorContains(t, err, "Cookie")
	assert.ErrorContains(t, err, "두 번")
}

func TestHelp_SaysEnvironmentFirst(t *testing.T) {
	root := NewRootCmd()
	for name, want := range map[string]string{"server": "기본값: YONA_HOST 환경변수, 없으면", "token": "기본값: YONA_TOKEN 환경변수, 없으면"} {
		assert.Contains(t, root.PersistentFlags().Lookup(name).Usage, want)
	}
}
