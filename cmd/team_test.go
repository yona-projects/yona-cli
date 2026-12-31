package cmd

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// teamCall은 시험용 서버가 받은 요청 하나다.
type teamCall struct{ Request, Body string }

// newTeamServer는 팀 REST를 흉내 내고 받은 요청을 순서대로 적는다. 답은 "메서드 경로"로 고르며, 없는
// 요청이면 404이다.
func newTeamServer(t *testing.T, answers map[string]string) (*httptest.Server, *[]teamCall) {
	t.Helper()
	calls := &[]teamCall{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		key := r.Method + " " + r.URL.EscapedPath()[len("/-_-api/v1"):]
		*calls = append(*calls, teamCall{key, string(data)})
		answer, ok := answers[key]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"not found"}`))
			return
		}
		if answer == "" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(server.Close)
	return server, calls
}

const (
	designPath = "/orgs/acme/teams/%EB%94%94%EC%9E%90%EC%9D%B8"
	designJSON = `{"name":"디자인","path":"acme/디자인","description":"화면","organization":"acme","memberCount":2,"projectCount":1,"allProjectsPermission":"read","notificationsEnabled":true,"role":"maintainer"}`
)

func TestTeamList_PrintsTeamsAndJSON(t *testing.T) {
	isolateConfigDir(t)
	server, _ := newTeamServer(t, map[string]string{"GET /orgs/acme/teams": `{"result":[` + designJSON + `]}`})

	out, err := runCLI(t, "", "team", "list", "acme", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, out, "acme/디자인\t구성원 2\t프로젝트 1\tread\t화면")

	out, err = runCLI(t, "", "team", "list", "acme", "--json", "path,allProjectsPermission", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.JSONEq(t, `[{"path":"acme/디자인","allProjectsPermission":"read"}]`, out)
}

func TestTeamView_CombinesMembersAndProjects(t *testing.T) {
	isolateConfigDir(t)
	server, _ := newTeamServer(t, map[string]string{
		"GET " + designPath:               `{"result":` + designJSON + `}`,
		"GET " + designPath + "/members":  `{"result":[{"loginId":"lead","name":"리드","role":"maintainer"}]}`,
		"GET " + designPath + "/projects": `{"result":[{"owner":"acme","name":"web","permission":"write"}]}`,
	})

	out, err := runCLI(t, "", "team", "view", "acme/디자인", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	for _, want := range []string{"acme/디자인", "화면", "lead\tmaintainer\t리드", "acme/web\twrite", "모든 프로젝트: read"} {
		assert.Contains(t, out, want)
	}
}

func TestTeamCreateAndEdit_SendOnlyGivenFields(t *testing.T) {
	isolateConfigDir(t)
	server, calls := newTeamServer(t, map[string]string{"POST /orgs/acme/teams": `{"result":` + designJSON + `}`, "PATCH " + designPath: `{"result":` + designJSON + `}`})
	run := func(args ...string) error {
		_, err := runCLI(t, "", append(args, "--server", server.URL, "--token", "t")...)
		return err
	}

	require.NoError(t, run("team", "create", "acme/디자인"))
	require.NoError(t, run("team", "create", "acme/디자인", "--description", "화면"))
	require.NoError(t, run("team", "edit", "acme/디자인", "--all-projects", "none"))
	require.NoError(t, run("team", "edit", "acme/디자인", "--name", "ux", "--description", "", "--notifications=false", "--all-projects", "write"))

	bodies := []string{`{"name":"디자인"}`, `{"name":"디자인","description":"화면"}`, `{"allProjectsPermission":null}`, `{"name":"ux","description":"","notificationsEnabled":false,"allProjectsPermission":"write"}`}
	require.Len(t, *calls, len(bodies))
	for i, want := range bodies {
		assert.JSONEq(t, want, (*calls)[i].Body)
	}
}

func TestTeamCommands_RejectBadArgumentsWithoutCalling(t *testing.T) {
	isolateConfigDir(t)
	server, calls := newTeamServer(t, nil)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"team", "view", "acme"}, "<조직>/<팀>"}, {[]string{"team", "view", "/디자인"}, "<조직>/<팀>"}, {[]string{"team", "view", "acme/"}, "<조직>/<팀>"},
		{[]string{"team", "edit", "acme/디자인"}, "하나는 지정해야"}, {[]string{"team", "edit", "acme/디자인", "--all-projects", "owner"}, "read, write, admin, none"},
		{[]string{"team", "delete", "acme/디자인"}, "--yes"},
		{[]string{"team", "member", "add", "acme/디자인", "crew", "--role", "owner"}, "member, maintainer"},
		{[]string{"team", "project", "add", "acme/디자인", "web"}, "permission"}, {[]string{"team", "project", "add", "acme/디자인", "web", "--permission", "owner"}, "read, write, admin"},
		{[]string{"team", "project", "add", "acme/디자인", "other/web", "--permission", "read"}, "acme"},
	} {
		_, err := runCLI(t, "", append(c.args, "--server", server.URL, "--token", "t")...)
		assert.ErrorContains(t, err, c.want, c.args)
		assert.NotContains(t, err.Error(), "unknown", c.args)
	}
	assert.Empty(t, *calls)
}

func TestTeamDelete_RequiresYes(t *testing.T) {
	isolateConfigDir(t)
	server, calls := newTeamServer(t, map[string]string{"DELETE " + designPath: ""})

	out, err := runCLI(t, "", "team", "delete", "acme/디자인", "--yes", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, out, "acme/디자인")
	assert.Equal(t, []teamCall{{"DELETE " + designPath, ""}}, *calls)
}

func TestTeamMemberAndProject_CallTheirPaths(t *testing.T) {
	isolateConfigDir(t)
	server, calls := newTeamServer(t, map[string]string{
		"PUT " + designPath + "/members/crew":    `{"result":{"loginId":"crew","name":"크루","role":"maintainer"}}`,
		"DELETE " + designPath + "/members/crew": "",
		"PUT " + designPath + "/projects/web":    `{"result":{"owner":"acme","name":"web","permission":"write"}}`,
		"DELETE " + designPath + "/projects/web": "",
	})
	for _, args := range [][]string{
		{"member", "add", "acme/디자인", "crew"}, {"member", "add", "acme/디자인", "crew", "--role", "maintainer"}, {"member", "remove", "acme/디자인", "crew"},
		{"project", "add", "acme/디자인", "web", "--permission", "write"}, {"project", "add", "acme/디자인", "acme/web", "--permission", "read"}, {"project", "remove", "acme/디자인", "acme/web"},
	} {
		_, err := runCLI(t, "", append(append([]string{"team"}, args...), "--server", server.URL, "--token", "t")...)
		require.NoError(t, err, args)
	}
	assert.Equal(t, []teamCall{
		{"PUT " + designPath + "/members/crew", `{}`}, {"PUT " + designPath + "/members/crew", `{"role":"maintainer"}`}, {"DELETE " + designPath + "/members/crew", ""},
		{"PUT " + designPath + "/projects/web", `{"permission":"write"}`}, {"PUT " + designPath + "/projects/web", `{"permission":"read"}`}, {"DELETE " + designPath + "/projects/web", ""},
	}, *calls)
}

// 서브 조직의 팀(`acme/backend/api`)은 마지막 `/`로 나눈다.
func TestTeamPath_SplitsAtLastSlash(t *testing.T) {
	isolateConfigDir(t)
	server, calls := newTeamServer(t, map[string]string{"DELETE /orgs/acme%2Fbackend/teams/api": ""})

	_, err := runCLI(t, "", "team", "delete", "acme/backend/api", "--yes", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Len(t, *calls, 1)
}

func TestPREdit_AddsAndRemovesTeamReviewers(t *testing.T) {
	isolateConfigDir(t)
	base := "/owners/acme/projects/web/pullrequests/5/requestedreviewers"
	server, calls := newTeamServer(t, map[string]string{"POST " + base: `{"number":5}`, "DELETE " + base + "/acme/%EB%94%94%EC%9E%90%EC%9D%B8": `{"number":5}`, "DELETE " + base + "/carol": `{"number":5}`})

	_, err := runCLI(t, "", "pr", "edit", "5", "--repo", "acme/web", "--add-reviewer", "acme/디자인", "--remove-reviewer", "acme/디자인,carol", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Equal(t, []teamCall{{"POST " + base, `{"reviewer":"acme/디자인"}`}, {"DELETE " + base + "/acme/%EB%94%94%EC%9E%90%EC%9D%B8", ""}, {"DELETE " + base + "/carol", ""}}, *calls)
}
