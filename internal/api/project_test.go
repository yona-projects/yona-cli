package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 명세(`ProjectDetail`)와 같은 모양의 프로젝트 한 건.
const projectDetailJSON = `{"id":7,"owner":"acme","name":"widgets","overview":"설명","vcs":"GIT","scope":"PUBLIC",
 "createdAt":"2026-10-30","url":"http://x/acme/widgets","originalProject":{"owner":"up","name":"widgets"},
 "organization":"acme","menus":{"code":true,"issue":true,"pullRequest":false,"review":true,"milestone":true,"board":true}}`

func TestListProjects_DecodesProjectsWrapper(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/owners/acme/projects", r.URL.Path)
		_, _ = w.Write([]byte(`{"projects":[` + projectDetailJSON + `]}`))
	}))
	defer server.Close()

	projects, err := NewClient(server.URL, "t").ListProjects(context.Background(), "acme")

	require.NoError(t, err)
	require.Len(t, projects, 1)
	assert.Equal(t, "widgets", projects[0].Name)
	assert.Equal(t, "PUBLIC", projects[0].Scope)
	assert.False(t, projects[0].Menus.PullRequest)
	assert.Equal(t, "up", projects[0].OriginalProject.Owner)
}

func TestGetProject_DecodesUnwrappedDetail(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets", r.URL.Path)
		_, _ = w.Write([]byte(projectDetailJSON))
	}))
	defer server.Close()

	p, err := NewClient(server.URL, "t").GetProject(context.Background(), "acme", "widgets")

	require.NoError(t, err)
	assert.EqualValues(t, 7, p.ID)
	assert.Equal(t, "설명", p.Overview)
}

func TestCreateUserProject_PostsToUserProjects(t *testing.T) {
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/-_-api/v1/user/projects", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"result":` + projectDetailJSON + `}`))
	}))
	defer server.Close()

	p, err := NewClient(server.URL, "t").CreateUserProject(context.Background(), CreateProjectRequest{Name: "widgets", Description: "d", Scope: "PRIVATE", VCS: "GIT"})

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"name": "widgets", "description": "d", "scope": "PRIVATE", "vcs": "GIT"}, gotBody)
	assert.Equal(t, "widgets", p.Name)
}

func TestCreateOrgProject_PostsToOrgProjects(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/orgs/acme/projects", r.URL.Path)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"result":` + projectDetailJSON + `}`))
	}))
	defer server.Close()

	p, err := NewClient(server.URL, "t").CreateOrgProject(context.Background(), "acme", CreateProjectRequest{Name: "widgets"})

	require.NoError(t, err)
	assert.Equal(t, "acme", p.Owner)
}

func TestForkProject_PostsToForks(t *testing.T) {
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/forks", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"result":{"id":8,"owner":"bob","name":"widgets","url":"u","menus":{}}}`))
	}))
	defer server.Close()

	p, err := NewClient(server.URL, "t").ForkProject(context.Background(), "acme", "widgets", ForkProjectRequest{Owner: "bob"})

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"owner": "bob"}, gotBody)
	assert.Equal(t, "bob", p.Owner)
}

func TestUpdateProject_PatchesOnlyGivenFields(t *testing.T) {
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPatch, r.Method)
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		_, _ = w.Write([]byte(`{"result":` + projectDetailJSON + `}`))
	}))
	defer server.Close()

	branch := "develop"
	_, err := NewClient(server.URL, "t").UpdateProject(context.Background(), "acme", "widgets", UpdateProjectRequest{DefaultBranch: &branch})

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"defaultBranch": "develop"}, gotBody)
}

func TestDeleteProject_SendsDeleteAndAccepts204(t *testing.T) {
	var gotMethod, gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	err := NewClient(server.URL, "t").DeleteProject(context.Background(), "acme", "widgets")

	require.NoError(t, err)
	assert.Equal(t, http.MethodDelete, gotMethod)
	assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets", gotPath)
}
