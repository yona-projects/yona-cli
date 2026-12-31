package cmd

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yona-projects/yona-cli/internal/api"
	"github.com/yona-projects/yona-cli/internal/config"
)

// 하위 명령을 가진 모든 묶음은 이름을 잘못 적으면 오류로 끝나고, 이름이 없으면 도움말을 보인다.
func TestCommandGroups_RejectUnknownSubcommand(t *testing.T) {
	isolateConfigDir(t)
	var groups [][]string
	var walk func(c *cobra.Command, path []string)
	walk = func(c *cobra.Command, path []string) {
		if len(path) > 0 && len(c.Commands()) > 0 {
			groups = append(groups, path)
		}
		for _, child := range c.Commands() {
			walk(child, append(append([]string{}, path...), child.Name()))
		}
	}
	root := NewRootCmd()
	root.InitDefaultCompletionCmd()
	walk(root, nil)
	require.Contains(t, groups, []string{"completion"})
	require.Greater(t, len(groups), 15)
	for _, path := range groups {
		_, err := runCLI(t, "", append(append([]string{}, path...), "no-such-command")...)
		assert.ErrorContains(t, err, "no-such-command", path)
		out, err := runCLI(t, "", path...)
		assert.NoError(t, err, path)
		assert.Contains(t, out, "Available Commands", path)
		help, err := runCLI(t, "", append(append([]string{}, path...), "help")...)
		assert.NoError(t, err, path)
		assert.Equal(t, out, help, path)
	}
}

// 바꾸는 명령은 --json이 비었거나 비울 수 없는 옵션이 비었으면 서버에 아무것도 보내지 않는다.
func TestEmptyValues_AreRejectedBeforeAnyRequest(t *testing.T) {
	isolateConfigDir(t)
	server, calls := newTeamServer(t, nil)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"team", "create", "acme/ux", "--json", ""}, "--json"}, {[]string{"team", "edit", "acme/ux", "--description", "x", "--json", " , "}, "--json"},
		{[]string{"org", "create", "acme", "--json", ""}, "--json"}, {[]string{"org", "edit", "acme", "--description", "x", "--json", ""}, "--json"}, {[]string{"pr", "merge", "5", "-R", "a/b", "--json", ""}, "--json"},
		{[]string{"team", "member", "add", "acme/ux", "crew", "--role", ""}, "--role"}, {[]string{"admin", "permission", "add", "crew", "-R", "a/b", "--role", ""}, "--role"},
		{[]string{"pr", "edit", "5", "-R", "a/b", "--add-reviewer", ""}, "--add-reviewer"}, {[]string{"pr", "edit", "5", "-R", "a/b", "--body", "x", "--remove-reviewer", " , "}, "--remove-reviewer"},
		{[]string{"pr", "edit", "5", "-R", "a/b", "--body", "x", "--assignee", ""}, "--assignee"}, {[]string{"pr", "edit", "5", "-R", "a/b", "--body", "x", "--title", ""}, "--title"},
		{[]string{"issue", "edit", "5", "-R", "a/b", "--body", "x", "--label", ""}, "--label"}, {[]string{"issue", "create", "-R", "a/b", "--title", "t", "--assignee", ""}, "--assignee"},
		{[]string{"wiki", "edit", "Home", "-R", "a/b", "--content", "x", "--new-title", ""}, "--new-title"},
		{[]string{"team", "list", "acme", "--token", ""}, "--token"}, {[]string{"team", "list", "acme", "--server", ""}, "--server"}, {[]string{"issue", "list", "-R", ""}, "--repo"},
		{[]string{"admin", "webhook", "create", "-R", "a/b", "--url", "https://ci.example/", "--secret", ""}, "--secret"},
		{[]string{"team", "member", "remove", "acme/ux", " "}, "비어 있습니다"}, {[]string{"team", "list", ""}, "비어 있습니다"},
		{[]string{"pr", "edit", "5", "-R", "a/b", "--add-reviewer", ",bob"}, "--add-reviewer"},
		{[]string{"pr", "edit", "5", "-R", "a/b", "--body", "x", "--add-reviewer", "acme/"}, "<조직>/<팀>"}, {[]string{"pr", "edit", "5", "-R", "a/b", "--body", "x", "--remove-reviewer", "carol,/ux"}, "<조직>/<팀>"},
		{[]string{"tag", "create", "v1", "-R", "a/b", "--message", ""}, "--message"}, {[]string{"team", "view", "acme/ "}, "<조직>/<팀>"}, {[]string{"team", "view", " /ux"}, "<조직>/<팀>"}, {[]string{"team", "project", "add", "acme/ux", "acme/ ", "--permission", "read"}, "프로젝트"},
		{[]string{""}, "비어 있습니다"}, {[]string{"issue", "view", "5", "-R", "/backend/web"}, "owner/project"}, {[]string{"issue", "view", "5", "-R", "acme//web"}, "owner/project"}, {[]string{"team", "view", "/acme/ux"}, "<조직>/<팀>"}, {[]string{"team", "view", "acme//ux"}, "<조직>/<팀>"},
		{[]string{"team", "member", "add", "acme/ux", "a/b"}, "로그인"}, {[]string{"team", "member", "remove", "acme/ux", "a/b"}, "로그인"},
		{[]string{"team", "project", "add", "acme/ux", "acme/", "--permission", "read"}, "프로젝트"}, {[]string{"team", "project", "remove", "acme/ux", ""}, "프로젝트"},
	} {
		_, err := runCLI(t, "", append([]string{"--server", server.URL, "--token", "t"}, c.args...)...)
		assert.ErrorContains(t, err, c.want, c.args)
	}
	assert.Empty(t, *calls)
}

// 본문은 비울 수 있다. 목록의 거르기는 빈 값이면 거르지 않는다.
func TestEmptyBody_ClearsAndEmptyFilterIsIgnored(t *testing.T) {
	isolateConfigDir(t)
	server, calls := newTeamServer(t, map[string]string{
		"PATCH /owners/a/projects/b/pullrequests/5": `{"number":5}`, "PATCH /owners/a/projects/b/issues/5": `{"result":{"number":5}}`, "GET /owners/a/projects/b/issues": `{"result":[],"items":[]}`,
		"GET /owners/a/projects/b/pullrequests": `{"result":[],"items":[]}`, "GET /user/issues": `{"result":[],"items":[]}`, "GET /search/pullrequests": `{"result":[],"items":[]}`, "POST /owners/a/projects/b/labels": `[{"status":201,"label":","}]`,
		"GET /owners/a/projects/b/wiki/pages": `{"result":[],"pages":[]}`,
	})
	for _, args := range [][]string{
		{"pr", "edit", "5", "-R", "a/b", "--body", ""}, {"issue", "edit", "5", "-R", "a/b", "--body", ""}, {"issue", "list", "-R", "a/b", "--author", "", "--label", ""}, {"pr", "list", "-R", "a/b", "--label", " ", "--state", ""},
		{"issue", "status", "--state", "", "--filter", ""}, {"search", "prs", "x", "--state", ""}, {"wiki", "list", "-R", "a/b", "--query", ""},
		{"label", "create", "-R", "a/b", "--name", ",", "--color", "#fff", "--category", "기호"},
	} {
		_, err := runCLI(t, "", append(args, "--server", server.URL, "--token", "t")...)
		assert.NoError(t, err, args)
	}
	require.Greater(t, len(*calls), 8)
	assert.JSONEq(t, `{"body":""}`, (*calls)[0].Body)
	assert.JSONEq(t, `{"body":""}`, (*calls)[1].Body)
}

func TestLists_KeepOneLinePerRow(t *testing.T) {
	isolateConfigDir(t)
	server, _ := newTeamServer(t, map[string]string{
		"GET /orgs/acme/teams":            `{"result":[{"name":"ux","path":"acme/ux","description":"UI\r\nand\tUX","memberCount":1,"projectCount":0}]}`,
		"GET /owners/a/projects/b/issues": `{"items":[{"number":1,"state":"open","title":"첫\n#99\topen"}]}`, "GET /owners/a/projects/b/pullrequests": `{"items":[{"number":2,"state":"open","title":"둘\n#99"}]}`,
		"GET /orgs/esc/teams":     `{"result":[{"name":"esc","path":"acme/esc","description":"\u001b[1A\u001b[2K가짜 UI\rUX \u202e뒤집기\u2066\u200b 👨\u200d👩"}]}`,
		"GET /user/organizations": `{"result":[{"name":"acme","role":"admin","description":"첫 줄\n둘째 줄"}]}`,
	})
	for _, c := range []struct {
		args []string
		want string
	}{{[]string{"team", "list", "acme"}, "acme/ux\t구성원 1\t프로젝트 0\t-\tUI and UX\n"}, {[]string{"org", "list"}, "acme\tadmin\t첫 줄 둘째 줄\n"},
		{[]string{"team", "list", "esc"}, "acme/esc\t구성원 0\t프로젝트 0\t-\t[1A [2K가짜 UI UX 뒤집기 👨\u200d👩\n"}, {[]string{"issue", "list", "-R", "a/b"}, "#1\topen\t첫 #99 open\n"}, {[]string{"pr", "list", "-R", "a/b"}, "#2\topen\t둘 #99\n"}} {
		out, err := runCLI(t, "", append(c.args, "--server", server.URL, "--token", "t")...)
		require.NoError(t, err)
		assert.Equal(t, c.want, out)
	}
}

// 프로젝트가 빠질 수 있는 범위의 토큰이면 알리고, 값이 없는 항목은 null로 둔다.
func TestTeamView_WarnsAboutTokenScopeAndKeepsNull(t *testing.T) {
	isolateConfigDir(t)
	answers := map[string]string{
		"GET /orgs/acme/teams/ux":          `{"result":{"name":"ux","path":"acme/ux","description":null,"organization":"acme","memberCount":0,"projectCount":1,"allProjectsPermission":null,"notificationsEnabled":true,"createdAt":null}}`,
		"GET /orgs/acme/teams/ux/members":  `{"result":[]}`,
		"GET /orgs/acme/teams/ux/projects": `{"result":[{"owner":"acme","name":"web","permission":"read"}]}`,
	}
	server, _ := newTeamServer(t, answers)
	// 서버는 토큰으로 볼 수 없는 프로젝트를 수에도 넣지 않으므로 토큰의 범위로 알린다. 범위가 없는 토큰은 제한이 없다
	for scopes, warns := range map[string]bool{`["read:org"]`: true, `["read:org","public_repo"]`: true, `["read:org","repo"]`: false, `["read:org","read:repo"]`: false, `[]`: false} {
		answers["GET /user"] = `{"loginId":"jiho","scopes":` + scopes + `}`
		out, warned, err := runCLISplit(t, "team", "view", "acme/ux", "--server", server.URL, "--token", "t", "--json", "path,description,createdAt,members,projects")
		require.NoError(t, err)
		assert.Equal(t, warns, strings.Contains(warned, "read:repo"), scopes)
		assert.Equal(t, scopes == `["read:org","public_repo"]`, strings.Contains(warned, "공개가 아닌"), scopes)
		assert.Equal(t, scopes == `["read:org"]`, strings.Contains(warned, "public_repo"), "공개 프로젝트도 나오지 않는다: "+scopes)
		assert.JSONEq(t, `{"path":"acme/ux","description":null,"createdAt":null,"members":[],"projects":[{"owner":"acme","name":"web","permission":"read"}]}`, out)
	}
}

