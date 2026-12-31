package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yona-projects/yona-cli/internal/config"
)

// 하위 경로의 서버가 같은 호스트의 다른 서비스로 넘기면 토큰을 보내지 않는다.
func TestRedirects_StayUnderTheServerPath(t *testing.T) {
	isolateConfigDir(t)
	leaked := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/yona/old/"):
			http.Redirect(w, r, strings.Replace(r.URL.EscapedPath(), "/yona/old/", "/yona/", 1), http.StatusFound)
		case strings.HasPrefix(r.URL.Path, "/yona/-_-api/v1/orgs/acme/teams"):
			fmt.Fprint(w, `{"result":[]}`)
		case strings.HasPrefix(r.URL.Path, "/yona/"):
			http.Redirect(w, r, "/yona-sso/login", http.StatusFound)
		default:
			leaked = r.Header.Get("Authorization")
			fmt.Fprint(w, `{"result":{}}`)
		}
	}))
	defer server.Close()
	_, err := runCLI(t, "", "issue", "view", "1", "-R", "acme/w", "--server", server.URL+"/yona", "--token", "SECRET")
	assert.ErrorContains(t, err, "따라가지 않았습니다")
	assert.Empty(t, leaked)
	_, err = runCLI(t, "", "team", "list", "acme", "--server", server.URL+"/yona", "--token", "SECRET")
	assert.NoError(t, err)
}

func TestPRDiff_ExplainsTooLargeFile(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"files":[{"path":"big.js","status":"modified","patch":null,"truncated":true}]}`)
	out, err := runCLI(t, "", "pr", "diff", "7", "-R", "a/b", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.NotContains(t, out, "일부만")
	assert.Contains(t, out, "너무 커서 보여 줄 수 없습니다")
}

func TestLists_ExplainPagePastTheEnd(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"items":[],"page":5,"totalPages":2,"totalCount":20}`)
	none, _ := answering(t, `{"items":[],"page":1,"totalPages":0,"totalCount":0}`)
	for _, args := range [][]string{{"issue", "list", "-R", "a/b"}, {"pr", "list", "-R", "a/b"}, {"search", "issues", "x"}, {"search", "projects", "x"}, {"search", "prs", "x"}} {
		out, err := runCLI(t, "", append(args, "--page", "5", "--server", url, "--token", "t")...)
		require.NoError(t, err)
		assert.Contains(t, out, "2쪽까지", args)
		out, err = runCLI(t, "", append(args, "--server", none, "--token", "t")...)
		require.NoError(t, err)
		assert.NotContains(t, out, "쪽까지", args)
	}
}

// 충돌이 있어 병합 결과가 없는 풀 리퀘스트에도 마지막 커밋을 가리켜 댓글을 단다.
func TestPRComment_WorksOnConflict(t *testing.T) {
	isolateConfigDir(t)
	var sent []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/commits") {
			fmt.Fprint(w, `{"commits":[{"commitId":"old"},{"commitId":"new"}]}`)
			return
		}
		var body map[string]any
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		sent = append(sent, body)
		if body["commitId"] == nil {
			w.WriteHeader(http.StatusConflict)
			fmt.Fprint(w, `{"message":"the pull request has no merge result yet, commitId is required"}`)
			return
		}
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{"result":{"id":1}}`)
	}))
	defer server.Close()
	_, err := runCLI(t, "", "pr", "comment", "5", "-R", "a/b", "--body", "rebase", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"body": "rebase", "commitId": "new"}, sent[len(sent)-1])
}

func TestPRCreate_NamesTheOpenOne(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		fmt.Fprint(w, `{"message":"already open","pullRequest":{"number":12,"url":"/a/b/pullRequest/12"}}`)
	}))
	defer server.Close()
	_, err := runCLI(t, "", "pr", "create", "-R", "a/b", "--title", "t", "--from", "a/b", "--from-branch", "x", "--to-branch", "y", "--server", server.URL, "--token", "t")
	assert.ErrorContains(t, err, "#12")
}

// `read:org`만 있는 토큰으로도 조직은 본다. 프로젝트 목록은 그것을 볼 때만 읽는다.
func TestOrgView_WorksWithReadOrgOnly(t *testing.T) {
	isolateConfigDir(t)
	asked := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/projects") {
			asked++
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"message":"the token scope does not allow this request"}`)
			return
		}
		fmt.Fprint(w, `{"result":{"name":"acme"}}`)
	}))
	defer server.Close()
	base := []string{"org", "view", "acme", "--server", server.URL, "--token", "t"}
	out, err := runCLI(t, "", append(base, "--json", "name")...)
	require.NoError(t, err)
	assert.JSONEq(t, `{"name":"acme"}`, out)
	assert.Zero(t, asked)
	out, errOut, err := runCLISplit(t, base...)
	require.NoError(t, err)
	assert.Contains(t, out, "acme")
	assert.Contains(t, errOut, "read:repo")
	_, err = runCLI(t, "", append(base, "--json", "projects")...)
	assert.Error(t, err)
}

// 서버를 주지 않으면 지금 서버에 다시 로그인한다.
func TestLogin_UsesCurrentServer(t *testing.T) {
	isolateConfigDir(t)
	f := newFakeYona(t)
	loginTo(t, f)
	_, err := runCLI(t, "", "auth", "login", "--token", f.ValidToken, "--no-git-setup")
	require.NoError(t, err)
	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Equal(t, f.URL, cfg.CurrentHost)
}

func TestHelp_DoesNotSayRESTIsSilent(t *testing.T) {
	for _, name := range []string{"comment", "close", "reopen"} {
		out, err := runCLI(t, "", "issue", name, "--help")
		require.NoError(t, err)
		assert.Contains(t, out, "이 명령으로는 아무에게도 알림이 가지 않는다", name)
	}
}

func TestJSON_KnowsEveryServerField(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"number":7,"mergeMethods":["merge","squash"],"checkedCommitId":"c","tags":[{"name":"v1","verification":{"verified":true}}]}`)
	out, err := runCLI(t, "", "pr", "view", "7", "-R", "a/b", "--json", "mergeMethods,checkedCommitId", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, out, "squash")
	out, err = runCLI(t, "", "tag", "list", "-R", "a/b", "--json", "verification", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, out, `"verified": true`)
}
