package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 별칭에 든 옵션보다 사용자가 적은 옵션이 이긴다. 별칭의 앞에 적어도 같다.
func TestAlias_TypedOptionWins(t *testing.T) {
	isolateConfigDir(t)
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer server.Close()
	_, err := runCLI(t, "", "alias", "set", "il", "issue list -R a/b")
	require.NoError(t, err)
	for _, args := range [][]string{{"-R", "c/d", "il"}, {"il", "-R", "c/d"}, {"--server", server.URL, "-R", "c/d", "il"}} {
		paths = nil
		_, err = runCLI(t, "", append(args, "--server", server.URL, "--token", "t")...)
		require.NoError(t, err, args)
		assert.Equal(t, []string{"/-_-api/v1/owners/c/projects/d/issues"}, paths, args)
	}
}

func TestJSON_WithoutNamesBeforeOption(t *testing.T) {
	isolateConfigDir(t)
	for _, args := range [][]string{{"issue", "list", "--json", "-R", "e/f"}, {"issue", "list", "-R", "e/f", "--json", "--limit", "3"}, {"team", "view", "acme/ux", "--json", "--server", "http://h"}} {
		_, err := runCLI(t, "", args...)
		assert.ErrorContains(t, err, "쓸 수 있는 이름:", args)
	}
	_, err := runCLI(t, "", "issue", "list", "-R", "e/f", "--json", "number,", "title")
	assert.ErrorContains(t, err, "붙여")
}

// 파일의 경로는 서버에 보내지 않으므로 UTF-8이 아니어도 된다. 보내는 이름은 확인한다.
func TestFileArgument_MayHaveOtherEncoding(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"name":"ok.png"}`)
	file := filepath.Join(t.TempDir(), "\xb0\xa1.png")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Skip("이 파일 시스템은 UTF-8이 아닌 이름을 받지 않는다")
	}
	_, err := runCLI(t, "", "wiki", "attach", file, "--name", "ok.png", "-R", "a/b", "--server", url, "--token", "t")
	assert.NoError(t, err)
	_, err = runCLI(t, "", "wiki", "attach", file, "-R", "a/b", "--server", url, "--token", "t")
	assert.ErrorContains(t, err, "UTF-8")
	_, err = runCLI(t, "", "admin", "backup", "import", file, "--yes", "--server", url, "--token", "t")
	if err != nil {
		assert.NotContains(t, err.Error(), "UTF-8")
	}
}

func TestAPI_FullAddressInOtherSpelling(t *testing.T) {
	isolateConfigDir(t)
	got := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.RequestURI()
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	at := strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	for _, address := range []string{strings.Replace(at, "http://localhost", "HTTP://LOCALHOST", 1), at + "/base"} {
		_, err := runCLI(t, "", "api", address+"/-_-api/v1/a%2Fb?x=1", "--server", strings.ToLower(address), "--token", "t")
		require.NoError(t, err, address)
		assert.True(t, strings.HasSuffix(got, "/-_-api/v1/a%2Fb?x=1") && !strings.Contains(got, "localhost") && !strings.Contains(got, "LOCALHOST"), got)
	}
}

func TestTeamReviewer_SaysServerVersion(t *testing.T) {
	out, err := runCLI(t, "", "pr", "edit", "--help")
	require.NoError(t, err)
	assert.Contains(t, out, "Yona 2.1")
}
