package cmd

import (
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

// 사용자를 조회할 수 없는 토큰이어도 없는 담당자이면 이슈를 만들기 전에 끝난다.
func TestAssignee_IsCheckedWithoutUserScope(t *testing.T) {
	isolateConfigDir(t)
	posted := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/assignableusers"):
			fmt.Fprint(w, `{"users":[]}`)
		case strings.HasSuffix(r.URL.Path, "/projects/b"):
			fmt.Fprint(w, `{"owner":"a","name":"b","scope":"PUBLIC"}`)
		case strings.Contains(r.URL.Path, "/users/"):
			w.WriteHeader(http.StatusForbidden)
		case r.Method == http.MethodGet && r.URL.Query().Get("assignee") == "typo":
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"message":"no user by typo"}`)
		case r.Method == http.MethodGet:
			fmt.Fprint(w, `{"items":[]}`)
		case r.Method == http.MethodPost:
			posted++
			fmt.Fprint(w, `[{"status":201,"location":"/a/b/issue/7"}]`)
		default:
			fmt.Fprint(w, `{"result":{"number":7}}`)
		}
	}))
	defer server.Close()
	base := []string{"issue", "create", "-R", "a/b", "--title", "t", "--server", server.URL, "--token", "t", "--assignee"}
	_, err := runCLI(t, "", append(base, "typo")...)
	assert.ErrorContains(t, err, "typo")
	assert.Zero(t, posted)
	_, err = runCLI(t, "", append(base, "outsider")...)
	assert.NoError(t, err)
	assert.Equal(t, 1, posted)
}

func TestWeb_ShowsAddressWhenNoBrowser(t *testing.T) {
	isolateConfigDir(t)
	t.Setenv("BROWSER", "/no/such/browser")
	for _, args := range [][]string{{"browse", "issue", "3", "-R", "a/b"}, {"issue", "view", "3", "-R", "a/b", "--web"}} {
		out, err := runCLI(t, "", append(args, "--server", "http://h")...)
		assert.Error(t, err, args)
		assert.Contains(t, out, "http://h/a/b/issue/3", args)
	}
}

func TestHelp_ExplainsLimits(t *testing.T) {
	readme, err := os.ReadFile("../README.md")
	require.NoError(t, err)
	out, err := runCLI(t, "", "api", "--help")
	require.NoError(t, err)
	assert.Contains(t, out, "값은 언제나 문자열")
	assert.Contains(t, string(readme), "값은 언제나 문자열")
	out, err = runCLI(t, "", "tag", "create", "--help")
	require.NoError(t, err)
	assert.Contains(t, out, "Mercurial")
	assert.Contains(t, string(readme), "Mercurial 프로젝트에서는 태그를")
}

func TestStatus_TellsWhatIsLeftOut(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"assignedIssues":{"openCount":37,"closedCount":5,"items":[{"number":1}]},"assignedPullRequests":{"openCount":1,"items":[{"number":1}]}}`)
	_, errOut, err := runCLISplit(t, "status", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, errOut, "36건")
	assert.Equal(t, 1, strings.Count(errOut, "\n"), errOut)
}

func TestToken_WithoutServerExplains(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "issue", "list", "-R", "a/b", "--token", "abc")
	assert.ErrorContains(t, err, config.ServerEnvVar)
	t.Setenv(config.TokenEnvVar, "abc")
	_, err = runCLI(t, "", "issue", "list", "-R", "a/b")
	assert.ErrorContains(t, err, config.ServerEnvVar)
}

// git이 다른 까닭으로 거절하면 git이 한 말을 그대로 보인다.
func TestRepoDetection_KeepsGitMessage(t *testing.T) {
	isolateConfigDir(t)
	t.Chdir(t.TempDir())
	bin := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\necho 'fatal: detected dubious ownership in repository' >&2\nexit 128\n"), 0o755))
	t.Setenv("PATH", bin)
	_, err := runCLI(t, "", "issue", "list", "--server", "http://h", "--token", "t")
	assert.ErrorContains(t, err, "dubious ownership")
}