// 인자를 받지 않는 명령은 남는 인자를 거절한다. 무시하면 엉뚱한 서버나 프로젝트를 다룬다.
func TestLeafCommands_RejectExtraArguments(t *testing.T) {
	isolateConfigDir(t)
	server, calls := newTeamServer(t, nil)
	for _, args := range [][]string{{"auth", "logout"}, {"auth", "token"}, {"auth", "setup-git"}, {"issue", "list"}, {"pr", "list"}, {"org", "list"}, {"status"}, {"issue", "create", "-R", "a/b", "--title", "t"}, {"admin", "backup", "export"}} {
		_, err := runCLI(t, "", append(append(args, "extra"), "--server", server.URL, "--token", "t")...)
		assert.ErrorContains(t, err, "인자를 받지 않습니다", args)
		assert.ErrorContains(t, err, "extra", args)
	}
	assert.Empty(t, *calls)
}

func TestTeamProject_NeutralMessageAndMemberNameNull(t *testing.T) {
	isolateConfigDir(t)
	server, _ := newTeamServer(t, map[string]string{
		"GET /orgs/acme/teams/ux": `{"result":{"name":"ux","path":"acme/ux"}}`, "GET /orgs/acme/teams/ux/members": `{"result":[{"loginId":"crew","name":null,"role":"member"}]}`, "GET /orgs/acme/teams/ux/projects": `{"result":[]}`,
	})
	_, err := runCLI(t, "", "team", "project", "remove", "acme/ux", "other/web", "--server", server.URL, "--token", "t")
	assert.ErrorContains(t, err, "acme")
	assert.NotContains(t, err.Error(), "추가")
	out, err := runCLI(t, "", "team", "view", "acme/ux", "--json", "members", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.JSONEq(t, `{"members":[{"loginId":"crew","name":null,"role":"member"}]}`, out)
}

// README의 명령 표에 있는 명령과 옵션은 실제로 있고, 실제 명령은 모두 README에 있다.
func TestReadme_MatchesCommands(t *testing.T) {
	data, err := os.ReadFile("../README.md")
	require.NoError(t, err)
	root := NewRootCmd()
	documented := map[*cobra.Command]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "| `yona ") {
			continue
		}
		assert.NotContains(t, line, "미구현")
		assert.Len(t, regexp.MustCompile(`[^\\]\|`).FindAllString(line, -1), 2, "칸이 둘이다: %s", line)
		usage := strings.SplitN(line, "`", 3)[1]
		cmd, _, err := root.Find(strings.Fields(usage)[1:])
		require.NoError(t, err, usage)
		documented[cmd] = true
		for _, flag := range regexp.MustCompile(`--([a-z][a-z-]*)`).FindAllStringSubmatch(usage, -1) {
			assert.NotNil(t, cmd.Flag(flag[1]), "%s: --%s", cmd.CommandPath(), flag[1])
		}
		cmd.LocalNonPersistentFlags().VisitAll(func(f *pflag.Flag) {
			short := f.Shorthand != "" && strings.Contains(usage, "-"+f.Shorthand)
			assert.True(t, short || f.Name == "help" || strings.Contains(usage, "--"+f.Name), "README에 없는 옵션 %s --%s", cmd.CommandPath(), f.Name)
		})
	}
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if len(c.Commands()) == 0 && !c.Hidden && c.Parent().Name() != "completion" {
			assert.True(t, documented[c], "README에 없는 명령 %s", c.CommandPath())
		}
		for _, child := range c.Commands() {
			walk(child)
		}
	}
	walk(root)
}

// 자동 완성은 끝에 빈 인자를 넘긴다. 빈 인자 확인에 걸리면 완성이 되지 않는다.
func TestCompletion_AcceptsBlankLastArgument(t *testing.T) {
	isolateConfigDir(t)
	for _, args := range [][]string{{"__complete", ""}, {"__complete", "team", ""}, {"__completeNoDesc", "team", "member", ""}, {"__complete", "help", "te"}, {"__complete", "help", "team", "cr"}} {
		out, err := runCLI(t, "", args...)
		require.NoError(t, err, args)
		want := map[string]string{"": "issue", "team": "member", "team member": "remove", "help": "team", "help team": "create"}[strings.Join(args[1:len(args)-1], " ")]
		assert.Contains(t, out, want, args)
		assert.Contains(t, out, ":4", "파일 이름을 권하지 않는다: %v", args)
	}
}

func TestConfigSet_EmptyValueRestoresDefault(t *testing.T) {
	isolateConfigDir(t)
	for _, value := range []string{"chromium", "", "firefox", " "} {
		_, err := runCLI(t, "", "config", "set", "browser", value)
		require.NoError(t, err)
		out, err := runCLI(t, "", "config", "get", "browser")
		require.NoError(t, err)
		assert.Equal(t, strings.TrimSpace(value)+"\n", out)
	}
	_, err := runCLI(t, "", "config", "set", "", "x")
	assert.Error(t, err)
}

// 서버가 다른 주소로 넘기면 바꾸는 요청은 GET이 되어 아무것도 바꾸지 않은 채 성공한다. 바꾸는 요청은 넘기지 않는다.
func TestRedirects_AreFollowedOnlyForReads(t *testing.T) {
	isolateConfigDir(t)
	target, calls := newTeamServer(t, map[string]string{"GET " + designPath: `{"result":` + designJSON + `}`, "GET /orgs/acme/teams": `{"result":[]}`})
	mux := http.NewServeMux()
	mux.Handle("/new/", http.StripPrefix("/new", target.Config.Handler))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/new"+r.URL.EscapedPath(), http.StatusMovedPermanently)
	})
	front := httptest.NewServer(mux)
	t.Cleanup(front.Close)
	for _, args := range [][]string{{"team", "delete", "acme/디자인", "--yes"}, {"team", "edit", "acme/디자인", "--name", "ux"}, {"team", "member", "remove", "acme/디자인", "crew"}, {"team", "create", "acme/ux"}} {
		_, err := runCLI(t, "", append(args, "--server", front.URL, "--token", "t")...)
		assert.ErrorContains(t, err, "따라가지 않았습니다", args)
	}
	assert.Empty(t, *calls)
	_, err := runCLI(t, "", "team", "list", "acme", "--server", front.URL, "--token", "t")
	assert.NoError(t, err)
}

// redirectTo는 모든 요청을 target의 같은 경로로 넘기는 서버다.
func redirectTo(t *testing.T, target string, status int) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target+r.URL.EscapedPath(), status)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestLogin_RejectsScopesWithoutAnyScope(t *testing.T) {
	isolateConfigDir(t)
	server := newFakeYona(t)
	defer server.Close()
	_, err := runCLI(t, "", "auth", "login", "--server", server.URL, "--scopes", " , ")
	assert.ErrorContains(t, err, "--scopes")
	assert.Empty(t, server.DeviceForms)
}

// 비어 있는 YONA_TOKEN과 YONA_HOST는 비밀 값이 빠진 CI이다. 저장된 전권 토큰이나 서버로 넘어가지 않는다.
func TestEmptyEnvironment_IsRejected(t *testing.T) {
	isolateConfigDir(t)
	server, calls := newTeamServer(t, map[string]string{"GET /orgs/acme/teams": `{"result":[]}`})
	cfg, err := config.Load()
	require.NoError(t, err)
	cfg.SetHostUser(server.URL, "full", "jiho")
	require.NoError(t, config.Save(cfg))
	_, err = runCLI(t, "", "team", "list", "acme")
	require.NoError(t, err)
	for _, name := range []string{config.TokenEnvVar, config.ServerEnvVar} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, " ")
			_, err := runCLI(t, "", "team", "list", "acme")
			assert.ErrorContains(t, err, name)
			_, err = runCLI(t, "", "team", "list", "acme", "--server", server.URL, "--token", "t")
			assert.NoError(t, err, "옵션으로 주면 환경 변수를 보지 않는다")
		})
	}
	assert.Len(t, *calls, 3)
}

func TestPREdit_ResolvesLabelsBeforeChangingAnything(t *testing.T) {
	isolateConfigDir(t)
	server, calls := newTeamServer(t, map[string]string{"GET /owners/a/projects/b/labels": `{"labels":[{"id":1,"labelName":"bug"}]}`, "PATCH /owners/a/projects/b/pullrequests/5": `{"number":5}`})
	_, err := runCLI(t, "", "pr", "edit", "5", "-R", "a/b", "--title", "new", "--add-label", "typo", "--server", server.URL, "--token", "t")
	assert.ErrorContains(t, err, "typo")
	for _, call := range *calls {
		assert.True(t, strings.HasPrefix(call.Request, "GET "), call.Request)
	}
}

