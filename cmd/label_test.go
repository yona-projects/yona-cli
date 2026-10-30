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

func TestLabelList_PrintsTable(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/labels", r.URL.Path)
		_, _ = w.Write([]byte(`{"labels":[{"id":1,"labelName":"bug","labelColor":"#d73a4a","category":"Type","categoryId":3,"isExclusive":false}]}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "label", "list", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "#1")
	assert.Contains(t, out, "bug")
	assert.Contains(t, out, "Type")
}

func TestLabelList_JSONFlagPicksSpecFields(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"labels":[{"id":1,"labelName":"bug","labelColor":"#d73a4a","isExclusive":false}]}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "label", "list", "--server", server.URL, "--token", "t", "--repo", "acme/widgets", "--json", "id,labelName")

	require.NoError(t, err)
	assert.Contains(t, out, `"labelName": "bug"`)
	assert.NotContains(t, out, "labelColor")
}

func TestLabelCreate_SendsLabelsArray(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`[{"status":201,"label":"bug","category":"Type","labelColor":"red","isExclusive":false}]`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "label", "create", "--server", server.URL, "--token", "t", "--repo", "acme/widgets",
		"--name", "bug", "--color", "red", "--category", "Type")

	require.NoError(t, err)
	first := gotBody["labels"].([]interface{})[0].(map[string]interface{})
	assert.Equal(t, "bug", first["labelName"])
	assert.Equal(t, "red", first["labelColor"])
	assert.Equal(t, "Type", first["category"])
	assert.Contains(t, out, "생성됨")
}

func TestLabelCreate_ReportsConflictItem(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`[{"status":409,"label":"bug","reason":"duplicate","message":"이미 있음"}]`))
	}))
	defer server.Close()

	_, err := runCLI(t, "", "label", "create", "--server", server.URL, "--token", "t", "--repo", "acme/widgets",
		"--name", "bug", "--color", "red", "--category", "Type")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "이미 있습니다")
}

func TestLabelEdit_PatchesOnlyGivenFlags(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/labels/2", r.URL.Path)
		assert.Equal(t, http.MethodPatch, r.Method)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		_, _ = w.Write([]byte(`{"result":{"id":2,"labelName":"bug2","labelColor":"red","isExclusive":false}}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "label", "edit", "2", "--server", server.URL, "--token", "t", "--repo", "acme/widgets",
		"--name", "bug2", "--category", "Type")

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"labelName": "bug2", "category": "Type"}, gotBody)
	assert.Contains(t, out, "라벨 #2을(를) 수정했습니다.")
}

func TestLabelEdit_RequiresAtLeastOneField(t *testing.T) {
	isolateConfigDir(t)

	_, err := runCLI(t, "", "label", "edit", "2", "--server", "http://unused.invalid", "--token", "t", "--repo", "acme/widgets")

	require.Error(t, err)
}

func TestLabelDelete_DeletesLabel(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/labels/2", r.URL.Path)
		assert.Equal(t, http.MethodDelete, r.Method)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	out, err := runCLI(t, "", "label", "delete", "2", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "삭제")
}
