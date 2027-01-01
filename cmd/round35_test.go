package cmd

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yona-projects/yona-cli/internal/config"
	"github.com/yona-projects/yona-cli/internal/gitutil"
)

func TestIssueView_EmptyListsAreLists(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"result":{"number":1}}`)
	out, err := runCLI(t, "", "issue", "view", "1", "-R", "a/b", "--json", "comments,attachments,events", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.JSONEq(t, `{"comments":[],"attachments":[],"events":[]}`, out)
}

// 주소의 물음표 뒤에 한글이나 공백을 적어도 서버가 읽을 수 있게 보낸다. 이미 적은 %는 그대로 둔다.
func TestAPI_EncodesQuery(t *testing.T) {
	isolateConfigDir(t)
	var uri string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { uri = r.RequestURI; fmt.Fprint(w, `{}`) }))
	defer server.Close()
	_, err := runCLI(t, "", "api", "/x?a=한 b&c=%2F", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Equal(t, "/x?a=%ED%95%9C%20b&c=%2F", uri)
}

// 포크가 더한 LFS 파일은 포크의 서버에서 받는다. 저장소가 LFS의 주소를 정했으면 그것을 따른다.
func TestCheckout_ReadsLFSFromTheFork(t *testing.T) {
	isolateConfigDir(t)
	t.Chdir(t.TempDir())
	git := func(args ...string) {
		require.NoError(t, exec.Command("git", append([]string{"-c", "user.name=a", "-c", "user.email=a@b"}, args...)...).Run(), args)
	}
	git("init", "-q", "-b", "master")
	git("commit", "-q", "--allow-empty", "-m", "one")
	hook := "#!/bin/sh\ngit config lfs.url > seen || true\n"
	require.NoError(t, os.WriteFile(".git/hooks/post-checkout", []byte(hook), 0o755))
	checkout := func() string {
		git("fetch", "-q", ".", "master")
		require.NoError(t, gitutil.CheckoutNewBranchFromFetchHead(context.Background(), io.Discard, io.Discard, "http://h/kim/web", "pr-7", true, &gitutil.Login{User: "u", Token: "t"}))
		data, err := os.ReadFile("seen")
		require.NoError(t, err)
		return strings.TrimSpace(string(data))
	}
	assert.Equal(t, "http://h/kim/web.git/info/lfs", checkout())
	git("checkout", "-q", "master")
	require.NoError(t, os.WriteFile(".lfsconfig", []byte("[lfs]\n\turl = https://lfs.example/x\n"), 0o600))
	git("add", ".lfsconfig")
	git("commit", "-q", "-m", "two")
	assert.Empty(t, checkout())
}

func TestPREdit_AsksPullRequestCandidates(t *testing.T) {
	isolateConfigDir(t)
	var changed bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/pullrequests/5/assigneecandidates"):
			fmt.Fprint(w, `{"users":[]}`)
		case strings.HasSuffix(r.URL.Path, "/assignableusers"):
			fmt.Fprint(w, `{"users":[{"loginId":"lee"}]}`)
		default:
			changed = true
			fmt.Fprint(w, `{"number":5}`)
		}
	}))
	defer server.Close()
	_, err := runCLI(t, "", "pr", "edit", "5", "-R", "a/b", "--title", "New", "--assignee", "lee", "--server", server.URL, "--token", "t")
	assert.ErrorContains(t, err, "lee")
	assert.False(t, changed)
}

func TestIssueStatus_TellsAboutPages(t *testing.T) {
	isolateConfigDir(t)
	full, _ := answering(t, `{"result":[`+strings.TrimSuffix(strings.Repeat(`{"number":1,"state":"CLOSED"},`, 10), ",")+`]}`)
	none, _ := answering(t, `{"result":[]}`)
	for _, c := range []struct{ url, page, want string }{{full, "1", "--page 2"}, {none, "9", "9쪽에는"}, {none, "1", ""}} {
		_, errOut, err := runCLISplit(t, "issue", "status", "--filter", "assigned", "--page", c.page, "--server", c.url, "--token", "t")
		require.NoError(t, err)
		if c.want == "" {
			assert.Empty(t, errOut)
		} else {
			assert.Contains(t, errOut, c.want)
		}
	}
}

func TestAuthStatus_FollowsGivenOptions(t *testing.T) {
	isolateConfigDir(t)
	cfg := &config.Config{Hosts: map[string]config.Host{}}
	cfg.SetHost("https://a.example", "abcdefghijklmnop", "u")
	require.NoError(t, config.Save(cfg))
	out, err := runCLI(t, "", "auth", "status", "--token", "zzzzyyyyxxxxwwww")
	require.NoError(t, err)
	assert.Contains(t, out, "* https://a.example (--token)")
	assert.Contains(t, out, "zzzz********wwww")
	t.Setenv(config.ServerEnvVar, "https://other.example")
	_, errOut, err := runCLISplit(t, "auth", "status", "--server", "https://a.example")
	require.NoError(t, err)
	assert.NotContains(t, errOut, config.ServerEnvVar)
}

func TestPRMerge_IgnoresEmptyText(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"number":5,"mergeMethod":"rebase"}`)
	_, err := runCLI(t, "", "pr", "merge", "5", "-R", "a/b", "--method", "rebase", "--commit-title", "", "--server", url, "--token", "t")
	assert.NoError(t, err)
}

func TestTypingMistakes_BadSyntax(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "issue", "list", "---state", "open")
	assert.ErrorContains(t, err, "옵션을 잘못 적었습니다: ---state")
}
