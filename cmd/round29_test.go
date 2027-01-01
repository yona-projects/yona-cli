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
	"github.com/yona-projects/yona-cli/internal/config"
)

func TestWikiHistory_TellsThereMayBeMore(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"history":[{"id":"a"},{"id":"b"}]}`)
	for size, more := range map[string]bool{"2": true, "3": false} {
		_, errOut, err := runCLISplit(t, "wiki", "history", "Home", "-R", "a/b", "--page", "1", "--page-size", size, "--server", url, "--token", "t")
		require.NoError(t, err)
		assert.Equal(t, more, strings.Contains(errOut, "--page 2"), size)
	}
}

func TestViewWeb_RejectsJSON(t *testing.T) {
	isolateConfigDir(t)
	t.Setenv("BROWSER", "true")
	for _, args := range [][]string{{"issue", "view", "7", "-R", "a/b"}, {"pr", "view", "7", "-R", "a/b"}, {"project", "view", "a/b"}} {
		_, err := runCLI(t, "", append(args, "--web", "--json", map[string]string{"project": "name"}[args[0]]+map[string]string{"issue": "title", "pr": "title"}[args[0]], "--server", "http://h")...)
		assert.Error(t, err, args)
		_, err = runCLI(t, "", append(args, "--web", "--server", "http://h")...)
		assert.NoError(t, err, args)
	}
}

// 바꾼 결과는 서버가 답한 것으로 알린다.
func TestChanges_PrintWhatTheServerAnswered(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"result":{"owner":"acme","name":"gadgets","loginId":"kim","role":"manager"}}`)
	out, err := runCLI(t, "", "project", "edit", "acme/widgets", "--name", "gadgets", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, out, "acme/gadgets")
	out, err = runCLI(t, "", "admin", "permission", "add", "kim", "-R", "a/b", "--role", "manager", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, out, "manager")
}

func TestTeamView_ShowsNotificationsAndRole(t *testing.T) {
	isolateConfigDir(t)
	server, _ := newTeamServer(t, map[string]string{
		"GET /user": `{"loginId":"jiho","scopes":["repo","read:org"]}`, "GET /orgs/acme/teams/ux": `{"result":{"path":"acme/ux","notificationsEnabled":false,"role":"maintainer"}}`,
		"GET /orgs/acme/teams/ux/members": `{"result":[]}`, "GET /orgs/acme/teams/ux/projects": `{"result":[]}`,
	})
	out, err := runCLI(t, "", "team", "view", "acme/ux", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, out, "멘션 알림: 끔")
	assert.Contains(t, out, "내 역할: maintainer")
}

func TestConfigSet_RejectsUnclosedQuote(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "config", "set", "browser", `"abc`)
	assert.ErrorContains(t, err, "따옴표")
}

// 전의 판이 저장한 별칭의 따옴표가 닫히지 않았으면 모르는 명령이라고 하지 않고 까닭을 알린다.
func TestAlias_ExplainsUnclosedQuote(t *testing.T) {
	isolateConfigDir(t)
	cfg := &config.Config{Hosts: map[string]config.Host{}}
	cfg.SetAlias("it", "issue create --title don't")
	require.NoError(t, config.Save(cfg))
	_, err := runCLI(t, "", "it")
	assert.ErrorContains(t, err, "따옴표")
}

func TestServerAddress_RejectsQuery(t *testing.T) {
	isolateConfigDir(t)
	for _, address := range []string{"http://h.example/?a=b", "http://h.example/#top"} {
		_, err := runCLI(t, "", "issue", "status", "--server", address, "--token", "t")
		assert.ErrorContains(t, err, "https://yona.example.com", address)
	}
}

func TestHelp_TellsWhoIsNotNotified(t *testing.T) {
	for _, name := range []string{"comment", "close", "reopen"} {
		out, err := runCLI(t, "", "issue", name, "--help")
		require.NoError(t, err)
		assert.Contains(t, out, "알림이 가지 않는다", name)
	}
	out, err := runCLI(t, "", "team", "create", "--help")
	require.NoError(t, err)
	assert.Contains(t, out, "조직에 속한 사람이 만들면")
	readme, err := os.ReadFile("../README.md")
	require.NoError(t, err)
	assert.Contains(t, string(readme), "`admin:org`")
}

// 변경 파일이 없는 풀 리퀘스트에 같은 것을 두 번 묻지 않는다.
func TestPRDiff_AsksOnce(t *testing.T) {
	isolateConfigDir(t)
	asked := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/files") {
			asked++
		}
		fmt.Fprint(w, `{"files":[],"number":1,"mergedCommitIdFrom":"a","mergedCommitIdTo":"a"}`)
	}))
	defer server.Close()
	_, err := runCLI(t, "", "pr", "diff", "1", "-R", "a/b", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Equal(t, 1, asked)
}
