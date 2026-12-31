package cmd

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadme_BracketsOptionalParts(t *testing.T) {
	data, err := os.ReadFile("../README.md")
	require.NoError(t, err)
	readme := string(data)
	for _, usage := range []string{"`yona issue create [-R <owner/project>]", "`yona pr create [-R <owner/project>]", "`yona label edit <id> [-R ...] [--name] [--color] [--category]`", "`yona wiki create <title> [-R ...] [--content <텍스트>\\|--content-file <파일>]"} {
		assert.Contains(t, readme, usage)
	}
}

// --json에 이름을 주지 않으면 그 명령의 이름을 알린다. 검색은 종류마다 서버가 채우는 것만 안다.
func TestJSON_NamesFitTheCommand(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "team", "list", "acme", "--json", "", "--server", "http://h", "--token", "t")
	assert.ErrorContains(t, err, "memberCount")
	assert.NotContains(t, err.Error(), "number,title")
	for kind, name := range map[string]string{"projects": "title", "issues": "overview"} {
		_, err := runCLI(t, "", "search", kind, "x", "--json", name, "--server", "http://h", "--token", "t")
		assert.ErrorContains(t, err, "쓸 수 없는 이름", kind)
	}
}

func TestListWeb_IgnoresEmptyFilters(t *testing.T) {
	isolateConfigDir(t)
	t.Setenv("BROWSER", "true")
	for _, kind := range []string{"issue", "pr"} {
		_, err := runCLI(t, "", kind, "list", "-R", "a/b", "--web", "--state", "", "--label", "", "--server", "http://h")
		assert.NoError(t, err, kind)
	}
}

func TestLogin_DoesNotSuggestWhatCannotWork(t *testing.T) {
	isolateConfigDir(t)
	onLoopback(t)
	f := newFakeYona(t)
	out, err := runCLI(t, "", "auth", "login", "--server", strings.Replace(f.URL, "127.0.0.1", "yona_dev", 1), "--token", f.ValidToken)
	require.NoError(t, err)
	assert.Contains(t, out, "밑줄")
	assert.NotContains(t, out, "setup-git")
}

func TestPRCreate_LinksTheOpenOne(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		fmt.Fprint(w, `{"message":"already open","pullRequest":{"number":12,"url":"/yona/a/b/pullRequest/12"}}`)
	}))
	defer server.Close()
	_, err := runCLI(t, "", "pr", "create", "-R", "a/b", "--title", "t", "--from", "a/b", "--from-branch", "x", "--to-branch", "y", "--server", server.URL+"/yona", "--token", "t")
	assert.ErrorContains(t, err, "#12 "+server.URL+"/yona/a/b/pullRequest/12")
}

func TestAliasSet_ExplainsLeadingOption(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "alias", "set", "work", "--", "--server https://work.example issue list")
	assert.ErrorContains(t, err, "옵션은 명령 뒤에")
}

func TestWikiHistory_PastTheEnd(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"history":[]}`)
	out, err := runCLI(t, "", "wiki", "history", "Home", "-R", "a/b", "--page", "1", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, out, "이 쪽에는")
}

func TestProjects_WarnAboutScope(t *testing.T) {
	isolateConfigDir(t)
	server, _ := newTeamServer(t, map[string]string{"GET /user": `{"loginId":"jiho","scopes":["read:org","public_repo"]}`, "GET /orgs/acme": `{"result":{"name":"acme","projectCount":7}}`, "GET /owners/acme/projects": `{"projects":[{"owner":"acme","name":"web"}]}`})
	for _, args := range [][]string{{"org", "view", "acme"}, {"project", "list", "acme"}} {
		_, errOut, err := runCLISplit(t, append(args, "--server", server.URL, "--token", "t")...)
		require.NoError(t, err)
		assert.Contains(t, errOut, "read:repo", args)
	}
}
