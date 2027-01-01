package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yona-projects/yona-cli/internal/config"
)

// answering은 모든 요청에 body로 답하고 받은 요청을 적는 서버이다.
func answering(t *testing.T, body string) (string, *[]string) {
	t.Helper()
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var sent map[string]any
		_ = json.NewDecoder(r.Body).Decode(&sent)
		seen = append(seen, fmt.Sprintf("%s %s %v", r.Method, r.URL.Path, sent["sendNotification"]))
		fmt.Fprint(w, body)
	}))
	t.Cleanup(server.Close)
	return server.URL, &seen
}

// 사이트의 데이터를 모두 바꾸는 복원은 프로젝트나 팀의 삭제처럼 --yes가 있어야 하고, 어느 서버인지 알린다.
func TestBackupImport_NeedsYes(t *testing.T) {
	isolateConfigDir(t)
	url, seen := answering(t, `{"imported":["a"]}`)
	file := filepath.Join(t.TempDir(), "b.json")
	require.NoError(t, os.WriteFile(file, []byte("{}"), 0o600))
	_, err := runCLI(t, "", "admin", "backup", "import", file, "--server", url, "--token", "t")
	assert.ErrorContains(t, err, "--yes")
	assert.ErrorContains(t, err, url)
	assert.Empty(t, *seen)
	_, err = runCLI(t, "", "admin", "backup", "import", file, "--yes", "--server", url, "--token", "t")
	require.NoError(t, err)
}

// 화면에서 만든 이슈처럼 지켜보는 사람과 부른 사람에게 알린다.
func TestIssueCreate_SendsNotification(t *testing.T) {
	isolateConfigDir(t)
	url, seen := answering(t, `[{"status":201,"location":"/a/b/issue/3"}]`)
	_, err := runCLI(t, "", "issue", "create", "-R", "a/b", "--title", "t", "--body", "@kim", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, (*seen)[0], "/issues true")
}

func TestBrowser_ReadsQuotedPath(t *testing.T) {
	isolateConfigDir(t)
	dir := filepath.Join(t.TempDir(), "My Browser")
	require.NoError(t, os.Mkdir(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "run"), []byte("#!/bin/sh\n"), 0o755))
	t.Setenv("BROWSER", `"`+filepath.Join(dir, "run")+`" --new`)
	_, err := runCLI(t, "", "issue", "list", "-R", "a/b", "--web", "--server", "http://h")
	assert.NoError(t, err)
}

// 다른 서버에는 로그인해 있으면 로그인한 서버가 없다고 하지 않는다.
func TestNoLogin_NamesTheServer(t *testing.T) {
	isolateConfigDir(t)
	cfg := &config.Config{Hosts: map[string]config.Host{}}
	cfg.SetHost("https://b.example", "t", "u")
	cfg.SetHost("https://a.example", "t", "u")
	require.NoError(t, config.Save(cfg))
	_, err := runCLI(t, "", "issue", "list", "-R", "a/b", "--server", "https://typo.example")
	assert.ErrorContains(t, err, "https://typo.example")
	_, err = runCLI(t, "", "auth", "logout")
	require.NoError(t, err)
	_, err = runCLI(t, "", "issue", "list", "-R", "a/b")
	assert.ErrorContains(t, err, "yona server use")
	assert.ErrorContains(t, err, "https://b.example")
}

// 없는 항목의 이름은 요청을 보내기 전에 거절한다. 보낸 뒤에 거절하면 만들어 놓고 실패로 끝난다.
func TestJSON_RejectsUnknownFields(t *testing.T) {
	isolateConfigDir(t)
	url, seen := answering(t, `{}`)
	_, err := runCLI(t, "", "org", "create", "x", "--json", "name,titel", "--server", url, "--token", "t")
	assert.ErrorContains(t, err, "쓸 수 없는 이름")
	assert.ErrorContains(t, err, "description")
	assert.Empty(t, *seen)
	// 모든 명령의 --json이 이름을 안다
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if f := c.Flags().Lookup("json"); f != nil && f.Value.Type() == "string" {
			assert.NotEmpty(t, f.Annotations[jsonNamesAnnotation], c.CommandPath())
			_, example, _ := strings.Cut(f.Usage, "--json ")
			for _, name := range splitFields(strings.TrimSuffix(example, ")")) {
				assert.Contains(t, f.Annotations[jsonNamesAnnotation], name, c.CommandPath())
			}
		}
		for _, child := range c.Commands() {
			walk(child)
		}
	}
	walk(NewRootCmd())
}

