package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yona-projects/yona-cli/internal/config"
)

// 담당자는 서버에 등록된 표기로 보낸다. 후보가 많아 다 오지 않았으면 서버에 맡기고, 고칠 때도 만들 때처럼 확인한다.
func TestAssignee_IsCheckedTheSameWay(t *testing.T) {
	isolateConfigDir(t)
	users := `[{"loginId":"kim"}]`
	var assigned []any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/assignableusers"):
			fmt.Fprintf(w, `{"users":%s}`, users)
		case r.Method == http.MethodGet:
			fmt.Fprint(w, `{"owner":"a","name":"b","scope":"PRIVATE"}`)
		case r.Method == http.MethodPost:
			fmt.Fprint(w, `[{"status":201,"location":"/a/b/issue/7"}]`)
		default:
			var body map[string]any
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			assigned = append(assigned, body["assignees"])
			fmt.Fprint(w, `{"result":{"number":7}}`)
		}
	}))
	defer server.Close()
	create := []string{"issue", "create", "-R", "a/b", "--title", "t", "--server", server.URL, "--token", "t", "--assignee"}
	edit := []string{"issue", "edit", "7", "-R", "a/b", "--server", server.URL, "--token", "t", "--assignee"}
	for _, args := range [][]string{create, edit} {
		_, err := runCLI(t, "", append(args, "Kim")...)
		require.NoError(t, err)
	}
	assert.Equal(t, []any{[]any{"kim"}, []any{"kim"}}, assigned)
	_, err := runCLI(t, "", append(edit, "outsider")...)
	assert.ErrorContains(t, err, "outsider")
	users = "[" + strings.TrimSuffix(strings.Repeat(`{"loginId":"x"},`, 100), ",") + "]"
	_, err = runCLI(t, "", append(create, "late")...)
	assert.NoError(t, err)
}

func TestServer_TellsEnvironment(t *testing.T) {
	isolateConfigDir(t)
	cfg := &config.Config{}
	cfg.SetHostUser("https://b.example", "t", "u")
	require.NoError(t, config.Save(cfg))
	t.Setenv(config.ServerEnvVar, "https://a.example")
	for _, args := range [][]string{{"server", "use", "https://b.example"}, {"server", "list"}} {
		out, err := runCLI(t, "", args...)
		require.NoError(t, err)
		assert.Contains(t, out, config.ServerEnvVar, args)
	}
}

func TestPRMerge_RebaseHasNoMessage(t *testing.T) {
	isolateConfigDir(t)
	url, seen := answering(t, `{"number":5}`)
	for _, name := range []string{"--commit-title", "--commit-message"} {
		_, err := runCLI(t, "", "pr", "merge", "5", "-R", "a/b", "--method", "rebase", name, "x", "--server", url, "--token", "t")
		assert.ErrorContains(t, err, name)
	}
	assert.Empty(t, *seen)
}

func TestTypingMistakes_AreInKorean(t *testing.T) {
	isolateConfigDir(t)
	for want, args := range map[string][]string{
		"필수 옵션이 없습니다: --title":    {"issue", "create", "-R", "a/b"},
		"없는 옵션입니다: --yse":         {"team", "delete", "a/b", "--yse"},
		"옵션에 값이 없습니다: --json":     {"pr", "list", "--json"},
		"옵션의 값이 틀렸습니다":            {"pr", "list", "--page", "x"},
		"\"foo\"은(는) yona에 없는 명령": {"foo"},
	} {
		_, err := runCLI(t, "", args...)
		assert.ErrorContains(t, err, want, args)
	}
}

func TestAuthStatus_WorksWithEnvironmentOnly(t *testing.T) {
	isolateConfigDir(t)
	t.Setenv(config.ServerEnvVar, "https://ci.example")
	t.Setenv(config.TokenEnvVar, "abcdefghijkl")
	out, err := runCLI(t, "", "auth", "status")
	require.NoError(t, err)
	assert.Contains(t, out, "https://ci.example")
	assert.NotContains(t, out, "abcdefghijkl")
}

func TestRepoDetection_ExplainsWhy(t *testing.T) {
	isolateConfigDir(t)
	t.Chdir(t.TempDir())
	_, err := runCLI(t, "", "issue", "list", "--server", "http://h", "--token", "t")
	assert.ErrorContains(t, err, "git 저장소가 아니거나 origin이 없습니다")
	t.Setenv("PATH", t.TempDir())
	_, err = runCLI(t, "", "issue", "list", "--server", "http://h", "--token", "t")
	assert.ErrorContains(t, err, "git이 설치되어 있지 않습니다")
}

// 저장할 때 옆에 새 파일을 만들므로, 받기 전의 확인도 그것까지 본다.
func TestBackupExport_ChecksFolderFirst(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root는 권한과 상관없이 쓴다")
	}
	isolateConfigDir(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "b.json")
	require.NoError(t, os.WriteFile(file, []byte("old"), 0o600))
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	url, seen := answering(t, `{}`)
	_, err := runCLI(t, "", "admin", "backup", "export", "-o", file, "--server", url, "--token", "t")
	assert.Error(t, err)
	assert.Empty(t, *seen)
}
