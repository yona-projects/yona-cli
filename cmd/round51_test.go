package cmd

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAPI_AcceptsFullAddressOfSameServer(t *testing.T) {
	isolateConfigDir(t)
	path := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	_, err := runCLI(t, "", "api", server.URL+"/-_-api/v1/user", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Equal(t, "/-_-api/v1/user", path)
	path = ""
	_, err = runCLI(t, "", "api", "https://other.example.com/-_-api/v1/user", "--server", server.URL, "--token", "t")
	assert.ErrorContains(t, err, "주소가 아닙니다")
	assert.Empty(t, path)
}

func TestLogin_TokenFileWithMark(t *testing.T) {
	isolateConfigDir(t)
	f := newFakeYona(t)
	_, err := runCLI(t, "\ufeff"+f.ValidToken+"\r\n", "auth", "login", "--server", f.URL, "--with-token")
	assert.NoError(t, err)
}

func TestVersionAndHelp_InsideGroup(t *testing.T) {
	isolateConfigDir(t)
	for _, args := range [][]string{{"issue", "--version"}, {"issue", "list", "--version"}} {
		_, err := runCLI(t, "", args...)
		assert.ErrorContains(t, err, "yona --version", args)
	}
	out, err := runCLI(t, "", "-R", "a/b", "issue", "help", "list")
	require.NoError(t, err)
	assert.Contains(t, out, "yona issue list")
	out, err = runCLI(t, "", "team", "edit", "--help")
	require.NoError(t, err)
	assert.NotContains(t, out, "default true")
}