func TestLists_TellThereIsMore(t *testing.T) {
	isolateConfigDir(t)
	for _, args := range [][]string{{"issue", "list", "-R", "a/b"}, {"pr", "list", "-R", "a/b"}, {"search", "issues", "x"}, {"search", "projects", "x"}, {"search", "prs", "x"}} {
		for _, c := range []struct {
			body string
			more bool
		}{{`{"items":[{"number":1}],"page":1,"totalPages":6,"totalCount":80}`, true}, {`{"items":[{"number":1}],"page":6,"totalPages":6,"totalCount":80}`, false}} {
			url, _ := answering(t, c.body)
			out, errOut, err := runCLISplit(t, append(args, "--server", url, "--token", "t")...)
			require.NoError(t, err)
			assert.Equal(t, c.more, strings.Contains(errOut, "--page 2"), args)
			assert.NotContains(t, out, "--page")
		}
	}
}

func TestPRDiff_MarksBinaryFiles(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"files":[{"path":"logo.png","status":"modified","binary":true}]}`)
	out, err := runCLI(t, "", "pr", "diff", "1", "-R", "a/b", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, out, "이진 파일")
}

func TestProjectView_ShowsWikiMenu(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"owner":"a","name":"b","menus":{"wiki":true}}`)
	out, err := runCLI(t, "", "project", "view", "a/b", "--json", "menus", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, out, `"wiki": true`)
}

func TestAliasSet_RejectsWhatCannotWork(t *testing.T) {
	isolateConfigDir(t)
	for _, c := range [][]string{{"co", "pr chekout"}, {"pv", "yona pr view"}, {"my pr", "pr view"}, {"e", ""}} {
		_, err := runCLI(t, "", "alias", "set", c[0], c[1])
		assert.Error(t, err, c)
	}
	for _, c := range [][]string{{"p", "pr"}, {"pv", "pr view"}, {"mine", "issue list --assignee me"}} {
		_, err := runCLI(t, "", "alias", "set", c[0], c[1])
		assert.NoError(t, err, c)
	}
}

func TestListWeb_RejectsFilters(t *testing.T) {
	isolateConfigDir(t)
	t.Setenv("BROWSER", "true")
	for _, kind := range []string{"issue", "pr"} {
		_, err := runCLI(t, "", kind, "list", "-R", "a/b", "--web", "--state", "closed", "--server", "http://h")
		assert.ErrorContains(t, err, "--state", kind)
		_, err = runCLI(t, "", kind, "list", "-R", "a/b", "--web", "--server", "http://h")
		assert.NoError(t, err, kind)
	}
}

// git 설정에 실패한 서버에서도 저장된 토큰을 준다.
func TestPRCheckout_AlwaysGivesToken(t *testing.T) {
	isolateConfigDir(t)
	t.Chdir(t.TempDir())
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	t.Setenv("GIT_ASKPASS", "false")
	require.NoError(t, exec.Command("git", "init", "-q").Run())
	var password string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/projects/web") {
			fmt.Fprint(w, `{"vcs":"GIT"}`)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/pullrequests/7") {
			fmt.Fprint(w, `{"number":7,"fromProject":{"owner":"acme","name":"web"},"fromBranch":"feature"}`)
			return
		}
		if _, secret, ok := r.BasicAuth(); ok {
			password = secret
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="Yona"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	cfg := &config.Config{Hosts: map[string]config.Host{server.URL: {Token: "SAVED", User: "jiho", Git: true}}, CurrentHost: server.URL}
	require.NoError(t, config.Save(cfg))
	_, err := runCLI(t, "", "pr", "checkout", "7", "-R", "acme/web")
	require.Error(t, err)
	assert.Equal(t, "SAVED", password)
}

func TestLogin_RejectsConflictingOptions(t *testing.T) {
	isolateConfigDir(t)
	url, seen := answering(t, `{"loginId":"u"}`)
	for _, args := range [][]string{{"--token", "OLD", "--with-token"}, {"--token", "FULL", "--scopes", "read:repo"}, {"--with-token", "--scopes", "read:repo"}} {
		_, err := runCLI(t, "NEW\n", append([]string{"auth", "login", "--server", url}, args...)...)
		assert.ErrorContains(t, err, "함께", args)
	}
	assert.Empty(t, *seen)
}
