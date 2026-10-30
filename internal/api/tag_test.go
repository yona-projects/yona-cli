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

func TestListTags_DecodesTagsWrapper(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/tags", r.URL.Path)
		_, _ = w.Write([]byte(`{"tags":[
			{"name":"v2.0","annotated":true,"message":"릴리즈","tagger":{"name":"bob","date":"2026-10-30"},"commit":{"id":"def456","date":"2026-10-29"}},
			{"name":"v1.0","annotated":false,"commit":{"id":"abc123"}}]}`))
	}))
	defer server.Close()

	tags, err := NewClient(server.URL, "t").ListTags(context.Background(), "acme", "widgets")

	require.NoError(t, err)
	require.Len(t, tags, 2)
	assert.True(t, tags[0].Annotated)
	assert.Equal(t, "bob", tags[0].Tagger.Name)
	assert.Equal(t, "abc123", tags[1].Commit.ID)
	assert.Nil(t, tags[1].Tagger)
}

func TestCreateTag_PostsBodyAndUnwrapsResult(t *testing.T) {
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"result":{"name":"v1.0","annotated":false,"commit":{"id":"abc123"}}}`))
	}))
	defer server.Close()

	tag, err := NewClient(server.URL, "t").CreateTag(context.Background(), "acme", "widgets", CreateTagRequest{Name: "v1.0"})

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"name": "v1.0"}, gotBody)
	assert.Equal(t, "abc123", tag.Commit.ID)
}

func TestDeleteTag_KeepsSlashInTagName(t *testing.T) {
	var gotMethod, gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.EscapedPath()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	err := NewClient(server.URL, "t").DeleteTag(context.Background(), "acme", "widgets", "release/1.0 rc")

	require.NoError(t, err)
	assert.Equal(t, http.MethodDelete, gotMethod)
	assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/tags/release/1.0%20rc", gotPath)
}