func TestStatus_NamesTheProjectOfEachIssue(t *testing.T) {
	isolateConfigDir(t)
	api, _ := newTeamServer(t, map[string]string{"GET /user/status": `{"assignedIssues":{"items":[{"number":3,"title":"고칠 것","url":"/yona/acme/%EC%9B%B9/issue/3"},{"number":4,"title":"주소 없음"},{"number":5,"title":"하위 조직","url":"/yona/acme/backend/web/issue/5"}]}}`})
	server := httptest.NewServer(http.StripPrefix("/yona", api.Config.Handler)) // 하위 경로에 설치한 서버
	t.Cleanup(server.Close)
	out, err := runCLI(t, "", "status", "--server", server.URL+"/yona", "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, out, "acme/웹#3\t고칠 것")
	assert.Contains(t, out, "acme/backend/web#5\t하위 조직")
	assert.Contains(t, out, "#4\t주소 없음")
}

// 공백뿐인 거르는 조건은 거르지 않는 것이고, 잘못 적은 하위 명령은 옵션이 뒤따라도 명령이 틀렸다고 알린다.
func TestBlankFilterAndMistypedCommandWithFlag(t *testing.T) {
	isolateConfigDir(t)
	var query string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	t.Cleanup(server.Close)
	_, err := runCLI(t, "", "issue", "list", "-R", "a/b", "--author", " ", "--state", "  ", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Empty(t, query)
	_, err = runCLI(t, "", "team", "delte", "acme/ux", "--yes")
	assert.ErrorContains(t, err, "delte")
	for args, want := range map[string]string{"issue --repo a/b": "--repo", "pr --state open": "--state", "--verison": "--verison", "team --yes delete acme/ux": "--yes", "team member --role member": "--role"} {
		_, err := runCLI(t, "", strings.Fields(args)...)
		assert.ErrorContains(t, err, want, args)
	}
}

// 사람이 읽는 화면의 글에 든 제어 문자는 단말기를 움직이지 않게 지운다. 줄바꿈은 남긴다.
func TestViews_DropControlCharacters(t *testing.T) {
	original := isTerminal
	t.Cleanup(func() { isTerminal = original })
	isTerminal = func(any) bool { return true }
	isolateConfigDir(t)
	server, _ := newTeamServer(t, map[string]string{
		"GET /owners/a/projects/b/issues/1":       `{"result":{"number":1,"title":"제목\u001b[2K","state":"open","body":"첫 줄\n\u001b[1A둘째 줄","author":{"loginId":"x"}},"number":1,"title":"제목\u001b[2K","state":"open","body":"첫 줄\n\u001b[1A둘째 줄","author":{"loginId":"x"}}`,
		"GET /owners/a/projects/b/pullrequests/1": `{"number":1,"title":"제목\u001b[2K","state":"open","body":"\u001b[1A본문"}`,
		"GET /orgs/acme/teams/ux":                 `{"result":{"name":"ux","path":"acme/ux","description":"설명\u001b[2K"}}`, "GET /orgs/acme/teams/ux/members": `{"result":[]}`, "GET /orgs/acme/teams/ux/projects": `{"result":[]}`,
	})
	for _, args := range [][]string{{"issue", "view", "1", "-R", "a/b"}, {"pr", "view", "1", "-R", "a/b"}, {"team", "view", "acme/ux"}} {
		out, err := runCLI(t, "", append(args, "--server", server.URL, "--token", "t")...)
		require.NoError(t, err, args)
		assert.NotContains(t, out, "\u001b", args)
		assert.Contains(t, out, "[2K", args)
	}
}

// 서버 주소 끝의 슬래시는 저장할 때처럼 떼고 찾는다. 로그인도 다른 명령과 같은 규칙으로 환경 변수를 읽는다.
func TestServerAddress_TrailingSlashAndEnvironment(t *testing.T) {
	isolateConfigDir(t)
	server := newFakeYona(t)
	defer server.Close()
	_, err := runCLI(t, "", "auth", "login", "--server", server.URL+"/", "--token", server.ValidToken)
	require.NoError(t, err)
	out, err := runCLI(t, "", "auth", "token", "--server", " "+server.URL+"/ ")
	require.NoError(t, err)
	assert.Equal(t, server.ValidToken, strings.TrimSpace(out))
	for _, args := range [][]string{{"server", "use", server.URL + "/"}, {"auth", "setup-git", "--server", server.URL + "/ "}} {
		_, err = runCLI(t, "", args...)
		assert.NoError(t, err, args)
	}
	t.Setenv(config.ServerEnvVar, " "+server.URL+"/ ")
	_, err = runCLI(t, "", "auth", "login", "--token", server.ValidToken)
	assert.NoError(t, err)
	_, err = runCLI(t, "", "auth", "logout")
	assert.NoError(t, err)
	for _, args := range [][]string{{"org", "list", "--server", "/"}, {"auth", "login", "--token", "x", "--server", " // "}} {
		_, err = runCLI(t, "", args...)
		assert.ErrorContains(t, err, "주소가 비어", args)
	}
	t.Setenv(config.ServerEnvVar, " ")
	_, err = runCLI(t, "", "auth", "login", "--token", server.ValidToken)
	assert.ErrorContains(t, err, config.ServerEnvVar)
}

func TestIssueStatus_RejectsUnknownStateAndKeepsEmptyList(t *testing.T) {
	isolateConfigDir(t)
	server, calls := newTeamServer(t, map[string]string{"GET /user/issues": `{"result":[{"number":1,"title":"열림","state":"OPEN"},{"number":2,"title":"닫힘","state":"CLOSED"}]}`})
	run := func(args ...string) (string, error) {
		return runCLI(t, "", append(append([]string{"issue", "status", "--filter", "assigned"}, args...), "--server", server.URL, "--token", "t")...)
	}
	_, err := run("--state", "opne")
	assert.ErrorContains(t, err, "open, closed, all")
	assert.Empty(t, *calls)
	out, err := run("--state", "CLOSED", "--json", "assigned")
	require.NoError(t, err)
	assert.Contains(t, out, "닫힘")
	assert.NotContains(t, out, "열림")
	empty, _ := newTeamServer(t, map[string]string{"GET /user/issues": `{"result":[{"number":1,"title":"열림","state":"OPEN"}]}`})
	out, err = runCLI(t, "", "issue", "status", "--filter", "assigned", "--state", "closed", "--json", "assigned", "--server", empty.URL, "--token", "t")
	require.NoError(t, err)
	assert.JSONEq(t, `{"assigned":[]}`, out)
}

// 여러 요청으로 나누어 고치므로 일부가 거절되면 이미 바꾼 것을 알리고 남은 리뷰어도 마저 처리한다.
func TestPREdit_ReportsWhatWasAlreadyChanged(t *testing.T) {
	isolateConfigDir(t)
	base := "/owners/a/projects/b/pullrequests/5"
	server, calls := newTeamServer(t, map[string]string{"PATCH " + base: `{"number":5}`, "DELETE " + base + "/requestedreviewers/dan": `{"number":5}`})
	_, err := runCLI(t, "", "pr", "edit", "5", "-R", "a/b", "--title", "new", "--add-reviewer", "acme/nosuch,carol", "--remove-reviewer", "dan", "--server", server.URL, "--token", "t")
	for _, want := range []string{"제목", "dan", "acme/nosuch", "carol"} {
		assert.ErrorContains(t, err, want)
	}
	assert.Len(t, *calls, 4)
	_, err = runCLI(t, "", "pr", "edit", "5", "-R", "a/b", "--title", "new", "--assignee", "nobody", "--server", server.URL, "--token", "t")
	assert.ErrorContains(t, err, "제목")
}

// 서버의 글을 그대로 보이는 명령은 단말기일 때만 제어 문자를 지운다. 파일로 보낸 것은 원문 그대로이다.
func TestRawContent_IsCleanedOnlyOnTerminal(t *testing.T) {
	isolateConfigDir(t)
	server, _ := newTeamServer(t, map[string]string{
		"GET /owners/a/projects/b/wiki/pages/Home": `{"page":{"name":"Home","title":"Home","content":"글\u001b[2K\u202e"}}`, "GET /owners/a/projects/b/wiki/files/a.txt": "파일\x1b[2K\u202e", "GET /admin/export": `["답` + "\u202e" + `"]`, "GET /raw": "답\x1b[2K\u202e",
		"GET /owners/a/projects/b/pullrequests/5/files": `{"files":[{"path":"a\u200b\n","status":"modified","patch":"+줄\u001b[2K\u202e"}]}`,
	})
	original := isTerminal
	t.Cleanup(func() { isTerminal = original })
	for _, terminal := range []bool{true, false} {
		isTerminal = func(any) bool { return terminal }
		for _, args := range [][]string{{"wiki", "view", "Home"}, {"pr", "diff", "5"}, {"wiki", "file", "a.txt"}, {"api", "/-_-api/v1/raw"}} {
			if args[0] != "api" {
				args = append(args, "-R", "a/b")
			}
			out, err := runCLI(t, "", append(args, "--server", server.URL, "--token", "t")...)
			require.NoError(t, err, args)
			assert.Contains(t, out, "[2K", args)
			assert.Equal(t, !terminal, strings.Contains(out, "\u001b"), args)
			assert.Equal(t, terminal, strings.Contains(out, "<U+001B>[2K") && strings.Contains(out, "<U+202E>"), "숨기지 않고 보인다: %v", args)
			if args[0] == "pr" {
				assert.Contains(t, out, "a<U+200B><U+000A>", "파일 이름의 숨은 문자는 파일로 보낼 때도 드러낸다")
			}
		}
		out, err := runCLI(t, "", "admin", "backup", "export", "--server", server.URL, "--token", "t")
		require.NoError(t, err)
		assert.Equal(t, !terminal, strings.Contains(out, "\u202e"))
	}
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"bad \u001b[2K name"}`))
	}))
	t.Cleanup(broken.Close)
	_, err := runCLI(t, "", "team", "list", "acme", "--server", broken.URL, "--token", "t")
	assert.ErrorContains(t, err, "bad [2K name")
}

// 307과 308은 메서드와 본문을 그대로 두므로 같은 서버 안에서는 따라간다. 다른 서버로는 토큰이 필요한 변경을 보내지 않는다.
func TestRedirects_KeepMethodOn308(t *testing.T) {
	isolateConfigDir(t)
	target, calls := newTeamServer(t, map[string]string{"POST /orgs/acme/teams": `{"result":` + designJSON + `}`, "GET /orgs/acme/teams": `{"result":[]}`})
	mux := http.NewServeMux()
	mux.Handle("/new/", http.StripPrefix("/new", target.Config.Handler))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/new"+r.URL.EscapedPath(), http.StatusPermanentRedirect)
	})
	moved := httptest.NewServer(mux)
	t.Cleanup(moved.Close)
	_, err := runCLI(t, "", "team", "create", "acme/디자인", "--server", moved.URL, "--token", "t")
	require.NoError(t, err)
	assert.Equal(t, []teamCall{{"POST /orgs/acme/teams", `{"name":"디자인"}`}}, *calls)

	// 같은 호스트의 다른 포트는 다른 서비스이고, http.Client는 거기에도 토큰을 보낸다
	for _, args := range [][]string{{"team", "create", "acme/디자인"}, {"team", "list", "acme"}} {
		_, err = runCLI(t, "", append(args, "--server", redirectTo(t, target.URL, http.StatusPermanentRedirect).URL, "--token", "t")...)
		assert.ErrorContains(t, err, "따라가지 않았습니다", args)
	}
	_, err = runCLI(t, "", "team", "create", "acme/디자인", "--server", redirectTo(t, strings.Replace(target.URL, "127.0.0.1", "localhost", 1), http.StatusPermanentRedirect).URL, "--token", "t")
	assert.ErrorContains(t, err, "따라가지 않았습니다")
	assert.Len(t, *calls, 1)
}

// 넘겨지는 주소를 저장하면 읽기만 되고 변경은 모두 실패하므로 로그인할 때 알린다.
func TestLogin_RejectsRedirectedAddress(t *testing.T) {
	isolateConfigDir(t)
	server := newFakeYona(t)
	defer server.Close()
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, server.URL+r.URL.Path, http.StatusMovedPermanently)
	}))
	t.Cleanup(front.Close)
	_, err := runCLI(t, "", "auth", "login", "--server", front.URL, "--token", server.ValidToken)
	assert.ErrorContains(t, err, server.URL)
	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Empty(t, cfg.Hosts)
}

// 서버가 오래 일하는 요청은 끝날 때까지 기다린다. 도중에 끊으면 서버는 계속 하는데 실패로 보인다.
func TestLongOperations_WaitForServer(t *testing.T) {
	isolateConfigDir(t)
	original := api.Timeout
	api.Timeout = 50 * time.Millisecond
	t.Cleanup(func() { api.Timeout = original })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(150 * time.Millisecond)
		if strings.HasSuffix(r.URL.Path, "/projects/b") && r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = w.Write([]byte(`{"imported":["A"],"failed":[],"number":5,"result":{},"file":{},"merged":true,"state":"merged"}`))
	}))
	t.Cleanup(server.Close)
	file := filepath.Join(t.TempDir(), "backup.json")
	require.NoError(t, os.WriteFile(file, []byte("{}"), 0o600))
	for _, args := range [][]string{
		{"admin", "backup", "export"}, {"admin", "backup", "import", file}, {"pr", "merge", "5", "-R", "a/b"}, {"project", "fork", "a/b"},
		{"org", "edit", "acme", "--name", "x"}, {"project", "edit", "a/b", "--name", "x"}, {"project", "delete", "a/b", "--yes"}, {"wiki", "attach", file, "-R", "a/b"}, {"wiki", "file", "a.txt", "-R", "a/b"}, {"api", "/x"},
		{"pr", "create", "-R", "a/b", "--title", "t", "--from", "a/b", "--from-branch", "x", "--to-branch", "y"}, {"issue", "transfer", "5", "-R", "a/b", "--to", "c/d"},
	} {
		_, err := runCLI(t, "", append(args, "--server", server.URL, "--token", "t")...)
		assert.NoError(t, err, args)
	}
	_, err := runCLI(t, "", "org", "list", "--server", server.URL, "--token", "t")
	assert.Error(t, err, "평범한 요청은 기다리는 시간이 있다")
}

func TestNamesFromOthers_AreCleaned(t *testing.T) {
	isolateConfigDir(t)
	server, calls := newTeamServer(t, map[string]string{
		"GET /owners/a/projects/b/pullrequests/1": `{"number":1,"title":"t","state":"open","fromBranch":"x\u009b\u202ey","toBranch":"master"}`,
		"GET /owners/a/projects/b/tags":           `{"tags":[{"name":"v\u202e1"}],"result":[{"name":"v\u202e1"}]}`,
		"GET /owners/a/projects/b/hooks":          `{"hooks":[{"id":1,"payloadUrl":"https://x/\u202e"}],"result":[{"id":1,"payloadUrl":"https://x/\u202e"}]}`,
		"GET /orgs/acme/teams":                    `{"result":[{"path":"acme/x","description":"\u202e\u009b\u007f"}]}`,
	})
	for _, args := range [][]string{{"pr", "view", "1", "-R", "a/b"}, {"tag", "list", "-R", "a/b"}, {"admin", "webhook", "list", "-R", "a/b"}, {"team", "list", "acme", "--json", "description"}} {
		out, err := runCLI(t, "", append(args, "--server", server.URL, "--token", "t\r\n")...)
		require.NoError(t, err, args)
		assert.NotContains(t, out, "\u202e", args)
		assert.NotContains(t, out, "\u009b", args)
		assert.NotContains(t, out, "\x7f", args)
		if args[0] == "team" {
			assert.JSONEq(t, `[{"description":"\u202e\u009b\u007f"}]`, out, "JSON의 값은 그대로이다")
		}
	}
	assert.Len(t, *calls, 4)
}

// 서브 조직의 프로젝트는 마지막 `/`에서 나눈다.
func TestRepoOption_SplitsAtLastSlash(t *testing.T) {
	isolateConfigDir(t)
	server, calls := newTeamServer(t, map[string]string{"GET /owners/acme%2Fbackend/projects/web/issues/5": `{"result":{"number":5}}`})
	_, err := runCLI(t, "", "issue", "view", "5", "-R", "acme/backend/web", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Len(t, *calls, 1)
}

// 점뿐인 조각은 앞단의 프록시가 정리하면 다른 자원을 가리킨다(`members/..`은 팀 자체이다).
func TestDotSegments_AreRejected(t *testing.T) {
	isolateConfigDir(t)
	server, calls := newTeamServer(t, nil)
	for _, args := range [][]string{
		{"team", "member", "remove", "acme/ux", ".."}, {"team", "member", "add", "acme/ux", "."}, {"team", "delete", "acme/..", "--yes"}, {"team", "project", "remove", "acme/ux", ".."},
		{"pr", "edit", "5", "-R", "a/b", "--remove-reviewer", ".."}, {"project", "delete", "a/..", "--yes"}, {"api", "-X", "DELETE", "/-_-api/v1/orgs/acme/teams/ux/%2E%2e"},
		{"api", "-X", "DELETE", "/-_-api/v1/orgs/acme/teams/ux/members/..%2F"}, {"team", "delete", "acme/../other/ux", "--yes"}, {"team", "member", "remove", "acme/ux", `..\x`},
	} {
		_, err := runCLI(t, "", append(args, "--server", server.URL, "--token", "t")...)
		assert.ErrorContains(t, err, "점", args)
	}
	assert.Empty(t, *calls)
}

func TestHelp_ShowsSubcommandAndRejectsUnknownNames(t *testing.T) {
	isolateConfigDir(t)
	want, err := runCLI(t, "", "team", "create", "--help")
	require.NoError(t, err)
	for _, args := range [][]string{{"team", "help", "create"}, {"help", "team", "create"}, {"team", "--help", "create"}, {"team", "-h", "create"}, {"--help", "team", "create"}} {
		out, err := runCLI(t, "", args...)
		require.NoError(t, err, args)
		assert.Equal(t, want, out, args)
	}
	for _, args := range [][]string{{"team", "help", "delte"}, {"team", "delte", "--help"}, {"help", "team", "delte"}, {"help", "delte"}, {"delte", "--help"}} {
		_, err := runCLI(t, "", args...)
		assert.ErrorContains(t, err, "delte", args)
	}
	_, err = runCLI(t, "", "team", "help", "delete", "--yes")
	assert.ErrorContains(t, err, "--yes")
	short, err := runCLI(t, "", "help")
	require.NoError(t, err)
	long, err := runCLI(t, "", "--help")
	require.NoError(t, err)
	assert.Equal(t, long, short)
	assert.Contains(t, short, "--version")
	_, err = runCLI(t, "", "team", "create", "acme/ux", "--help")
	assert.NoError(t, err)
}

// 틀린 주소의 서버가 준 코드와 주소를 그대로 믿지 않는다.
func TestLogin_CleansCodeAndChecksAddress(t *testing.T) {
	isolateConfigDir(t)
	opened := ""
	openBrowser = func(address string) error { opened = address; return nil }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/device/code") {
			_, _ = w.Write([]byte(`{"device_code":"d","user_code":"AB\u001b[2K","verification_uri":"file:///etc/passwd","verification_uri_complete":"file:///etc/passwd","expires_in":10,"interval":1}`))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"access_denied"}`))
	}))
	t.Cleanup(server.Close)
	out, err := runCLI(t, "", "auth", "login", "--server", server.URL)
	assert.Error(t, err)
	assert.NotContains(t, out, "\u001b")
	assert.Empty(t, opened)
}

