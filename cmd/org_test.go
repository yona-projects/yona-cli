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

func TestOrgList_PrintsMyOrganizations(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/user/organizations", r.URL.Path)
		_, _ = w.Write([]byte(`{"result":[{"name":"acme","description":"설명","projectCount":2,"role":"admin"}]}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "org", "list", "--server", server.URL, "--token", "t")

	require.NoError(t, err)
	assert.Contains(t, out, "acme")
	assert.Contains(t, out, "admin")
	assert.Contains(t, out, "설명")
}

func TestOrgList_HelpStatesItListsMyOrganizations(t *testing.T) {
	isolateConfigDir(t)

	out, err := runCLI(t, "", "org", "list", "--help")

	require.NoError(t, err)
	assert.Contains(t, out, "내가 속한 조직")
}

// org view는 조직 정보(GET /orgs/{org})와 프로젝트 목록(GET /owners/{org}/projects)을 합쳐 보여 준다.
func TestOrgView_CombinesOrgAndProjectList(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/-_-api/v1/orgs/acme":
			_, _ = w.Write([]byte(`{"result":{"name":"acme","description":"설명","projectCount":1,"role":"member"}}`))
		case "/-_-api/v1/owners/acme/projects":
			_, _ = w.Write([]byte(`{"projects":[{"id":1,"owner":"acme","name":"widgets","url":"u","menus":{}}]}`))
		case "/-_-api/v1/user": // 토큰의 범위를 확인한다
			_, _ = w.Write([]byte(`{"loginId":"u","scopes":["repo"]}`))
		default:
			t.Errorf("예상치 못한 요청: %s", r.URL.Path)
		}
	}))
	defer server.Close()

	out, err := runCLI(t, "", "org", "view", "acme", "--server", server.URL, "--token", "t")

	require.NoError(t, err)
	assert.Contains(t, out, "설명")
	assert.Contains(t, out, "acme/widgets")
}

func TestOrgCreate_PostsNameAndDescription(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/-_-api/v1/orgs", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"result":{"name":"acme","description":"설명","projectCount":0,"role":"admin"}}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "org", "create", "acme", "--description", "설명", "--server", server.URL, "--token", "t")

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"name": "acme", "description": "설명"}, gotBody)
	assert.Contains(t, out, "acme")
	assert.Contains(t, out, "생성")
}

func TestOrgCreate_PrintsSelectedJSONFields(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"result":{"name":"acme","description":null,"projectCount":0,"role":"admin"}}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "org", "create", "acme", "--json", "name,role", "--server", server.URL, "--token", "t")

	require.NoError(t, err)
	assert.JSONEq(t, `{"name":"acme","role":"admin"}`, out)
}

// 서버가 이름 중복을 알리면(409) 성공 문구 없이 오류로 끝난다.
func TestOrgCreate_ReportsDuplicateName(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"message":"the name is already used"}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "org", "create", "acme", "--server", server.URL, "--token", "t")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "already used")
	assert.NotContains(t, out, "생성")
}

func TestOrgEdit_PatchesOnlyGivenFlags(t *testing.T) {
	for name, tc := range map[string]struct {
		flags []string
		body  map[string]interface{}
	}{
		"설명만":    {[]string{"--description", "새 설명"}, map[string]interface{}{"description": "새 설명"}},
		"설명 비우기": {[]string{"--description", ""}, map[string]interface{}{"description": ""}},
		"이름만":    {[]string{"--name", "acme2"}, map[string]interface{}{"name": "acme2"}},
		"이름과 설명": {[]string{"--name", "acme2", "--description", "d"}, map[string]interface{}{"name": "acme2", "description": "d"}},
	} {
		t.Run(name, func(t *testing.T) {
			isolateConfigDir(t)
			var gotBody map[string]interface{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, http.MethodPatch, r.Method)
				assert.Equal(t, "/-_-api/v1/orgs/acme", r.URL.Path)
				data, _ := io.ReadAll(r.Body)
				require.NoError(t, json.Unmarshal(data, &gotBody))
				_, _ = w.Write([]byte(`{"result":{"name":"acme2","description":"d","projectCount":0,"role":"admin"}}`))
			}))
			defer server.Close()

			out, err := runCLI(t, "", append([]string{"org", "edit", "acme", "--server", server.URL, "--token", "t"}, tc.flags...)...)

			require.NoError(t, err)
			assert.Equal(t, tc.body, gotBody)
			assert.Contains(t, out, "수정")
		})
	}
}

func TestOrgEdit_RequiresAtLeastOneFlag(t *testing.T) {
	isolateConfigDir(t)

	_, err := runCLI(t, "", "org", "edit", "acme", "--server", "http://unused.invalid", "--token", "t")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "--name")
}
