package cmd

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yona-projects/yona-cli/internal/config"
)

// 담당자와 라벨은 이슈처럼 무엇이든 바꾸기 전에 확인한다.
func TestPREdit_ChecksLikeIssues(t *testing.T) {
	isolateConfigDir(t)
	var changes []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/assigneecandidates"):
			fmt.Fprint(w, `{"users":[{"loginId":"kim"}]}`)
		case strings.HasSuffix(r.URL.Path, "/labels") && r.Method == http.MethodGet:
			fmt.Fprint(w, `{"labels":[{"id":1,"labelName":"high","category":"P","isExclusive":true},{"id":2,"labelName":"low","category":"P","isExclusive":true}]}`)
		default:
			body := new(strings.Builder)
			_, _ = fmt.Fprint(body, r.Method, " ", r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:], " ")
			data := make([]byte, 200)
			n, _ := r.Body.Read(data)
			body.Write(data[:n])
			changes = append(changes, body.String())
			fmt.Fprint(w, `{"number":5}`)
		}
	}))
	defer server.Close()
	base := []string{"pr", "edit", "5", "-R", "a/b", "--title", "New", "--server", server.URL, "--token", "t"}
	_, err := runCLI(t, "", append(base, "--add-label", "high", "--add-label", "low")...)
	assert.ErrorContains(t, err, "하나만")
	_, err = runCLI(t, "", append(base, "--assignee", "nobody")...)
	assert.ErrorContains(t, err, "nobody")
	assert.Empty(t, changes)
	_, err = runCLI(t, "", append(base, "--assignee", "Kim")...)
	require.NoError(t, err)
	assert.Contains(t, strings.Join(changes, "\n"), `["kim"]`)
}

// auth status는 다른 명령이 실제로 쓸 서버와 토큰을 `*`로 보인다.
func TestAuthStatus_MarksWhatCommandsUse(t *testing.T) {
	const a, b, ci = "https://a.example", "https://b.example", "https://ci.example"
	for _, c := range []struct {
		host, token string
		args        []string
		want        []string // 순서대로 `*`가 있는 줄
		fails       string
	}{
		{"", "", nil, []string{"* " + b}, ""},
		{a, "", nil, []string{"* " + a}, ""},
		{ci, "", nil, nil, ci},
		{"", "envtoken1234", nil, []string{"* " + b + " (YONA_TOKEN)"}, ""},
		{ci, "envtoken1234", nil, []string{"* " + ci + " (YONA_TOKEN)"}, ""},
		{"", "envtoken1234", []string{"--server", ci}, []string{"* " + ci + " (YONA_TOKEN)"}, ""},
		{"", "", []string{"--server", a}, []string{"* " + a}, ""},
		{"", " ", nil, nil, "비어"},
		{" ", "", nil, nil, "비어"},
	} {
		t.Run(fmt.Sprint(c.host, c.token, c.args), func(t *testing.T) {
			isolateConfigDir(t)
			cfg := &config.Config{Hosts: map[string]config.Host{}}
			cfg.SetHost(a, "atoken123456", "ua")
			cfg.SetHost(b, "btoken123456", "ub")
			require.NoError(t, config.Save(cfg))
			if c.host != "" {
				t.Setenv(config.ServerEnvVar, c.host)
			}
			if c.token != "" {
				t.Setenv(config.TokenEnvVar, c.token)
			}
			out, err := runCLI(t, "", append([]string{"auth", "status"}, c.args...)...)
			if c.fails != "" {
				assert.ErrorContains(t, err, c.fails)
				return
			}
			require.NoError(t, err)
			var marked []string
			for _, line := range strings.Split(out, "\n") {
				if strings.HasPrefix(line, "* ") {
					marked = append(marked, line)
				}
			}
			assert.Equal(t, c.want, marked, out)
		})
	}
}

func TestPRMerge_TellsWhenTextWasNotUsed(t *testing.T) {
	isolateConfigDir(t)
	for method, told := range map[string]bool{"rebase": true, "merge": false} {
		url, _ := answering(t, `{"number":5,"mergeMethod":"`+method+`"}`)
		_, errOut, err := runCLISplit(t, "pr", "merge", "5", "-R", "a/b", "--commit-title", "x", "--server", url, "--token", "t")
		require.NoError(t, err)
		assert.Equal(t, told, strings.Contains(errOut, "쓰지 않았습니다"), method)
	}
}

func TestIssueStatus_SuggestsOnlyWhatWorks(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "issue", "status", "--json", "all", "--server", "http://h", "--token", "t")
	assert.ErrorContains(t, err, "--filter all과 함께")
	url, _ := answering(t, `{"result":[]}`)
	_, err = runCLI(t, "", "issue", "status", "--filter", "all", "--json", "all", "--server", url, "--token", "t")
	assert.NoError(t, err)
}