// onLoopback은 시험 동안 모든 호스트 이름을 이 컴퓨터로 보낸다. 이름을 어떻게 푸는지는 컴퓨터마다 다르다.
func onLoopback(t *testing.T) {
	t.Helper()
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		_, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		return (&net.Dialer{}).DialContext(ctx, network, "127.0.0.1:"+port)
	}}
}

// 읽는 요청도 다른 호스트로는 따라가지 않는다. http.Client는 하위 도메인에는 토큰을, 모든 호스트에 다른 헤더를 보내고,
// 통합 로그인 화면이 200으로 답하면 그것을 백업 파일로 저장한다. 같은 호스트인지는 대소문자, 끝의 점, 국제화 이름의 표기를 가리지 않고 본다.
func TestRedirects_StopAtOtherHosts(t *testing.T) {
	isolateConfigDir(t)
	onLoopback(t)
	var got http.Header
	var target string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/new/") {
			http.Redirect(w, r, target+"/new"+r.URL.EscapedPath(), http.StatusPermanentRedirect)
			return
		}
		got = r.Header
		_, _ = w.Write([]byte(`{"result":` + designJSON + `}`))
	}))
	t.Cleanup(server.Close)
	port := server.URL[strings.LastIndex(server.URL, ":"):]
	secret := []string{"--token", "SECRET", "-H", "Yona-Token: SECRET", "-H", "Cookie: a=SECRET"}
	for _, host := range []string{"files.y.example", "other.example"} {
		target = "http://" + host + port
		for _, args := range [][]string{{"api", "/x"}, {"admin", "backup", "export", "-o", filepath.Join(t.TempDir(), "b.json")}} {
			if args[0] == "api" {
				args = append(args, secret[2:]...)
			}
			_, err := runCLI(t, "", append(args, "--server", "http://y.example"+port, "--token", "SECRET")...)
			assert.ErrorContains(t, err, host, args)
			assert.Nil(t, got, args)
		}
	}
	for from, to := range map[string]string{"Y.example": "y.example", "y.example.": "y.example", "한글.example": "xn--bj0bj06e.example"} {
		target = "http://" + to + port
		_, err := runCLI(t, "", append([]string{"api", "-X", "POST", "/x", "--server", "http://" + from + port}, secret...)...)
		require.NoError(t, err, from)
		assert.Equal(t, []string{"token SECRET", "SECRET"}, []string{got.Get("Authorization"), got.Get("Yona-Token")}, from)
	}
	target = "http://evil\u202emoc.example" + port
	_, err := runCLI(t, "", "team", "create", "acme/ux", "--server", "http://y.example"+port, "--token", "t")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "\u202e")
}

// Location이 없는 3xx는 http.Client가 넘김으로 보지 않고 그대로 돌려준다. 성공이 아니다.
func TestRedirectWithoutLocation_IsFailure(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusFound) }))
	t.Cleanup(server.Close)
	file := filepath.Join(t.TempDir(), "a.txt")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))
	for _, args := range [][]string{{"team", "delete", "acme/ux", "--yes"}, {"wiki", "file", "a", "-R", "a/b"}, {"wiki", "attach", file, "-R", "a/b"}, {"api", "-X", "POST", "/x"}} {
		_, err := runCLI(t, "", append(args, "--server", server.URL, "--token", "t")...)
		assert.ErrorContains(t, err, "302", args)
	}
}

// 설정 파일을 읽을 수 없으면 토큰을 발급받기 전에 알린다. 승인을 기다리는 동안 잠깐 끊긴 연결은 다시 시도한다.
func TestLogin_ChecksConfigFirstAndSurvivesNetworkError(t *testing.T) {
	isolateConfigDir(t)
	server := newFakeYona(t)
	defer server.Close()
	require.NoError(t, os.WriteFile(filepath.Join(os.Getenv(config.ConfigDirEnvVar), "config.yml"), []byte("a: [b"), 0o600))
	_, err := runCLI(t, "", "auth", "login", "--server", server.URL)
	require.Error(t, err)
	assert.Empty(t, server.DeviceForms)

	isolateConfigDir(t)
	// 토큰을 묻는 동안 연결이 끊기거나 앞단이 502로 답하고, 토큰 주인을 묻는 첫 요청도 실패한다
	polls, users := 0, 0
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/oauth/token"):
			if polls++; polls == 1 {
				drop(w)
				return
			} else if polls == 2 {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			// 승인을 기다리는 동안 다른 창에서 설정을 바꾼다
			cfg, err := config.Load()
			if assert.NoError(t, err) {
				cfg.SetSetting("browser", "firefox")
				assert.NoError(t, config.Save(cfg))
			}
		case strings.HasSuffix(r.URL.Path, "/user"):
			if users++; users == 1 {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
		}
		server.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(front.Close)
	_, err = runCLI(t, "", "auth", "login", "--server", front.URL)
	require.NoError(t, err)
	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Equal(t, "firefox", cfg.Settings["browser"], "기다리는 동안 바꾼 설정이 남는다")
	assert.Equal(t, server.User, cfg.Hosts[front.URL].User)
}

func drop(w http.ResponseWriter) {
	if connection, _, err := w.(http.Hijacker).Hijack(); err == nil {
		_ = connection.Close()
	}
}

// 발급된 토큰은 주인을 확인하지 못해도 저장한다. 서버가 같은 이름의 옛 토큰을 이미 지웠으므로 버리면 로그인이 풀린다.
func TestLogin_KeepsIssuedTokenWhenOwnerIsUnknown(t *testing.T) {
	isolateConfigDir(t)
	server := newFakeYona(t)
	defer server.Close()
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/user") {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		server.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(front.Close)
	out, err := runCLI(t, "", "auth", "login", "--server", front.URL)
	require.NoError(t, err)
	assert.Contains(t, out, "확인하지 못했습니다")
	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Equal(t, server.ValidToken, cfg.Hosts[front.URL].Token)
	_, err = runCLI(t, "", "auth", "login", "--server", front.URL, "--token", "typed")
	assert.Error(t, err, "직접 준 토큰은 확인하지 못하면 저장하지 않는다")
}

// 토큰을 만들지 못한 이유와, 토큰을 받다가 연결이 끊긴 것을 알린다.
func TestLogin_ExplainsWhyTokenWasNotIssued(t *testing.T) {
	isolateConfigDir(t)
	for _, c := range []struct {
		first bool
		body  string
		want  string
	}{{false, `{"error":"access_denied","error_description":"could not issue a token: apiToken.error.limit"}`, "apiToken.error.limit"}, {true, `{"error":"invalid_grant","error_description":"unknown or already used device code"}`, "이미 발급되었을 수"}} {
		dropNext := c.first
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/device/code") {
				_, _ = w.Write([]byte(`{"device_code":"d","user_code":"AB","verification_uri_complete":"http://x/","expires_in":100,"interval":1}`))
				return
			}
			if dropNext {
				dropNext = false
				drop(w)
				return
			}
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(c.body))
		}))
		_, err := runCLI(t, "", "auth", "login", "--server", server.URL)
		assert.ErrorContains(t, err, c.want)
		server.Close()
	}
}

func TestProjectFormatError_DoesNotBlameRepoOption(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "issue", "transfer", "5", "-R", "acme/web", "--to", "backend", "--server", "http://x", "--token", "t")
	assert.ErrorContains(t, err, "owner/project")
	assert.NotContains(t, err.Error(), "--repo")
}

