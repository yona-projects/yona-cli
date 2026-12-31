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

// 서버는 담당자와 라벨이 없으면 그 항목을 빼고, 댓글마다 첨부를 준다.
func TestIssueView_KeepsWhatTheServerSends(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"result":{"number":1,"comments":[{"id":1,"attachments":[{"name":"a.png"}]}]}}`)
	out, err := runCLI(t, "", "issue", "view", "1", "-R", "a/b", "--json", "assignees,labels,comments", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, out, `"assignees": []`)
	assert.Contains(t, out, `"labels": []`)
	assert.Contains(t, out, "a.png")
}

// 담당자나 라벨이 틀렸으면 이슈를 만들기 전에 끝난다. 만들면 사람들에게 알림도 간다.
func TestIssueCreate_ChecksBeforeCreating(t *testing.T) {
	isolateConfigDir(t)
	posted := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/assignableusers"):
			fmt.Fprint(w, `{"users":[{"loginId":"bobby"},{"loginId":"Bob"}]}`)
		case strings.HasSuffix(r.URL.Path, "/labels"):
			fmt.Fprint(w, `{"labels":[{"id":1,"labelName":"high","category":"P","isExclusive":true},{"id":2,"labelName":"low","category":"P","isExclusive":true},{"id":3,"labelName":"bug","category":"T"}]}`)
		case r.Method == http.MethodPost:
			posted++
			fmt.Fprint(w, `[{"status":201,"location":"/a/b/issue/7"}]`)
		default:
			fmt.Fprint(w, `{"result":{"number":7}}`)
		}
	}))
	defer server.Close()
	base := []string{"issue", "create", "-R", "a/b", "--title", "t", "--server", server.URL, "--token", "t"}
	_, err := runCLI(t, "", append(base, "--assignee", "bbo")...)
	assert.ErrorContains(t, err, "bbo")
	_, err = runCLI(t, "", append(base, "--label", "high", "--label", "low")...)
	assert.ErrorContains(t, err, "하나만")
	assert.Zero(t, posted)
	_, err = runCLI(t, "", append(base, "--assignee", "bob", "--label", "high", "--label", "bug")...)
	assert.NoError(t, err)
	assert.Equal(t, 1, posted)
}

func TestPRCheckout_ExplainsOtherVCS(t *testing.T) {
	isolateConfigDir(t)
	t.Chdir(t.TempDir())
	url, _ := answering(t, `{"vcs":"Mercurial","number":3,"loginId":"u","fromProject":{"owner":"a","name":"b"},"fromBranch":"x"}`)
	_, err := runCLI(t, "", "pr", "checkout", "3", "-R", "a/b", "--server", url, "--token", "t")
	assert.ErrorContains(t, err, "Mercurial")
}

func TestAuthStatus_TellsWhatIsUsed(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "auth", "status")
	assert.ErrorContains(t, err, "yona auth login --server")
	f := newFakeYona(t)
	loginTo(t, f)
	cfg, err := config.Load()
	require.NoError(t, err)
	cfg.SetHostUser("https://b.example", "t", "bee")
	require.NoError(t, config.Save(cfg))
	out, err := runCLI(t, "", "auth", "status", "--server", "https://b.example")
	require.NoError(t, err)
	assert.Contains(t, out, "bee")
	assert.NotContains(t, out, f.URL)
	_, err = runCLI(t, "", "auth", "status", "--server", "https://c.example")
	assert.ErrorContains(t, err, "https://c.example")
	t.Setenv(config.TokenEnvVar, "bot")
	for _, args := range [][]string{{"auth", "status"}, {"auth", "login", "--server", f.URL, "--token", f.ValidToken, "--no-git-setup"}} {
		out, err = runCLI(t, "", args...)
		require.NoError(t, err)
		assert.Contains(t, out, config.TokenEnvVar, args)
	}
}

func TestNoLogin_AdviceWorks(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "issue", "list", "-R", "a/b")
	assert.ErrorContains(t, err, "yona auth login --server")
	out, err := runCLI(t, "", "server", "list")
	require.NoError(t, err)
	assert.Contains(t, out, "yona auth login --server")
}

func TestHelp_ExplainsAllFilter(t *testing.T) {
	out, err := runCLI(t, "", "issue", "status", "--help")
	require.NoError(t, err)
	assert.Contains(t, out, "all은 댓글단 이슈와 공유받은 이슈를 뺀다")
}

func TestAPI_RejectsRepeatedField(t *testing.T) {
	isolateConfigDir(t)
	url, seen := answering(t, `{}`)
	_, err := runCLI(t, "", "api", "-f", "title=a", "-f", "title=b", "/x", "--server", url, "--token", "t")
	assert.ErrorContains(t, err, "title")
	assert.Empty(t, *seen)
}

func TestArguments_ExplainUsage(t *testing.T) {
	isolateConfigDir(t)
	for _, args := range [][]string{{"issue", "view"}, {"team", "member", "add", "acme/ux"}, {"browse", "a", "b", "c"}} {
		_, err := runCLI(t, "", args...)
		assert.ErrorContains(t, err, "사용법: yona "+strings.Join(args[:min(len(args), 2)], " ")[:5], args)
		assert.NotContains(t, err.Error(), "arg(s)", args)
	}
}

func TestNumbers_AcceptHash(t *testing.T) {
	isolateConfigDir(t)
	url, seen := answering(t, `{"result":{"number":12}}`)
	_, err := runCLI(t, "", "issue", "view", "#12", "-R", "a/b", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, (*seen)[0], "/issues/12")
	_, err = runCLI(t, "", "issue", "view", "##12", "-R", "a/b", "--server", url, "--token", "t")
	assert.Error(t, err)
}

func TestJSON_NamesAreWhatTheServerFills(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "issue", "status", "--json", "", "--server", "http://h", "--token", "t")
	assert.ErrorContains(t, err, "favorite")
	for _, args := range [][]string{{"pr", "view", "7", "-R", "a/b"}, {"pr", "merge", "7", "-R", "a/b"}, {"search", "prs", "x"}} {
		_, err := runCLI(t, "", append(args, "--json", "authorFirstTime", "--server", "http://h", "--token", "t")...)
		assert.ErrorContains(t, err, "쓸 수 없는 이름", args)
	}
	url, _ := answering(t, `{"items":[{"owner":"a","name":"b","originalProject":{"owner":"o","name":"p"}}],"page":1,"totalPages":1}`)
	out, err := runCLI(t, "", "search", "projects", "x", "--json", "originalProject", "--server", url, "--token", "t")
	require.NoError(t, err)
	var got []map[string]map[string]string
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	assert.Equal(t, "o", got[0]["originalProject"]["owner"])
}
