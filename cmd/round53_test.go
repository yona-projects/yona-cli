package cmd

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 값을 기다리는 옵션으로 끝나는 별칭은 앞에 다른 옵션을 적어도 뒤에 적은 것을 값으로 받는다.
func TestAlias_EndingWithWaitingOption(t *testing.T) {
	isolateConfigDir(t)
	query, body := "", ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			data, _ := io.ReadAll(r.Body)
			body = string(data)
		}
		query = r.URL.Path + "?" + r.URL.Query().Get("author")
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer server.Close()
	for name, expansion := range map[string]string{"by": "issue list --author", "say": "issue comment 5 -R a/b --body"} {
		_, err := runCLI(t, "", "alias", "set", name, expansion)
		require.NoError(t, err)
	}
	_, err := runCLI(t, "", "-R", "c/d", "--server", server.URL, "--token", "t", "by", "jiho")
	require.NoError(t, err)
	assert.Equal(t, "/-_-api/v1/owners/c/projects/d/issues?jiho", query)
	_, err = runCLI(t, "", "--server", server.URL, "--token=SECRET", "say")
	assert.Error(t, err)
	assert.Empty(t, body)
}

func TestBackupImport_SendsOnlyFileName(t *testing.T) {
	isolateConfigDir(t)
	got := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		got = string(data)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	dir := t.TempDir()
	file := filepath.Join(dir, "b.json")
	require.NoError(t, os.WriteFile(file, []byte(`{}`), 0o600))
	_, _ = runCLI(t, "", "admin", "backup", "import", file, "--yes", "--server", server.URL, "--token", "t")
	assert.Contains(t, got, "filename=")
	assert.NotContains(t, got, dir)
}

func TestCompletionScript_AfterOption(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "-R", "a/b", "completion", "bash") // 스크립트는 표준출력에 바로 나온다
	assert.NoError(t, err)
}

func TestAPI_NamesOtherServer(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "api", "https://y.example.com/-_-api/v1/user", "--server", "http://y.example.com", "--token", "t")
	assert.ErrorContains(t, err, "https://y.example.com은(는) 지금 서버(http://y.example.com)의 주소가 아닙니다")
}