func TestCreatedNames_AreCleaned(t *testing.T) {
	isolateConfigDir(t)
	server, _ := newTeamServer(t, map[string]string{
		"POST /owners/a/projects/b/pullrequests": `{"number":1,"title":"가\u001b[2K\n나"}`, "POST /owners/a/projects/b/issues": `[{"status":201,"location":"/a/b/issue/1"}]`, "POST /owners/a/projects/b/wiki/files": `{"file":{"name":"a","markdown":"![\u001b[2K]()"}}`,
	})
	file := filepath.Join(t.TempDir(), "a.txt")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))
	for _, args := range [][]string{{"pr", "create", "-R", "a/b", "--title", "t", "--from", "a/b", "--from-branch", "x", "--to-branch", "y"}, {"issue", "create", "-R", "a/b", "--title", "가\x1b[2K\n나"}, {"wiki", "attach", file, "-R", "a/b"}} {
		out, err := runCLI(t, "", append(args, "--server", server.URL, "--token", "t")...)
		require.NoError(t, err, args)
		assert.NotContains(t, out, "\x1b", args)
		assert.Equal(t, 1, strings.Count(out, "\n"), args)
	}
}

// 이름은 그것으로 다시 찾을 수 있게 보인다. 이어진 공백은 위키 페이지를 가리고, 숨은 문자는 드러낸다.
func TestNames_AreShownSoTheyIdentify(t *testing.T) {
	isolateConfigDir(t)
	server, _ := newTeamServer(t, map[string]string{
		"GET /owners/a/projects/b/wiki/pages":     `{"result":[{"name":"API---v2","title":"API   v2"}],"pages":[{"name":"API---v2","title":"API   v2"}]}`,
		"GET /owners/a/projects/b/tags":           `{"tags":[{"name":"v\u202e1"}],"result":[{"name":"v\u202e1"}]}`,
		"GET /owners/a/projects/b/labels":         `{"labels":[{"id":1,"labelName":"needs  review","labelColor":"#fff","category":"Work  type","categoryName":"Work  type"}]}`,
		"GET /owners/a/projects/b/pullrequests/1": `{"number":1,"title":"t","state":"open","fromBranch":"x\u200by","toBranch":"master"}`,
	})
	for _, c := range []struct {
		args []string
		want string
	}{{[]string{"wiki", "list"}, "API   v2"}, {[]string{"label", "list"}, "needs  review\t#fff\tWork  type"}, {[]string{"tag", "list"}, "v<U+202E>1"}, {[]string{"pr", "view", "1"}, "x<U+200B>y"}} {
		out, err := runCLI(t, "", append(c.args, "-R", "a/b", "--server", server.URL, "--token", "t")...)
		require.NoError(t, err)
		assert.Contains(t, out, c.want, c.args)
	}
}

// 링크의 주소에 든 공백과 숨은 문자는 %로 적는다. 바꾸거나 지우면 없는 파일을 가리킨다.
func TestWikiAttach_KeepsLinkTarget(t *testing.T) {
	isolateConfigDir(t)
	server, _ := newTeamServer(t, map[string]string{"POST /owners/a/projects/b/wiki/files": `{"file":{"name":"x","path":"x","size":1,"markdown":"![a\u202fb\u202e.png](uploads/a%20\u202fb\u200b\u3000가.png)"}}`})
	file := filepath.Join(t.TempDir(), "x.png")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))
	out, err := runCLI(t, "", "wiki", "attach", file, "-R", "a/b", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Equal(t, "![a b.png](uploads/a%20%E2%80%AFb%E2%80%8B%E3%80%80가.png)\n", out)
}

// 파일이나 다른 명령으로 보내는 본문은 원문 그대로이고, 단말기에서만 다듬는다.
func TestBodies_AreKeptWhenNotTerminal(t *testing.T) {
	isolateConfigDir(t)
	raw := "가\r\n나\u200b\u00ad"
	quoted := `"가\r\n나\u200b\u00ad"`
	server, _ := newTeamServer(t, map[string]string{
		"GET /owners/a/projects/b/issues/5":       `{"result":{"number":5,"title":"t","state":"open","body":` + quoted + `}}`,
		"GET /owners/a/projects/b/pullrequests/5": `{"number":5,"title":"t","state":"open","body":` + quoted + `}`,
		"GET /owners/a/projects/b":                `{"owner":"a","name":"b","overview":` + quoted + `}`,
		"GET /orgs/acme":                          `{"result":{"name":"acme","description":` + quoted + `}}`,
		"GET /owners/acme/projects":               `{"projects":[]}`,
		"GET /orgs/acme/teams/x":                  `{"result":{"path":"acme/x","name":"x","description":` + quoted + `}}`,
		"GET /orgs/acme/teams/x/members":          `{"result":[]}`, "GET /orgs/acme/teams/x/projects": `{"result":[]}`,
	})
	original := isTerminal
	t.Cleanup(func() { isTerminal = original })
	for _, args := range [][]string{{"issue", "view", "5", "-R", "a/b"}, {"pr", "view", "5", "-R", "a/b"}, {"project", "view", "a/b"}, {"org", "view", "acme"}, {"team", "view", "acme/x"}} {
		for _, terminal := range []bool{true, false} {
			isTerminal = func(any) bool { return terminal }
			out, err := runCLI(t, "", append(args, "--server", server.URL, "--token", "t")...)
			require.NoError(t, err, args)
			assert.Equal(t, !terminal, strings.Contains(out, raw), "%v %v %q", args, terminal, out)
		}
	}
}

// 로그인 ID를 채우는 git의 요청이 지금 서버나 그사이 바꾼 설정을 되돌리지 않는다.
func TestGitCredential_DoesNotSwitchServer(t *testing.T) {
	isolateConfigDir(t)
	fake := newFakeYona(t)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg, err := config.Load()
		if assert.NoError(t, err) {
			cfg.SetSetting("browser", "firefox")
			assert.NoError(t, config.Save(cfg))
		}
		fake.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(front.Close)
	cfg := &config.Config{}
	cfg.SetHost(front.URL, fake.ValidToken)
	cfg.SetHostUser("https://b.example.com", "b", "b")
	require.NoError(t, config.Save(cfg))
	_, err := runCLI(t, "protocol=http\nhost="+strings.TrimPrefix(front.URL, "http://")+"\n\n", "auth", "git-credential", "get")
	require.NoError(t, err)
	saved, err := config.Load()
	require.NoError(t, err)
	assert.Equal(t, "https://b.example.com", saved.CurrentHost)
	assert.Equal(t, fake.User, saved.Hosts[front.URL].User)
	assert.Equal(t, "firefox", saved.Settings["browser"])
}

func TestGitCredential_AsksGitForPathAndExplainsAmbiguity(t *testing.T) {
	isolateConfigDir(t)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	cfg := &config.Config{}
	cfg.SetHostUser("https://y.example.com/yona", "one", "u")
	cfg.SetHostUser("https://y.example.com/yona2", "two", "u")
	require.NoError(t, config.Save(cfg))
	_, err := runCLI(t, "", "auth", "setup-git")
	require.NoError(t, err)
	value, _ := exec.Command("git", "config", "--global", "--get", "credential.https://y.example.com/yona.useHttpPath").Output()
	assert.Equal(t, "true", strings.TrimSpace(string(value)))
	out, err := runCLI(t, "protocol=https\nhost=y.example.com\n\n", "auth", "git-credential", "get")
	require.NoError(t, err)
	assert.NotContains(t, out, "password=")
	assert.Contains(t, out, "setup-git")
}

// 저장할 수 없으면 토큰을 받기 전에 알린다. 서버는 새 토큰을 만들며 옛 토큰을 지운다.
func TestLogin_ChecksThatConfigIsWritableFirst(t *testing.T) {
	isolateConfigDir(t)
	if os.Geteuid() == 0 {
		t.Skip("root는 읽기 전용 파일에도 쓴다")
	}
	server := newFakeYona(t)
	path := filepath.Join(os.Getenv(config.ConfigDirEnvVar), "config.yml")
	require.NoError(t, os.WriteFile(path, []byte("current_host: x\n"), 0o400))
	_, err := runCLI(t, "", "auth", "login", "--server", server.URL)
	require.Error(t, err)
	assert.Empty(t, server.DeviceForms)
}

func TestAlias_WorksAfterGlobalOptions(t *testing.T) {
	isolateConfigDir(t)
	server, _ := newTeamServer(t, map[string]string{"GET /orgs/acme/teams": `{"result":[{"name":"ux","path":"acme/ux"}]}`})
	_, err := runCLI(t, "", "alias", "set", "tl", "team list")
	require.NoError(t, err)
	for _, args := range [][]string{{"--server", server.URL, "--token", "t", "tl", "acme"}, {"--server=" + server.URL, "--token=t", "tl", "acme"}, {"tl", "acme", "--server", server.URL, "--token", "t"}} {
		out, err := runCLI(t, "", args...)
		require.NoError(t, err, args)
		assert.Contains(t, out, "acme/ux", args)
	}
}

func TestShellQuote_CoversEveryShellCharacter(t *testing.T) {
	for _, path := range []string{"/opt/yona(1)/yona", "/opt/a&b;c/yona", "/opt/it's/yo na", "/usr/bin/yona", "/opt/$HOME/*?#~/yona"} {
		out, err := exec.Command("sh", "-c", "printf %s "+shellQuote(path)).Output()
		if assert.NoError(t, err, path) {
			assert.Equal(t, path, string(out))
		}
	}
}

func TestProjectCreate_IgnoresCaseOfOwnLoginID(t *testing.T) {
	isolateConfigDir(t)
	server, calls := newTeamServer(t, map[string]string{"GET /user": `{"loginId":"jiho"}`, "POST /user/projects": `{"result":{"owner":"jiho","name":"app","id":1}}`})
	_, err := runCLI(t, "", "project", "create", "Jiho/app", "--server", server.URL, "--token", "t")
	require.NoError(t, err, *calls)
}

func TestAPI_HeaderNameIgnoresCase(t *testing.T) {
	isolateConfigDir(t)
	var got []string
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = append(got, r.Header.Get("Content-Type")) }))
	t.Cleanup(server.Close)
	file := filepath.Join(t.TempDir(), "note.txt")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))
	for range 20 {
		_, err := runCLI(t, "", "api", "-X", "POST", "-H", "content-type: text/plain", "--input", file, "/x", "--server", server.URL, "--token", "t")
		require.NoError(t, err)
	}
	assert.NotContains(t, got, "application/json")
}

// 이름이 같은 라벨이 여러 분류에 있으면 고르지 않고 멈춘다. `분류/이름`으로 정한다.
func TestLabels_StopWhenNameIsAmbiguous(t *testing.T) {
	isolateConfigDir(t)
	server, calls := newTeamServer(t, map[string]string{
		"GET /owners/a/projects/b/labels":     `{"labels":[{"id":1,"labelName":"high","category":"Priority"},{"id":2,"labelName":"high","category":"Severity"},{"id":3,"labelName":"a/b","category":"x"},{"id":4,"labelName":"b","category":"a"},{"id":5,"labelName":"c/d","category":"x"}]}`,
		"PATCH /owners/a/projects/b/issues/5": `{"result":{"number":5}}`,
	})
	edit := func(label string) error {
		_, err := runCLI(t, "", "issue", "edit", "5", "-R", "a/b", "--label", label, "--server", server.URL, "--token", "t")
		return err
	}
	for label, choices := range map[string][]string{"high": {"#1 Priority/high", "#2 Severity/high"}, "a/b": {"#3 x/a/b", "#4 a/b"}} {
		err := edit(label)
		for _, choice := range choices {
			assert.ErrorContains(t, err, choice)
		}
	}
	for label, id := range map[string]string{"Severity/high": "[2]", "c/d": "[5]", "b": "[4]", "#3": "[3]", "#4": "[4]"} {
		require.NoError(t, edit(label), label)
		assert.Contains(t, (*calls)[len(*calls)-1].Body, id, label)
	}
	assert.Error(t, edit("#99"))
}

