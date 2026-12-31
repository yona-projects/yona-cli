package cmd

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAdminBackupExport_WritesToStdoutByDefault(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/admin/export", r.URL.Path)
		_, _ = w.Write([]byte(`{"users":[]}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "admin", "backup", "export", "--server", server.URL, "--token", "t")

	require.NoError(t, err)
	assert.Contains(t, out, `"users":[]`)
}

func TestAdminBackupExport_WritesToFileWithOutputFlag(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"users":[]}`))
	}))
	defer server.Close()

	outputPath := filepath.Join(t.TempDir(), "backup.json")
	out, err := runCLI(t, "", "admin", "backup", "export", "--server", server.URL, "--token", "t", "--output", outputPath)

	require.NoError(t, err)
	assert.Contains(t, out, outputPath)

	data, readErr := os.ReadFile(outputPath)
	require.NoError(t, readErr)
	assert.JSONEq(t, `{"users":[]}`, string(data))
}

func TestAdminBackupExport_ErrorsWhenForbidden(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()

	_, err := runCLI(t, "", "admin", "backup", "export", "--server", server.URL, "--token", "t")

	require.Error(t, err)
}

func TestAdminBackupImport_UploadsFileToAdminImport(t *testing.T) {
	isolateConfigDir(t)
	var receivedPath, receivedContent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedPath = r.URL.Path
		require.NoError(t, r.ParseMultipartForm(1<<20))
		file, _, err := r.FormFile("data")
		require.NoError(t, err)
		defer file.Close()
		data, _ := io.ReadAll(file)
		receivedContent = string(data)
		_, _ = w.Write([]byte(`{"imported":["user","project"],"failed":[]}`))
	}))
	defer server.Close()

	backupFile := filepath.Join(t.TempDir(), "backup.json")
	require.NoError(t, os.WriteFile(backupFile, []byte(`{"a":1}`), 0o600))

	out, err := runCLI(t, "", "admin", "backup", "import", backupFile, "--yes", "--server", server.URL, "--token", "t")

	require.NoError(t, err)
	assert.Equal(t, "/-_-api/v1/admin/import", receivedPath)
	assert.Equal(t, `{"a":1}`, receivedContent)
	assert.Contains(t, out, "복원")
	assert.Contains(t, out, "2개")
}

// 서버는 테이블마다 따로 확정하거나 되돌린다 — 되돌린 테이블이 있으면 오류로 알린다.
func TestAdminBackupImport_ReportsRolledBackTables(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"imported":["user"],"failed":["issue"]}`))
	}))
	defer server.Close()
	backupFile := filepath.Join(t.TempDir(), "backup.json")
	require.NoError(t, os.WriteFile(backupFile, []byte(`{}`), 0o600))

	_, err := runCLI(t, "", "admin", "backup", "import", backupFile, "--yes", "--server", server.URL, "--token", "t")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "issue")
}

func TestAdminBackupImport_ErrorsWhenFileMissing(t *testing.T) {
	isolateConfigDir(t)

	_, err := runCLI(t, "", "admin", "backup", "import", "/no/such/file.json", "--yes", "--server", "http://unused.invalid", "--token", "t")

	require.Error(t, err)
}

func TestAdminWebhookCreate_PostsJSON(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/hooks", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"result":{"id":9,"payloadUrl":"https://example.com/hook","webhookType":"SIMPLE","gitPush":false,"hasSecret":true}}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "admin", "webhook", "create", "--server", server.URL, "--token", "t",
		"--repo", "acme/widgets", "--url", "https://example.com/hook", "--secret", "s3")

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"payloadUrl": "https://example.com/hook", "secret": "s3", "webhookType": "SIMPLE"}, gotBody)
	assert.Contains(t, out, "#9")
	assert.Contains(t, out, "생성했습니다")
}

func TestAdminWebhookCreate_GitPushFlagIsSentOnlyWhenGiven(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"result":{"id":9,"payloadUrl":"u","webhookType":"JSON","gitPush":true,"hasSecret":false}}`))
	}))
	defer server.Close()

	_, err := runCLI(t, "", "admin", "webhook", "create", "--server", server.URL, "--token", "t",
		"--repo", "acme/widgets", "--url", "u", "--type", "JSON", "--git-push")

	require.NoError(t, err)
	assert.Equal(t, true, gotBody["gitPush"])
	assert.Equal(t, "JSON", gotBody["webhookType"])
}

func TestAdminWebhookDelete_CallsDeleteEndpoint(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/hooks/9", r.URL.Path)
		assert.Equal(t, http.MethodDelete, r.Method)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	out, err := runCLI(t, "", "admin", "webhook", "delete", "9", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "삭제했습니다")
}

func TestAdminWebhookList_PrintsWebhooks(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/hooks", r.URL.Path)
		_, _ = w.Write([]byte(`{"result":[{"id":9,"payloadUrl":"http://example.com","webhookType":"SIMPLE","gitPush":false,"hasSecret":false}]}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "admin", "webhook", "list", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "#9")
	assert.Contains(t, out, "http://example.com")
}

// 사용자는 번호가 아니라 로그인 ID로 가리키고 프로젝트 번호를 조회하지 않는다.
func TestAdminPermissionAdd_PostsLoginIDAndRole(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"result":{"loginId":"alice","name":"앨리스","role":"manager"}}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "admin", "permission", "add", "alice", "--role", "manager", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Equal(t, []string{"POST /-_-api/v1/owners/acme/projects/widgets/members"}, requests)
	assert.Equal(t, map[string]interface{}{"loginId": "alice", "role": "manager"}, gotBody)
	assert.Contains(t, out, "alice")
}

func TestAdminPermissionAdd_RejectsUnknownRole(t *testing.T) {
	isolateConfigDir(t)

	_, err := runCLI(t, "", "admin", "permission", "add", "alice", "--role", "owner", "--server", "http://unused.invalid", "--token", "t", "--repo", "acme/widgets")

	require.Error(t, err)
}

func TestAdminPermissionUpdateRole_PatchesRole(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPatch, r.Method)
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/members/alice", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		_, _ = w.Write([]byte(`{"result":{"loginId":"alice","name":"앨리스","role":"member"}}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "admin", "permission", "update-role", "alice", "member", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"role": "member"}, gotBody)
	assert.Contains(t, out, "변경했습니다")
}

func TestAdminPermissionUpdateRole_RejectsUnknownRole(t *testing.T) {
	isolateConfigDir(t)

	_, err := runCLI(t, "", "admin", "permission", "update-role", "alice", "7", "--server", "http://unused.invalid", "--token", "t", "--repo", "acme/widgets")

	require.Error(t, err)
}

func TestAdminPermissionRemove_DeletesMember(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodDelete, r.Method)
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/members/alice", r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	out, err := runCLI(t, "", "admin", "permission", "remove", "alice", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "제거했습니다")
}

func TestAdminPermissionList_PrintsMembers(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/members", r.URL.Path)
		_, _ = w.Write([]byte(`{"members":[{"loginId":"alice","name":"앨리스","role":"manager"}]}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "admin", "permission", "list", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "alice")
	assert.Contains(t, out, "manager")
}
