package cmd

import (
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