// 같은 호스트의 로그인 화면으로 넘겨져도 그것을 백업이나 위키 파일로 저장하지 않는다.
func TestDownloads_RejectLoginPage(t *testing.T) {
	isolateConfigDir(t)
	direct := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !direct && r.URL.Path != "/login" {
			http.Redirect(w, r, "/login", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("<html>login</html>"))
	}))
	t.Cleanup(server.Close)
	file := filepath.Join(t.TempDir(), "out")
	for _, args := range [][]string{{"admin", "backup", "export", "-o", file}, {"wiki", "file", "a.png", "-R", "a/b"}, {"api", "/-_-api/v1/admin/export"}} {
		_, err := runCLI(t, "", append(args, "--server", server.URL, "--token", "t")...)
		assert.Error(t, err, args)
		assert.NoFileExists(t, file)
	}
	direct = true
	_, err := runCLI(t, "", "admin", "backup", "export", "-o", file, "--server", server.URL, "--token", "t")
	assert.ErrorContains(t, err, "JSON")
	assert.NoFileExists(t, file)
}

// 로그아웃하면 git 설정도 거둔다. 빈 도우미 줄이 남으면 다른 도우미도 쓰지 못한다. 같은 호스트의 다른 서버가 남아 있으면 둔다.
func TestLogout_RemovesGitHelper(t *testing.T) {
	isolateConfigDir(t)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	cfg := &config.Config{}
	cfg.SetHostUser("https://y.example.com/yona", "one", "u")
	cfg.SetHostUser("https://y.example.com/yona2", "two", "u")
	require.NoError(t, config.Save(cfg))
	_, err := runCLI(t, "", "auth", "setup-git")
	require.NoError(t, err)
	settings := func() string {
		out, _ := exec.Command("git", "config", "--global", "--list").Output()
		return string(out)
	}
	_, err = runCLI(t, "", "auth", "logout", "--server", "https://y.example.com/yona")
	require.NoError(t, err)
	assert.Contains(t, settings(), "git-credential")
	_, err = runCLI(t, "", "auth", "logout", "--server", "https://y.example.com/yona2")
	require.NoError(t, err)
	assert.NotContains(t, settings(), "y.example.com")
	// 사용자가 직접 정한 도우미는 지우지 않는다
	cfg.SetHostUser("https://z.example.com", "z", "u")
	require.NoError(t, config.Save(cfg))
	require.NoError(t, exec.Command("git", "config", "--global", "credential.https://z.example.com.helper", "store").Run())
	_, err = runCLI(t, "", "auth", "logout", "--server", "https://z.example.com")
	require.NoError(t, err)
	assert.Contains(t, settings(), "credential.https://z.example.com.helper=store")
}

func TestTeamList_WarnsAboutTokenScope(t *testing.T) {
	isolateConfigDir(t)
	server, _ := newTeamServer(t, map[string]string{"GET /user": `{"loginId":"jiho","scopes":["read:org"]}`, "GET /orgs/acme/teams": `{"result":[{"name":"ux","path":"acme/ux","projectCount":0}]}`})
	_, warned, err := runCLISplit(t, "team", "list", "acme", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, warned, "read:repo")
}

func TestIsTerminal_IsNotEveryDevice(t *testing.T) {
	file, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	require.NoError(t, err)
	defer file.Close()
	assert.False(t, isTerminal(file))
}

// 파일이나 다른 명령으로 보내는 것은 서버가 준 바이트 그대로이다.
func TestRawOutput_IsByteExact(t *testing.T) {
	isolateConfigDir(t)
	raw := "[1]"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(raw)) }))
	t.Cleanup(server.Close)
	original := isTerminal
	t.Cleanup(func() { isTerminal = original })
	for _, args := range [][]string{{"api", "/x"}, {"admin", "backup", "export"}} {
		for terminal, want := range map[bool]string{false: raw, true: raw + "\n"} {
			isTerminal = func(any) bool { return terminal }
			out, err := runCLI(t, "", append(args, "--server", server.URL, "--token", "t")...)
			require.NoError(t, err)
			assert.Equal(t, want, out, args)
		}
	}
}

// 토큰 주인을 알려 주지 않는 답은 Yona의 것이 아니다. 저장하면 다음 명령이 그곳으로 토큰을 보낸다.
func TestLogin_RejectsServerThatDoesNotNameOwner(t *testing.T) {
	for _, body := range []string{"{}", ""} {
		isolateConfigDir(t)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
		_, err := runCLI(t, "", "auth", "login", "--server", server.URL, "--token", "t")
		assert.Error(t, err, body)
		cfg, err := config.Load()
		require.NoError(t, err)
		assert.Empty(t, cfg.Hosts)
		server.Close()
	}
}

// 되돌린 테이블은 비어 있다. 옛 데이터가 남았다고 알리면 데이터가 없는 사이트를 다시 연다.
func TestBackupImport_ExplainsWhatWasNotRestored(t *testing.T) {
	isolateConfigDir(t)
	file := filepath.Join(t.TempDir(), "b.json")
	require.NoError(t, os.WriteFile(file, []byte("{}"), 0o600))
	for _, c := range []struct {
		answer     string
		has, hasNo []string
	}{
		{`{"imported":["N4USER"],"failed":[],"aborted":true}`, []string{"끝까지 읽지 못했습니다", "옛 데이터"}, []string{"비어 있"}},
		{`{"imported":["N4USER"],"failed":["ISSUE"],"aborted":true}`, []string{"끝까지 읽지 못했습니다", "비어 있거나 옛 데이터", "ISSUE"}, nil},
		{`{"imported":["N4USER"],"failed":["ISSUE"],"aborted":false}`, []string{"비어 있거나 옛 데이터", "ISSUE"}, []string{"끝까지"}},
		{`{"imported":[],"failed":[],"aborted":false}`, []string{"가져온 테이블이 없습니다"}, nil},
	} {
		server, _ := newTeamServer(t, map[string]string{"POST /admin/import": c.answer})
		out, err := runCLI(t, "", "admin", "backup", "import", file, "--server", server.URL, "--token", "t")
		require.Error(t, err, c.answer)
		assert.NotContains(t, out, "복원했습니다")
		for _, want := range c.has {
			assert.ErrorContains(t, err, want, c.answer)
		}
		for _, not := range c.hasNo {
			assert.NotContains(t, err.Error(), not, c.answer)
		}
	}
}

func TestWikiView_IsByteExact(t *testing.T) {
	isolateConfigDir(t)
	server, _ := newTeamServer(t, map[string]string{"GET /owners/a/projects/b/wiki/pages/Home": `{"page":{"name":"Home","title":"Home","content":"글\n"}}`})
	out, err := runCLI(t, "", "wiki", "view", "Home", "-R", "a/b", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Equal(t, "글\n", out)
}

func TestEscapeInvisible_CoversSeparators(t *testing.T) {
	assert.Equal(t, `"a\u0085b\u2800c\u2028d\u202ee가👩"`, escapeInvisible("\"a\u0085b\u2800c\u2028d\u202ee가👩\""))
}

// 따옴표 없는 #은 셸에서 주석이 된다.
func TestLabelAdvice_IsQuoted(t *testing.T) {
	isolateConfigDir(t)
	server, _ := newTeamServer(t, map[string]string{"GET /owners/a/projects/b/labels": `{"labels":[{"id":1,"labelName":"high","category":"P"},{"id":2,"labelName":"high","category":"S"}]}`})
	_, err := runCLI(t, "", "issue", "edit", "5", "-R", "a/b", "--label", "high", "--server", server.URL, "--token", "t")
	assert.ErrorContains(t, err, "'#1'")
}

// 아무것도 하지 않은 200을 성공으로 알리지 않는다.
func TestChanges_RejectAnswersThatDidNothing(t *testing.T) {
	isolateConfigDir(t)
	file := filepath.Join(t.TempDir(), "b.json")
	require.NoError(t, os.WriteFile(file, []byte("{}"), 0o600))
	for _, body := range []string{"", "<html>login</html>", `{}`, `{"message":"maintenance"}`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
		all := [][]string{{"team", "create", "acme/ux"}, {"admin", "backup", "import", file}, {"team", "delete", "acme/ux", "--yes"}, {"project", "delete", "a/b", "--yes"}}
		for _, args := range all {
			out, err := runCLI(t, "", append(args, "--server", server.URL, "--token", "t")...)
			assert.Error(t, err, "%q %v %s", body, args, out)
		}
		server.Close()
	}
}

func TestBackupExport_ReplacesFilePrivately(t *testing.T) {
	isolateConfigDir(t)
	server, _ := newTeamServer(t, map[string]string{"GET /admin/export": `{"a":1}`})
	file := filepath.Join(t.TempDir(), "b.json")
	require.NoError(t, os.WriteFile(file, []byte("old"), 0o644))
	before, err := os.Stat(file)
	require.NoError(t, err)
	_, err = runCLI(t, "", "admin", "backup", "export", "-o", file, "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	after, err := os.Stat(file)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), after.Mode().Perm())
	assert.False(t, os.SameFile(before, after), "다 쓴 뒤에 바꾼다")
	_, err = runCLI(t, "", "admin", "backup", "export", "-o", os.DevNull, "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	device, err := os.Stat(os.DevNull)
	require.NoError(t, err)
	assert.False(t, device.Mode().IsRegular())
}

func TestServers_AreListedInOrderAndCleaned(t *testing.T) {
	isolateConfigDir(t)
	cfg := &config.Config{}
	for _, name := range []string{"e", "b", "d", "a", "c"} {
		cfg.SetHostUser("https://"+name, "tokentoken", "u\x1b[2K")
	}
	require.NoError(t, config.Save(cfg))
	for _, args := range [][]string{{"auth", "status"}, {"server", "list"}} {
		out, err := runCLI(t, "", args...)
		require.NoError(t, err)
		assert.Equal(t, []string{"https://a", "https://b", "https://c", "https://d", "https://e"}, regexp.MustCompile(`https://\w`).FindAllString(out, -1), args)
		assert.NotContains(t, out, "\x1b")
	}
}

func TestHelp_KnowsAliases(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "alias", "set", "pv", "pr view --web")
	require.NoError(t, err)
	_, err = runCLI(t, "", "alias", "set", "mine", "project view acme/web")
	require.NoError(t, err)
	out, err := runCLI(t, "", "help", "mine")
	assert.NoError(t, err)
	assert.Contains(t, out, "yona project view")
	for _, args := range [][]string{{"help", "pv"}, {"--help", "pv"}, {"-h", "pv"}, {"pv", "--help"}} {
		out, err := runCLI(t, "", args...)
		assert.NoError(t, err, args)
		assert.Contains(t, out, "yona pr view", args)
	}
}

func TestOrganizationArgument_RejectsBlankPart(t *testing.T) {
	isolateConfigDir(t)
	server, calls := newTeamServer(t, nil)
	for _, args := range [][]string{{"team", "list", "/backend"}, {"org", "view", "acme/"}, {"org", "edit", "/x", "--name", "y"}, {"org", "edit", "x", "--name", "/y"}, {"project", "list", "/backend"}, {"project", "fork", "a/b", "--to-owner", "/c"}} {
		_, err := runCLI(t, "", append(args, "--server", server.URL, "--token", "t")...)
		assert.ErrorContains(t, err, "빈 부분", args)
	}
	assert.Empty(t, *calls)
}

func TestRequiredBody_RejectsBlank(t *testing.T) {
	isolateConfigDir(t)
	server, calls := newTeamServer(t, nil)
	for _, args := range [][]string{{"issue", "comment", "5", "--body", " \n"}, {"pr", "comment", "5", "--body", " "}, {"pr", "review", "5", "--request-changes", "--body", " "}, {"pr", "review", "5", "--comment", "--body", "\t"}} {
		_, err := runCLI(t, "", append(args, "-R", "a/b", "--server", server.URL, "--token", "t")...)
		assert.ErrorContains(t, err, "--body", args)
	}
	assert.Empty(t, *calls)
}

// 이 호출에만 준 토큰을 git도 쓴다. 명령줄에는 남기지 않는다.
func TestPRCheckout_UsesGivenTokenForGit(t *testing.T) {
	isolateConfigDir(t)
	t.Chdir(t.TempDir())
	require.NoError(t, exec.Command("git", "init", "-q").Run())
	var user, password string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/pullrequests/7"):
			_, _ = w.Write([]byte(`{"number":7,"fromProject":{"owner":"acme","name":"web"},"fromBranch":"feature"}`))
		case strings.HasSuffix(r.URL.Path, "/v1/user"):
			_, _ = w.Write([]byte(`{"loginId":"jiho"}`))
		default:
			if name, secret, ok := r.BasicAuth(); ok {
				user, password = name, secret
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("WWW-Authenticate", `Basic realm="Yona"`)
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	for _, viaEnvironment := range []bool{false, true} {
		user, password = "", ""
		args := []string{"pr", "checkout", "7", "-R", "acme/web", "--server", server.URL}
		if viaEnvironment {
			t.Setenv(config.TokenEnvVar, "given$'token")
		} else {
			args = append(args, "--token", "given$'token")
		}
		_, err := runCLI(t, "", args...)
		assert.Error(t, err)
		assert.NotContains(t, err.Error(), "given")
		assert.Equal(t, "jiho given$'token", user+" "+password)
	}
}

// 서버가 변경을 아직 계산하지 않았거나 할 수 없는 것을 변경이 없는 것으로 알리지 않는다.
func TestPRDiff_TellsWhenChangesAreUnknown(t *testing.T) {
	isolateConfigDir(t)
	for detail, unknown := range map[string]bool{`"mergedCommitIdFrom":null,"mergedCommitIdTo":null`: true, `"mergedCommitIdFrom":"a","mergedCommitIdTo":null`: true, `"isConflict":true,"mergedCommitIdFrom":"a","mergedCommitIdTo":"a"`: true, `"mergedCommitIdFrom":"a","mergedCommitIdTo":"a"`: false} {
		server, _ := newTeamServer(t, map[string]string{"GET /owners/a/projects/b/pullrequests/5/files": `{"files":[]}`, "GET /owners/a/projects/b/pullrequests/5": `{"number":5,` + detail + `}`})
		for _, extra := range [][]string{nil, {"--json", "path"}} {
			_, err := runCLI(t, "", append([]string{"pr", "diff", "5", "-R", "a/b", "--server", server.URL, "--token", "t"}, extra...)...)
			assert.Equal(t, unknown, err != nil, "%s %v", detail, extra)
		}
	}
}

// 저장할 수 없으면 백업을 모두 내려받기 전에 알린다.
func TestBackupExport_ChecksTargetFirst(t *testing.T) {
	isolateConfigDir(t)
	server, calls := newTeamServer(t, map[string]string{"GET /admin/export": `{"a":1}`})
	_, err := runCLI(t, "", "admin", "backup", "export", "-o", filepath.Join(t.TempDir(), "none", "b.json"), "--server", server.URL, "--token", "t")
	assert.Error(t, err)
	assert.Empty(t, *calls)
}

func TestLabelCreate_FailsWhenNothingWasCreated(t *testing.T) {
	isolateConfigDir(t)
	for answer, ok := range map[string]bool{`[]`: false, `[{"status":500}]`: false, `[{"status":201,"location":"/x"}]`: true} {
		server, _ := newTeamServer(t, map[string]string{"POST /owners/a/projects/b/labels": answer})
		_, err := runCLI(t, "", "label", "create", "--name", "x", "--color", "#fff", "--category", "c", "-R", "a/b", "--server", server.URL, "--token", "t")
		assert.Equal(t, ok, err == nil, "%s %v", answer, err)
	}
}

// 받아 온 쪽에서 거르고 남은 것이 없다고 이슈가 없는 것은 아니다. 열린 이슈를 모두 찾는다.
func TestIssueStatus_ReadsEveryPage(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		size, page := 10, 1
		_, _ = fmt.Sscan(r.URL.Query().Get("pageNum"), &size)
		_, _ = fmt.Sscan(r.URL.Query().Get("page"), &page)
		var rows []string
		for n := (page - 1) * size; n < min(page*size, 250); n++ { // 마지막 셋만 열려 있다
			state := "CLOSED"
			if n >= 247 {
				state = "OPEN"
			}
			rows = append(rows, fmt.Sprintf(`{"number":%d,"title":"t","state":%q,"owner":"a","project":{"name":"b"}}`, n, state))
		}
		_, _ = w.Write([]byte(`{"result":[` + strings.Join(rows, ",") + `]}`))
	}))
	t.Cleanup(server.Close)
	base := []string{"issue", "status", "--filter", "assigned", "--server", server.URL, "--token", "t"}
	out, err := runCLI(t, "", base...)
	require.NoError(t, err)
	assert.Contains(t, out, "(3건)")
	assert.Contains(t, out, "a/b#249")
	out, err = runCLI(t, "", append(base, "--page", "2", "--state", "all")...)
	require.NoError(t, err)
	assert.Contains(t, out, "(10건)", "쪽을 정하면 그 쪽만 본다")
}

