package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// UTF-8이 아닌 글은 서버에 보내면 글자가 깨져 되돌릴 수 없으므로 보내기 전에 멈춘다.
func TestText_RejectsOtherEncodings(t *testing.T) {
	isolateConfigDir(t)
	sent := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			sent++
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	cp949 := "\xb0\xa1\xb3\xaa"
	for _, content := range []string{cp949, "\xff\xfea\x00b\x00"} {
		file := filepath.Join(t.TempDir(), "k.md")
		require.NoError(t, os.WriteFile(file, []byte(content), 0o600))
		_, err := runCLI(t, "", "wiki", "edit", "T", "-R", "a/b", "--content-file", file, "--server", server.URL, "--token", "t")
		assert.ErrorContains(t, err, "UTF-8")
	}
	for _, args := range [][]string{{"issue", "create", "-R", "a/b", "--title", "t", "--body", cp949}, {"api", "/x", "-f", "a=" + cp949}, {"org", "create", cp949}} {
		_, err := runCLI(t, "", append(args, "--server", server.URL, "--token", "t")...)
		assert.ErrorContains(t, err, "UTF-8", args)
	}
	assert.Zero(t, sent)
}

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
