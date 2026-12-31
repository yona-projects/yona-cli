package cmd

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
		{[]string{"pr", "edit", "5", "-R", "a/b", "--body", "x", "--add-reviewer", "acme/"}, "<조직>/<팀>"}, {[]string{"pr", "edit", "5", "-R", "a/b", "--body", "x", "--remove-reviewer", "carol,/ux"}, "<조직>/<팀>"},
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
		"PATCH /owners/a/projects/b/pullrequests/5": `{"number":5}`, "PATCH /owners/a/projects/b/issues/5": `{"number":5}`, "GET /owners/a/projects/b/issues": `{"result":[],"items":[]}`,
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
		"GET /user/organizations": `{"result":[{"name":"acme","role":"admin","description":"첫 줄\n둘째 줄"}]}`,
	})
	for _, c := range []struct {
		args []string
		want string
	}{{[]string{"team", "list", "acme"}, "acme/ux\t구성원 1\t프로젝트 0\t-\tUI and UX\n"}, {[]string{"org", "list"}, "acme\tadmin\t첫 줄 둘째 줄\n"},
		{[]string{"issue", "list", "-R", "a/b"}, "#1\topen\t첫 #99 open\n"}, {[]string{"pr", "list", "-R", "a/b"}, "#2\topen\t둘 #99\n"}} {
		out, err := runCLI(t, "", append(c.args, "--server", server.URL, "--token", "t")...)
		require.NoError(t, err)
		assert.Equal(t, c.want, out)
	}
}

// 토큰의 범위 때문에 빠진 프로젝트가 있으면 알리고, 값이 없는 항목은 null로 둔다.
func TestTeamView_WarnsAboutHiddenProjectsAndKeepsNull(t *testing.T) {
	isolateConfigDir(t)
	team := func(count string) string {
		return `{"result":{"name":"ux","path":"acme/ux","description":null,"organization":"acme","memberCount":0,"projectCount":` + count + `,"allProjectsPermission":null,"notificationsEnabled":true,"createdAt":null}}`
	}
	answers := map[string]string{"GET /orgs/acme/teams/ux": team("2"), "GET /orgs/acme/teams/ux/members": `{"result":[]}`, "GET /orgs/acme/teams/ux/projects": `{"result":[{"owner":"acme","name":"web","permission":"read"}]}`}
	server, _ := newTeamServer(t, answers)
	run := func(args ...string) (string, string) {
		out, errOut, err := runCLISplit(t, append([]string{"team", "view", "acme/ux", "--server", server.URL, "--token", "t"}, args...)...)
		require.NoError(t, err)
		return out, errOut
	}

	_, warned := run()
	assert.Contains(t, warned, "1개")
	out, warned := run("--json", "path,description,createdAt,members,projects")
	assert.Contains(t, warned, "repo")
	assert.JSONEq(t, `{"path":"acme/ux","description":null,"createdAt":null,"members":[],"projects":[{"owner":"acme","name":"web","permission":"read"}]}`, out)
	answers["GET /orgs/acme/teams/ux"] = team("1")
	_, warned = run()
	assert.Empty(t, warned)
}

// 인자를 받지 않는 명령은 남는 인자를 거절한다. 무시하면 엉뚱한 서버나 프로젝트를 다룬다.
func TestLeafCommands_RejectExtraArguments(t *testing.T) {
	isolateConfigDir(t)
	server, calls := newTeamServer(t, nil)
	for _, args := range [][]string{{"auth", "logout"}, {"issue", "list"}, {"pr", "list"}, {"org", "list"}, {"status"}, {"issue", "create", "-R", "a/b", "--title", "t"}, {"admin", "backup", "export"}} {
		_, err := runCLI(t, "", append(append(args, "extra"), "--server", server.URL, "--token", "t")...)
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
