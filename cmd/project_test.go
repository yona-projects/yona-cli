package cmd

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const cmdProjectJSON = `{"id":7,"owner":"acme","name":"widgets","overview":"설명","vcs":"GIT","scope":"PUBLIC","url":"http://x/acme/widgets","menus":{"code":true,"issue":true,"pullRequest":true,"review":true,"milestone":true,"board":true}}`

func TestProjectList_PrintsTable(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/-_-api/v1/user" { // 토큰의 범위를 확인한다
			_, _ = w.Write([]byte(`{"loginId":"u","scopes":["repo"]}`))
			return
		}
		assert.Equal(t, "/-_-api/v1/owners/acme/projects", r.URL.Path)
		_, _ = w.Write([]byte(`{"projects":[` + cmdProjectJSON + `]}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "project", "list", "acme", "--server", server.URL, "--token", "t")

	require.NoError(t, err)
	assert.Contains(t, out, "acme/widgets")
	assert.Contains(t, out, "PUBLIC")
}

func TestProjectView_PrintsDetail(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets", r.URL.Path)
		_, _ = w.Write([]byte(cmdProjectJSON))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "project", "view", "acme/widgets", "--server", server.URL, "--token", "t")

	require.NoError(t, err)
	assert.Contains(t, out, "acme/widgets (id=7)")
	assert.Contains(t, out, "설명")
}

func TestProjectView_ErrorsOnInvalidRepoFormat(t *testing.T) {
	isolateConfigDir(t)

	_, err := runCLI(t, "", "project", "view", "no-slash", "--server", "http://unused.invalid", "--token", "t")

	require.Error(t, err)
}

func TestProjectView_ReturnsServerMessageOnNotFound(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"프로젝트가 없습니다"}`))
	}))
	defer server.Close()

	_, err := runCLI(t, "", "project", "view", "acme/missing", "--server", server.URL, "--token", "t")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "프로젝트가 없습니다")
}

// projectCreateServer는 GET /user(로그인 ID jiho)와 프로젝트 만들기 POST를 흉내 내는 서버다.
// POST로 들어온 경로와 본문을 gotPath, gotBody에 담는다.
func projectCreateServer(t *testing.T, gotPath *string, gotBody *map[string]interface{}) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/-_-api/v1/user" {
			_, _ = w.Write([]byte(`{"loginId":"jiho","name":"Ji-ho","email":"j@example.com","siteAdmin":false,"scopes":["repo"]}`))
			return
		}
		*gotPath = r.URL.Path
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"result":` + cmdProjectJSON + `}`))
	}))
	t.Cleanup(server.Close)
	return server
}

// 소유자가 로그인한 본인이면 내 계정에 만드는 REST(POST /user/projects)를 쓴다.
func TestProjectCreate_OwnerIsMeUsesUserProjects(t *testing.T) {
	isolateConfigDir(t)
	var gotPath string
	var gotBody map[string]interface{}
	server := projectCreateServer(t, &gotPath, &gotBody)

	out, err := runCLI(t, "", "project", "create", "jiho/newproj", "--server", server.URL, "--token", "t", "--overview", "설명", "--scope", "PRIVATE")

	require.NoError(t, err)
	assert.Equal(t, "/-_-api/v1/user/projects", gotPath)
	assert.Equal(t, map[string]interface{}{"name": "newproj", "description": "설명", "scope": "PRIVATE"}, gotBody)
	assert.Contains(t, out, "생성됨")
}

// 소유자가 본인이 아니면 조직으로 보고 POST /orgs/{org}/projects를 쓴다.
func TestProjectCreate_OtherOwnerUsesOrgProjects(t *testing.T) {
	isolateConfigDir(t)
	var gotPath string
	var gotBody map[string]interface{}
	server := projectCreateServer(t, &gotPath, &gotBody)

	out, err := runCLI(t, "", "project", "create", "acme/widgets", "--server", server.URL, "--token", "t")

	require.NoError(t, err)
	assert.Equal(t, "/-_-api/v1/orgs/acme/projects", gotPath)
	assert.Equal(t, map[string]interface{}{"name": "widgets"}, gotBody)
	assert.Contains(t, out, "acme/widgets")
}

func TestProjectFork_PostsToForksPath(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/forks", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"result":{"id":8,"owner":"bob","name":"widgets","url":"u","menus":{}}}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "project", "fork", "acme/widgets", "--server", server.URL, "--token", "t", "--to-owner", "bob")

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"owner": "bob"}, gotBody)
	assert.Contains(t, out, "bob/widgets")
}

// 서버가 보낸 항목만 바꾸므로 읽기 요청 없이 지정한 플래그만 PATCH로 보낸다.
func TestProjectEdit_PatchesOnlyGivenFlags(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	var methods []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		_, _ = w.Write([]byte(`{"result":` + cmdProjectJSON + `}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "project", "edit", "acme/widgets", "--server", server.URL, "--token", "t", "--default-branch", "develop")

	require.NoError(t, err)
	assert.Equal(t, []string{http.MethodPatch}, methods)
	assert.Equal(t, map[string]interface{}{"defaultBranch": "develop"}, gotBody)
	assert.Contains(t, out, "수정")
}

func TestProjectEdit_SendsEmptyOverviewToClearIt(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		_, _ = w.Write([]byte(`{"result":` + cmdProjectJSON + `}`))
	}))
	defer server.Close()

	_, err := runCLI(t, "", "project", "edit", "acme/widgets", "--server", server.URL, "--token", "t", "--overview", "")

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"description": ""}, gotBody)
}

func TestProjectEdit_RequiresAtLeastOneFlag(t *testing.T) {
	isolateConfigDir(t)

	_, err := runCLI(t, "", "project", "edit", "acme/widgets", "--server", "http://unused.invalid", "--token", "t")

	require.Error(t, err)
}

func TestProjectDelete_RequiresYesFlag(t *testing.T) {
	isolateConfigDir(t)

	_, err := runCLI(t, "", "project", "delete", "acme/widgets", "--server", "http://unused.invalid", "--token", "t")

	require.Error(t, err)
}

func TestProjectDelete_DeletesWhenYesGiven(t *testing.T) {
	isolateConfigDir(t)
	var gotMethod, gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	out, err := runCLI(t, "", "project", "delete", "acme/widgets", "--server", server.URL, "--token", "t", "--yes")

	require.NoError(t, err)
	assert.Equal(t, http.MethodDelete, gotMethod)
	assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets", gotPath)
	assert.Contains(t, out, "삭제")
}

func TestProjectList_LimitFlagSlicesClientSide(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"projects":[{"owner":"acme","name":"a"},{"owner":"acme","name":"b"}]}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "project", "list", "acme", "--server", server.URL, "--token", "t", "-L", "1")

	require.NoError(t, err)
	assert.Contains(t, out, "acme/a")
	assert.NotContains(t, out, "acme/b")
}
