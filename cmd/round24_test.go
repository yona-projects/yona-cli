package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yona-projects/yona-cli/internal/config"
)

// 이슈가 없는 구분은 상태를 가리지 않을 때도 null이 아니라 빈 목록이다.
func TestIssueStatus_EmptySectionIsAList(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"result":[]}`)
	}))
	defer server.Close()
	out, err := runCLI(t, "", "issue", "status", "--state", "all", "--json", "assigned", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.JSONEq(t, `{"assigned":[]}`, out)
}

// --json으로 고른 구분만 읽는다. 나머지까지 모든 쪽을 읽으면 느리고, 쓰지 않을 구분의 오류로 실패한다.
func TestIssueStatus_ReadsOnlyRequestedSections(t *testing.T) {
	isolateConfigDir(t)
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Query().Get("filter"))
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"result":[]}`)
	}))
	defer server.Close()
	out, err := runCLI(t, "", "issue", "status", "--json", "assigned,mentioned", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"assigned", "mentioned"}, asked)
	assert.JSONEq(t, `{"assigned":[],"mentioned":[]}`, out)
}

func TestPREdit_HelpMentionsReviewers(t *testing.T) {
	out, err := runCLI(t, "", "pr", "--help")
	require.NoError(t, err)
	assert.Regexp(t, `edit +.*리뷰어`, out)
}

// 모르는 구분은 빈 결과가 아니라 오류이다.
func TestIssueStatus_RejectsUnknownSections(t *testing.T) {
	isolateConfigDir(t)
	for _, args := range [][]string{{"--filter", "bogus"}, {"--filter", "bogus", "--json", "assigned"}, {"--filter", "created", "--json", "assigned"}, {"--json", "number,title"}, {"--json", "assigned,titel"}} {
		_, err := runCLI(t, "", append([]string{"issue", "status", "--server", "http://127.0.0.1:1", "--token", "t"}, args...)...)
		if assert.Error(t, err, args) {
			assert.Regexp(t, `favorite|쓸 수 있는 이름: created$`, err.Error(), args)
		}
	}
}

func TestIssueStatus_ReadsEachPageOnce(t *testing.T) {
	isolateConfigDir(t)
	var pages []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		pages = append(pages, page)
		issues := []map[string]any{}
		for i := 0; page != "3" && i < 100; i++ {
			issues = append(issues, map[string]any{"number": json.Number(page + fmt.Sprintf("%02d", i)), "state": "OPEN", "title": "t", "owner": "o", "project": map[string]any{"name": "p"}})
		}
		assert.NoError(t, json.NewEncoder(w).Encode(map[string]any{"result": issues}))
	}))
	defer server.Close()
	out, err := runCLI(t, "", "issue", "status", "--filter", "assigned", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, out, "(200건)")
	assert.Equal(t, []string{"1", "2", "3"}, pages)
}

func TestAlias_KeepsQuotedWords(t *testing.T) {
	isolateConfigDir(t)
	var label string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query().Get("keyword"); q != "" {
			label = q
		}
		fmt.Fprint(w, `{}`)
	}))
	defer server.Close()
	for _, quoted := range []string{`"good first"`, `'good first'`, `good\ first`} {
		label = ""
		_, err := runCLI(t, "", "alias", "set", "lb", "search issues "+quoted)
		require.NoError(t, err)
		_, _ = runCLI(t, "", "lb", "--server", server.URL, "--token", "t") // 서버가 받은 낱말만 본다
		assert.Equal(t, "good first", label, quoted)
	}
	_, err := runCLI(t, "", "alias", "set", "bad", `issue list --label "good`)
	assert.ErrorContains(t, err, "따옴표")
}

func TestServerAddress_NeedsScheme(t *testing.T) {
	isolateConfigDir(t)
	for _, address := range []string{"yona.example.com", "localhost:9000", "ftp://h.example", "https://"} {
		for _, args := range [][]string{{"auth", "login"}, {"issue", "status", "--token", "t"}} {
			_, err := runCLI(t, "", append(args, "--server", address)...)
			assert.ErrorContains(t, err, "https://yona.example.com", "%v %s", args, address)
		}
	}
}

// git에 걸지 않은 서버이면 저장된 토큰을 이 호출에 준다.
func TestPRCheckout_UsesSavedTokenWithoutGitSetup(t *testing.T) {
	isolateConfigDir(t)
	t.Chdir(t.TempDir())
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	t.Setenv("GIT_ASKPASS", "false")
	require.NoError(t, exec.Command("git", "init", "-q").Run())
	var password string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/projects/web"):
			_, _ = w.Write([]byte(`{"vcs":"GIT"}`))
		case strings.HasSuffix(r.URL.Path, "/pullrequests/7"):
			fmt.Fprint(w, `{"number":7,"fromProject":{"owner":"acme","name":"web"},"fromBranch":"feature"}`)
		case strings.HasSuffix(r.URL.Path, "/v1/user"):
			fmt.Fprint(w, `{"loginId":"jiho"}`)
		default:
			if _, secret, ok := r.BasicAuth(); ok {
				password = secret
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("WWW-Authenticate", `Basic realm="Yona"`)
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer server.Close()
	cfg := &config.Config{Hosts: map[string]config.Host{}}
	cfg.SetHost(server.URL, "SAVED", "jiho")
	require.NoError(t, config.Save(cfg))
	_, err := runCLI(t, "", "pr", "checkout", "7", "-R", "acme/web")
	require.Error(t, err)
	assert.Equal(t, "SAVED", password)
}
