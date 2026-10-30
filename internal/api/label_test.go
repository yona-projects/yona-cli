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

// 명세(`LabelListResponse`/`LabelDetail`)와 같은 모양의 목록 응답.
const labelListJSON = `{"labels":[
 {"id":1,"labelName":"bug","labelColor":"#d73a4a","category":"Type","categoryId":10,"isExclusive":false},
 {"id":2,"labelName":"urgent","labelColor":"#ff0000","category":null,"isExclusive":true}]}`

func TestListLabels_RequestsSpecPathAndDecodesLabelsWrapper(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/labels", r.URL.Path)
		assert.Equal(t, "token t", r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(labelListJSON))
	}))
	defer server.Close()

	labels, err := NewClient(server.URL, "t").ListLabels(context.Background(), "acme", "widgets")

	require.NoError(t, err)
	require.Len(t, labels, 2)
	assert.Equal(t, "bug", labels[0].Name)
	assert.Equal(t, "Type", labels[0].CategoryName())
	assert.Equal(t, "", labels[1].CategoryName())
	assert.True(t, labels[1].IsExclusive)
}

func TestCreateLabels_PostsLabelsArrayAndDecodesItems(t *testing.T) {
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/labels", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`[{"status":201,"label":"bug","category":"Type","labelColor":"#d73a4a","isExclusive":false},
			{"status":409,"label":"dup","reason":"already exists","message":"이미 있음"}]`))
	}))
	defer server.Close()

	items, err := NewClient(server.URL, "t").CreateLabels(context.Background(), "acme", "widgets", CreateLabelRequest{
		Labels: []LabelByName{{Name: "bug", Color: "#d73a4a", Category: "Type"}},
	})

	require.NoError(t, err)
	labels := gotBody["labels"].([]interface{})
	require.Len(t, labels, 1)
	first := labels[0].(map[string]interface{})
	assert.Equal(t, "bug", first["labelName"])
	assert.Equal(t, "#d73a4a", first["labelColor"])
	assert.Equal(t, "Type", first["category"])
	require.Len(t, items, 2)
	assert.Equal(t, 201, items[0].Status)
	assert.Equal(t, 409, items[1].Status)
	assert.Equal(t, "이미 있음", items[1].Message)
}

func TestUpdateLabel_PatchesOnlyGivenFieldsAndUnwrapsResult(t *testing.T) {
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPatch, r.Method)
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/labels/2", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		_, _ = w.Write([]byte(`{"result":{"id":2,"labelName":"bug2","labelColor":"#000","category":"Type","categoryId":10,"isExclusive":false}}`))
	}))
	defer server.Close()

	name := "bug2"
	label, err := NewClient(server.URL, "t").UpdateLabel(context.Background(), "acme", "widgets", 2, UpdateLabelRequest{Name: &name})

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"labelName": "bug2"}, gotBody, "보내지 않은 항목은 본문에 없어야 한다")
	assert.EqualValues(t, 2, label.ID)
	assert.Equal(t, "bug2", label.Name)
}

func TestDeleteLabel_SendsDeleteAndAccepts204(t *testing.T) {
	var gotMethod, gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	err := NewClient(server.URL, "t").DeleteLabel(context.Background(), "acme", "widgets", 2)

	require.NoError(t, err)
	assert.Equal(t, http.MethodDelete, gotMethod)
	assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/labels/2", gotPath)
}

func TestResolveLabelIDs_MapsNamesToIDsAndFailsOnUnknown(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(labelListJSON))
	}))
	defer server.Close()
	client := NewClient(server.URL, "t")

	ids, err := client.ResolveLabelIDs(context.Background(), "acme", "widgets", []string{"urgent", "bug"})
	require.NoError(t, err)
	assert.Equal(t, []int64{2, 1}, ids)

	_, err = client.ResolveLabelIDs(context.Background(), "acme", "widgets", []string{"nope"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "nope")
}

func TestProjectPath_EscapesSegments(t *testing.T) {
	assert.Equal(t, "/-_-api/v1/owners/a%20b/projects/c%2Fd", projectPath("a b", "c/d"))
}
