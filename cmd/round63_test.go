package cmd

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yona-projects/yona-cli/internal/config"
)

// 값을 빠뜨린 옵션이 뒤의 --token을 글로 읽어 서버에 올리지 않는다.
func TestForgottenValue_DoesNotPostToken(t *testing.T) {
	isolateConfigDir(t)
	sent := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			sent++
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	cfg, err := config.Load()
	require.NoError(t, err)
	cfg.SetHost(server.URL, "saved", "")
	require.NoError(t, config.Save(cfg))
	_, err = runCLI(t, "", "alias", "set", "say", "issue comment 5 -R a/b --body")
	require.NoError(t, err)
	for _, args := range [][]string{{"say", "--token=SECRET"}, {"say", "--token", "SECRET"}, {"say", "-R", "c/d"}, {"issue", "comment", "5", "-R", "a/b", "--body", "--token=SECRET"}, {"issue", "create", "-R", "a/b", "--title", "--token", "SECRET"}} {
		_, err := runCLI(t, "", append(args, "--server", server.URL)...)
		require.Error(t, err, args)
		assert.NotContains(t, err.Error(), "SECRET")
	}
	assert.Zero(t, sent)
	_, _ = runCLI(t, "", "say", "-- 줄로 시작하는 글", "--server", server.URL, "--token", "t")
	assert.Equal(t, 1, sent)
}

func TestLogin_TellsMissingScopes(t *testing.T) {
	isolateConfigDir(t)
	f := newFakeYona(t)
	_, errOut, err := runCLISplit(t, "auth", "login", "--server", f.URL, "--scopes", "repo site_admin")
	require.NoError(t, err)
	assert.Contains(t, errOut, "site_admin")
	assert.False(t, strings.Contains(errOut, "repo,"))
}

func TestServerAddress_HashThenSlash(t *testing.T) {
	isolateConfigDir(t)
	for _, given := range []string{"https://y.example.com/#/", "https://y.example.com/?/", "https://y.example.com/yona/#//"} {
		server, err := config.ResolveServer(given)
		require.NoError(t, err, given)
		assert.Contains(t, []string{"https://y.example.com", "https://y.example.com/yona"}, server)
	}
}

func TestJSON_NamesSeparatedBySpace(t *testing.T) {
	isolateConfigDir(t)
	for _, args := range [][]string{{"issue", "view", "3", "--json", "number", "title"}, {"issue", "list", "--json", "number", "title"}} {
		_, err := runCLI(t, "", append(args, "-R", "a/b")...)
		assert.ErrorContains(t, err, "붙여", args)
	}
}