// gh처럼 보낼 본문이 있으면 POST이다. GET으로 보내면 서버가 본문을 무시하고 200으로 답한다.
func TestAPI_BodyMeansPost(t *testing.T) {
	isolateConfigDir(t)
	var got string
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.Method }))
	t.Cleanup(server.Close)
	file := filepath.Join(t.TempDir(), "b.json")
	require.NoError(t, os.WriteFile(file, []byte("{}"), 0o600))
	for _, c := range []struct {
		args []string
		want string
	}{{[]string{"-f", "a=b"}, "POST"}, {[]string{"--input", file}, "POST"}, {nil, "GET"}, {[]string{"-X", "PATCH", "-f", "a=b"}, "PATCH"}} {
		_, err := runCLI(t, "", append([]string{"api", "/x", "--server", server.URL, "--token", "t"}, c.args...)...)
		require.NoError(t, err)
		assert.Equal(t, c.want, got, c.args)
	}
	_, err := runCLI(t, "", "api", "/x", "-X", "GET", "-f", "a=b", "--server", server.URL, "--token", "t")
	assert.Error(t, err)
}

func TestLabelAdvice_DoesNotRepeatWhatFailed(t *testing.T) {
	isolateConfigDir(t)
	server, _ := newTeamServer(t, map[string]string{"GET /owners/a/projects/b/labels": `{"labels":[{"id":12,"labelName":"bug","category":"T"},{"id":3,"labelName":"#12","category":"T"}]}`})
	_, err := runCLI(t, "", "issue", "edit", "5", "-R", "a/b", "--label", "#12", "--server", server.URL, "--token", "t")
	assert.ErrorContains(t, err, "여럿")
	assert.NotContains(t, err.Error(), "'#12'")
}

func TestTeamEdit_WarnsWhenCountIsAsked(t *testing.T) {
	isolateConfigDir(t)
	server, _ := newTeamServer(t, map[string]string{"GET /user": `{"loginId":"jiho","scopes":["write:org"]}`, "PATCH /orgs/acme/teams/ux": `{"result":{"path":"acme/ux","projectCount":0}}`})
	for fields, warns := range map[string]bool{"path,projectCount": true, "path": false} {
		_, warned, err := runCLISplit(t, "team", "edit", "acme/ux", "--description", "x", "--json", fields, "--server", server.URL, "--token", "t")
		require.NoError(t, err)
		assert.Equal(t, warns, strings.Contains(warned, "read:repo"), fields)
	}
}

// git은 호스트 이름의 밑줄을 %5F로 바꾸어 견주므로 그 서버에만 거는 설정을 할 수 없다. 모든 주소에 거는 설정은 다른
// 도우미(gh, store)와 섞여 토큰이 남거나 남의 설정을 지우므로 하지 않고, 까닭을 알린다. 다른 서버는 그대로 설정한다.
func TestSetupGit_ExplainsHostWithUnderscore(t *testing.T) {
	isolateConfigDir(t)
	file := filepath.Join(t.TempDir(), "gitconfig")
	t.Setenv("GIT_CONFIG_GLOBAL", file)
	theirs := "[credential]\n\thelper = !/usr/bin/gh auth git-credential\n"
	require.NoError(t, os.WriteFile(file, []byte(theirs), 0o600))
	cfg := &config.Config{}
	cfg.SetHostUser("http://my_yona:9000", "one", "u")
	cfg.SetHostUser("https://plain.example.com", "two", "u")
	require.NoError(t, config.Save(cfg))
	_, err := runCLI(t, "", "auth", "setup-git")
	assert.ErrorContains(t, err, "밑줄")
	data, _ := os.ReadFile(file)
	assert.Contains(t, string(data), "https://plain.example.com")
	assert.NotContains(t, string(data), "my_yona")
	assert.True(t, strings.HasPrefix(string(data), theirs))
	_, err = runCLI(t, "", "auth", "logout", "--server", "http://my_yona:9000")
	require.NoError(t, err)
	after, _ := os.ReadFile(file)
	assert.Equal(t, string(data), string(after))
}

func TestPage_RejectsBelowOne(t *testing.T) {
	isolateConfigDir(t)
	server, calls := newTeamServer(t, nil)
	for _, page := range []string{"0", "-1"} {
		for _, args := range [][]string{{"issue", "status"}, {"issue", "list", "-R", "a/b"}, {"pr", "list", "-R", "a/b"}, {"search", "issues", "x"}, {"search", "prs", "x"}, {"search", "projects", "x"}} {
			_, err := runCLI(t, "", append(args, "--page", page, "--server", server.URL, "--token", "t")...)
			assert.ErrorContains(t, err, "--page", args)
		}
	}
	assert.Empty(t, *calls)
	_, err := runCLI(t, "", "wiki", "history", "Home", "--page", "0", "-R", "a/b", "--server", server.URL, "--token", "t")
	assert.NotContains(t, err.Error(), "--page", "위키의 이력은 0부터 센다")
	out, err := runCLI(t, "", "issue", "status", "--help")
	require.NoError(t, err)
	assert.NotContains(t, out, "받아 온 쪽 안에서")
}

// fillFor는 url에 git이 쓸 자격 증명이다.
func fillFor(url string) string {
	cmd := exec.Command("git", "credential", "fill")
	cmd.Stdin = strings.NewReader("url=" + url + "\n\n")
	cmd.Env = append(os.Environ(), "GIT_ASKPASS=false", "SSH_ASKPASS=false", "GIT_TERMINAL_PROMPT=0") // 묻는 창을 띄우지 않는다
	out, _ := cmd.Output()
	return string(out)
}

// 같은 호스트의 다른 서비스와 다른 도우미는 그대로 둔다. 하위 경로의 서버는 그 경로에만 건다.
func TestGitSetup_LeavesOthersAlone(t *testing.T) {
	isolateConfigDir(t)
	file := filepath.Join(t.TempDir(), "gitconfig")
	t.Setenv("GIT_CONFIG_GLOBAL", file)
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	theirs := "[credential]\n\thelper = \"!f() { test $1 = get && printf 'username=o\\\\npassword=OTHER\\\\n'; }; f\"\n[credential \"https://h.example/yona\"]\n\thelper = !/usr/bin/glab auth git-credential\n[credential \"https://h.example\"]\n\thelper = !/usr/bin/glab auth git-credential\n"
	require.NoError(t, os.WriteFile(file, []byte(theirs), 0o600))
	cfg := &config.Config{}
	cfg.SetHostUser("https://h.example/yona", "MINE", "u")
	require.NoError(t, config.Save(cfg))
	read := func(args ...string) string {
		out, _ := exec.Command("git", append([]string{"config", "--global"}, args...)...).Output()
		return string(out)
	}
	for range 2 {
		_, err := runCLI(t, "", "auth", "setup-git")
		require.NoError(t, err)
	}
	assert.Contains(t, fillFor("https://h.example/gitlab/x.git"), "OTHER", "같은 호스트의 다른 서비스")
	assert.Equal(t, 1, strings.Count(read("--get-all", "credential.https://h.example/yona.helper"), "glab"))
	assert.Equal(t, 2, strings.Count(read("--get-all", "credential.https://h.example/yona.helper"), "git-credential"))
	assert.Equal(t, "!/usr/bin/glab auth git-credential\n", read("--get-all", "credential.https://h.example.helper"))
	_, err := runCLI(t, "", "auth", "logout", "--server", "https://h.example/yona")
	require.NoError(t, err)
	assert.Equal(t, "!/usr/bin/glab auth git-credential\n", read("--get-all", "credential.https://h.example/yona.helper"))
	assert.Empty(t, read("--get-all", "credential.https://h.example/yona.useHttpPath"))
}

