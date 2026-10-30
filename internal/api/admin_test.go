package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExportBackup_DownloadsRawJSONFromAdminExport(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/admin/export", r.URL.Path)
		_, _ = w.Write([]byte(`{"users":[]}`))
	}))
	defer server.Close()

	data, err := NewClient(server.URL, "t").ExportBackup(context.Background())

	require.NoError(t, err)
	assert.JSONEq(t, `{"users":[]}`, string(data))
}

func TestExportBackup_ReturnsAPIErrorWhenNotAdmin(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"사이트 관리자만 쓸 수 있습니다"}`))
	}))
	defer server.Close()

	_, err := NewClient(server.URL, "t").ExportBackup(context.Background())

	require.Error(t, err)
	var apiErr *APIError
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, http.StatusForbidden, apiErr.StatusCode)
	assert.Contains(t, err.Error(), "사이트 관리자만")
}

func TestImportBackup_UploadsDataPartAndDecodesResult(t *testing.T) {
	var receivedContent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/-_-api/v1/admin/import", r.URL.Path)
		require.NoError(t, r.ParseMultipartForm(1<<20))
		file, _, err := r.FormFile("data")
		require.NoError(t, err)
		defer file.Close()
		data, _ := io.ReadAll(file)
		receivedContent = string(data)
		_, _ = w.Write([]byte(`{"imported":["user","project"],"failed":["issue"]}`))
	}))
	defer server.Close()

	result, err := NewClient(server.URL, "t").ImportBackup(context.Background(), "backup.json", strings.NewReader(`{"a":1}`))

	require.NoError(t, err)
	assert.Equal(t, `{"a":1}`, receivedContent)
	assert.Equal(t, []string{"user", "project"}, result.Imported)
	assert.Equal(t, []string{"issue"}, result.Failed)
}

func TestListWebhooks_DecodesResultArray(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/hooks", r.URL.Path)
		_, _ = w.Write([]byte(`{"result":[{"id":9,"payloadUrl":"http://example.com","webhookType":"SIMPLE","gitPush":true,"hasSecret":true,"createdAt":null}]}`))
	}))
	defer server.Close()

	hooks, err := NewClient(server.URL, "t").ListWebhooks(context.Background(), "acme", "widgets")

	require.NoError(t, err)
	require.Len(t, hooks, 1)
	assert.EqualValues(t, 9, hooks[0].ID)
	assert.True(t, hooks[0].HasSecret)
}

func TestCreateWebhook_PostsJSONAndUnwrapsResult(t *testing.T) {
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/hooks", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"result":{"id":9,"payloadUrl":"http://example.com","webhookType":"SIMPLE","gitPush":false,"hasSecret":false}}`))
	}))
	defer server.Close()

	push := false
	hook, err := NewClient(server.URL, "t").CreateWebhook(context.Background(), "acme", "widgets",
		CreateWebhookRequest{PayloadURL: "http://example.com", WebhookType: "SIMPLE", GitPush: &push})

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"payloadUrl": "http://example.com", "webhookType": "SIMPLE", "gitPush": false}, gotBody)
	assert.EqualValues(t, 9, hook.ID)
}

func TestDeleteWebhook_DeletesHookIDPath(t *testing.T) {
	var gotMethod, gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	err := NewClient(server.URL, "t").DeleteWebhook(context.Background(), "acme", "widgets", 9)

	require.NoError(t, err)
	assert.Equal(t, http.MethodDelete, gotMethod)
	assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/hooks/9", gotPath)
}

func TestListProjectMembers_DecodesMembersWrapper(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/members", r.URL.Path)
		_, _ = w.Write([]byte(`{"members":[{"loginId":"alice","name":"앨리스","role":"manager"}]}`))
	}))
	defer server.Close()

	members, err := NewClient(server.URL, "t").ListProjectMembers(context.Background(), "acme", "widgets")

	require.NoError(t, err)
	require.Len(t, members, 1)
	assert.Equal(t, "manager", members[0].Role)
}

func TestAddProjectMember_PostsLoginIDAndRole(t *testing.T) {
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/members", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"result":{"loginId":"alice","name":"앨리스","role":"manager"}}`))
	}))
	defer server.Close()

	member, err := NewClient(server.URL, "t").AddProjectMember(context.Background(), "acme", "widgets", "alice", RoleManager)

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"loginId": "alice", "role": "manager"}, gotBody)
	assert.Equal(t, "alice", member.LoginID)
}

func TestUpdateProjectMemberRole_PatchesRole(t *testing.T) {
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPatch, r.Method)
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/members/alice", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		_, _ = w.Write([]byte(`{"result":{"loginId":"alice","name":"앨리스","role":"member"}}`))
	}))
	defer server.Close()

	member, err := NewClient(server.URL, "t").UpdateProjectMemberRole(context.Background(), "acme", "widgets", "alice", RoleMember)

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"role": "member"}, gotBody)
	assert.Equal(t, "member", member.Role)
}

func TestRemoveProjectMember_DeletesMemberPath(t *testing.T) {
	var gotMethod, gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	err := NewClient(server.URL, "t").RemoveProjectMember(context.Background(), "acme", "widgets", "alice")

	require.NoError(t, err)
	assert.Equal(t, http.MethodDelete, gotMethod)
	assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/members/alice", gotPath)
}