// 전의 판이 호스트 전체에 건 설정은 하위 경로로 옮긴다.
func TestGitSetup_MovesHostWideEntry(t *testing.T) {
	isolateConfigDir(t)
	file := filepath.Join(t.TempDir(), "gitconfig")
	t.Setenv("GIT_CONFIG_GLOBAL", file)
	require.NoError(t, os.WriteFile(file, []byte("[credential \"https://h.example\"]\n\thelper = \n\thelper = !/usr/local/bin/yona auth git-credential\n\tuseHttpPath = true\n"), 0o600))
	cfg := &config.Config{}
	cfg.SetHostUser("https://h.example/yona", "MINE", "u")
	require.NoError(t, config.Save(cfg))
	_, err := runCLI(t, "", "auth", "setup-git")
	require.NoError(t, err)
	out, _ := exec.Command("git", "config", "--global", "--list").Output()
	assert.NotContains(t, string(out), "credential.https://h.example.")
	assert.Contains(t, string(out), "credential.https://h.example/yona.helper=!")
}

// 한글 호스트와 그 xn-- 표기는 같은 서버이다.
func TestGitSetup_CoversInternationalHost(t *testing.T) {
	isolateConfigDir(t)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	for _, server := range []string{"https://한글.example", "https://xn--bj0bj06e.example"} {
		cfg := &config.Config{}
		cfg.SetHostUser(server, "MINE", "u")
		require.NoError(t, config.Save(cfg))
		_, err := runCLI(t, "", "auth", "setup-git")
		require.NoError(t, err)
		out, _ := exec.Command("git", "config", "--global", "--list").Output()
		for _, host := range []string{"한글.example", "xn--bj0bj06e.example"} {
			assert.Contains(t, string(out), "credential.https://"+host+".helper=!", server)
			answer, err := runCLI(t, "protocol=https\nhost="+host+"\npath=a/b\n\n", "auth", "git-credential", "get")
			require.NoError(t, err)
			assert.Contains(t, answer, "MINE", server+" "+host)
		}
		_, err = runCLI(t, "", "auth", "logout")
		require.NoError(t, err)
		out, _ = exec.Command("git", "config", "--global", "--list").Output()
		assert.NotContains(t, string(out), ".example")
	}
}

// 두 요청 사이에 서버가 계산을 마치면 먼저 받은 빈 목록은 낡은 것이다.
func TestPRDiff_ReadsAgainWhenCalculatedMeanwhile(t *testing.T) {
	isolateConfigDir(t)
	reads := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/files") {
			_, _ = w.Write([]byte(`{"number":5,"mergedCommitIdFrom":"a","mergedCommitIdTo":"b"}`))
			return
		}
		if reads++; reads == 1 {
			_, _ = w.Write([]byte(`{"files":[]}`))
			return
		}
		_, _ = w.Write([]byte(`{"files":[{"path":"late.txt","status":"modified"}]}`))
	}))
	t.Cleanup(server.Close)
	out, err := runCLI(t, "", "pr", "diff", "5", "-R", "a/b", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, out, "late.txt")
}

func TestBackupImport_WarnsThatFailureMayBePartial(t *testing.T) {
	isolateConfigDir(t)
	file := filepath.Join(t.TempDir(), "b.json")
	require.NoError(t, os.WriteFile(file, []byte("{}"), 0o600))
	for status, partial := range map[int]bool{500: true, 0: true, 403: false} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if status == 0 {
				drop(w)
				return
			}
			w.WriteHeader(status)
		}))
		_, err := runCLI(t, "", "admin", "backup", "import", file, "--server", server.URL, "--token", "t")
		require.Error(t, err)
		assert.Equal(t, partial, strings.Contains(err.Error(), "일부만 바뀌었을 수"), "%d %v", status, err)
		server.Close()
	}
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	_, err := runCLI(t, "", "admin", "backup", "import", file, "--server", closed.URL, "--token", "t")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "일부만 바뀌었을 수", "닿지 않은 요청은 아무것도 바꾸지 않았다")
}

func TestPaging_RejectsOutOfRange(t *testing.T) {
	isolateConfigDir(t)
	server, calls := newTeamServer(t, nil)
	for _, args := range [][]string{{"wiki", "history", "Home", "--page-size", "101", "-R", "a/b"}, {"issue", "list", "-L", "500", "-R", "a/b"}, {"pr", "list", "-L", "101", "-R", "a/b"}} {
		_, err := runCLI(t, "", append(args, "--server", server.URL, "--token", "t")...)
		assert.ErrorContains(t, err, "100 이하여야", args)
	}
	_, err := runCLI(t, "", "project", "list", "acme", "-L", "500", "--server", server.URL, "--token", "t")
	assert.NotContains(t, err.Error(), "이하여야", "받은 뒤에 자르는 것은 한도가 없다")
	*calls = nil
	for _, args := range [][]string{{"wiki", "history", "Home", "--page", "-1", "-R", "a/b"}, {"wiki", "history", "Home", "--page-size", "0", "-R", "a/b"}, {"issue", "list", "-L", "0", "-R", "a/b"}, {"pr", "list", "-L", "-3", "-R", "a/b"}, {"project", "list", "acme", "-L", "0"}} {
		_, err := runCLI(t, "", append(args, "--server", server.URL, "--token", "t")...)
		assert.ErrorContains(t, err, "이상이어야", args)
	}
	assert.Empty(t, *calls)
}

// 쪽을 넘기는 동안 순서가 바뀌면 같은 이슈가 두 번 온다.
func TestIssueStatus_CountsOnce(t *testing.T) {
	isolateConfigDir(t)
	reads := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		row := func(n int) string {
			return fmt.Sprintf(`{"number":%d,"title":"t","state":"OPEN","owner":"a","project":{"name":"b"}}`, n)
		}
		rows := []string{row(100), row(101)} // 100번은 밀려서 또 오고, 102번은 첫 쪽을 읽은 뒤 맨 앞으로 갔다
		if r.URL.Query().Get("page") == "1" {
			rows = nil
			if reads++; reads > 1 {
				rows = append(rows, row(102))
			}
			for n := 1; len(rows) < 100; n++ {
				rows = append(rows, row(n))
			}
		}
		_, _ = w.Write([]byte(`{"result":[` + strings.Join(rows, ",") + `]}`))
	}))
	t.Cleanup(server.Close)
	out, err := runCLI(t, "", "issue", "status", "--filter", "assigned", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, out, "(102건)")
	assert.Contains(t, out, "a/b#102")
}

func TestScopeWarning_OnlyWhenProjectsAreShown(t *testing.T) {
	isolateConfigDir(t)
	server, _ := newTeamServer(t, map[string]string{
		"GET /user": `{"loginId":"jiho","scopes":["read:org"]}`, "GET /orgs/acme/teams": `{"result":[{"path":"acme/ux"}]}`, "GET /orgs/none/teams": `{"result":[]}`,
		"GET /orgs/acme/teams/ux": `{"result":{"path":"acme/ux"}}`, "GET /orgs/acme/teams/ux/members": `{"result":[]}`, "GET /orgs/acme/teams/ux/projects": `{"result":[]}`,
	})
	for _, c := range []struct {
		args  []string
		warns bool
	}{
		{[]string{"list", "acme"}, true}, {[]string{"list", "acme", "--json", "path,projectCount"}, true}, {[]string{"list", "acme", "--json", "path,memberCount"}, false}, {[]string{"list", "none"}, false},
		{[]string{"view", "acme/ux"}, true}, {[]string{"view", "acme/ux", "--json", "projects"}, true}, {[]string{"view", "acme/ux", "--json", "members"}, false},
	} {
		_, warned, err := runCLISplit(t, append(append([]string{"team"}, c.args...), "--server", server.URL, "--token", "t")...)
		require.NoError(t, err)
		assert.Equal(t, c.warns, strings.Contains(warned, "read:repo"), c.args)
	}
}

// 전의 판은 `스킴://적은 그대로의 호스트`에 걸었다. 로그아웃할 때도 거두고, 그 설정에 기대던 다른 서버에는 따로 건다.
func TestGitSetup_HandlesOldEntries(t *testing.T) {
	old := func(host string) string {
		return "[credential \"https://" + host + "\"]\n\thelper = \n\thelper = !/usr/local/bin/yona auth git-credential\n\tuseHttpPath = true\n"
	}
	list := func() string {
		out, _ := exec.Command("git", "config", "--global", "--list").Output()
		return string(out)
	}
	begin := func(host string, servers ...string) {
		isolateConfigDir(t)
		file := filepath.Join(t.TempDir(), "gitconfig")
		t.Setenv("GIT_CONFIG_GLOBAL", file)
		require.NoError(t, os.WriteFile(file, []byte(old(host)), 0o600))
		cfg := &config.Config{}
		for _, server := range servers {
			cfg.SetHostUser(server, "MINE", "u")
		}
		require.NoError(t, config.Save(cfg))
	}
	for host, server := range map[string]string{"h.example": "https://h.example/yona", "H.example": "https://H.example"} {
		begin(host, server)
		_, err := runCLI(t, "", "auth", "logout", "--server", server)
		require.NoError(t, err)
		assert.Empty(t, list(), server)
	}
	begin("H.example", "https://H.example")
	_, err := runCLI(t, "", "auth", "setup-git")
	require.NoError(t, err)
	assert.NotContains(t, list(), "H.example")
	for _, args := range [][]string{{"setup-git"}, {"logout"}} {
		begin("h.example", "https://h.example/b", "https://h.example/a")
		_, err = runCLI(t, "", append(append([]string{"auth"}, args...), "--server", "https://h.example/a")...)
		require.NoError(t, err)
		assert.Contains(t, list(), "credential.https://h.example/b.helper=!", args)
		assert.NotContains(t, list(), "credential.https://h.example.helper", args)
		assert.Equal(t, args[0] == "setup-git", strings.Contains(list(), "credential.https://h.example/a.helper=!"), args)
	}
}

// 고치다 실패해도 다른 프로그램의 도우미는 남는다.
func TestGitSetup_KeepsOthersWhenItFails(t *testing.T) {
	isolateConfigDir(t)
	file := filepath.Join(t.TempDir(), "gitconfig")
	t.Setenv("GIT_CONFIG_GLOBAL", file)
	require.NoError(t, os.WriteFile(file, []byte("[credential \"https://h.example\"]\n\thelper = !/usr/bin/glab auth git-credential\n\thelper = \n\thelper = !/usr/local/bin/yona auth git-credential\n"), 0o600))
	original := runGit
	t.Cleanup(func() { runGit = original })
	runGit = func(args ...string) error {
		if slices.Contains(args, "--add") {
			return errors.New("lock")
		}
		return original(args...)
	}
	assert.NoError(t, removeGitCredential("https://h.example"))
	data, err := os.ReadFile(file)
	require.NoError(t, err)
	assert.Contains(t, string(data), "glab")
	assert.NotContains(t, string(data), "yona")
}
