package cmd

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSearchIssues_PrintsResults(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/search", r.URL.Path)
		assert.Equal(t, "issue", r.URL.Query().Get("searchType"))
		assert.Equal(t, "버그", r.URL.Query().Get("keyword"))
		_, _ = w.Write([]byte(`{"keyword":"버그","searchType":"issue","items":[{"number":1,"title":"버그 수정","project":"acme/widgets","url":"u"}],"page":1,"totalPages":1}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "search", "issues", "버그", "--server", server.URL, "--token", "t")

	require.NoError(t, err)
	assert.Contains(t, out, "acme/widgets#1")
	assert.Contains(t, out, "버그 수정")
}

func TestSearchIssues_PassesPageAsPageNum(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "3", r.URL.Query().Get("pageNum"))
		_, _ = w.Write([]byte(`{"keyword":"x","searchType":"issue","items":[],"page":3,"totalPages":3}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "search", "issues", "x", "--page", "3", "--server", server.URL, "--token", "t")

	require.NoError(t, err)
	assert.Contains(t, out, "검색 결과가 없습니다")
}

func TestSearchProjects_PrintsResults(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/search", r.URL.Path)
		assert.Equal(t, "project", r.URL.Query().Get("searchType"))
		_, _ = w.Write([]byte(`{"keyword":"widgets","searchType":"project","items":[{"owner":"acme","name":"widgets","overview":"설명"}],"page":1,"totalPages":1}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "search", "projects", "widgets", "--server", server.URL, "--token", "t")

	require.NoError(t, err)
	assert.Contains(t, out, "acme/widgets")
}

// 풀 리퀘스트는 전용 경로 GET /search/pullrequests?keyword=를 쓴다.
func TestSearchPullRequests_UsesDedicatedPath(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/search/pullrequests", r.URL.Path)
		assert.Equal(t, "버그", r.URL.Query().Get("keyword"))
		assert.Equal(t, "open", r.URL.Query().Get("state"))
		_, _ = w.Write([]byte(`{"page":1,"pageSize":20,"totalPages":1,"totalCount":1,"keyword":"버그","state":"open","items":[` + prJSON(3, "버그 수정 PR", "open") + `]}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "search", "prs", "버그", "--state", "open", "--server", server.URL, "--token", "t")

	require.NoError(t, err)
	assert.Contains(t, out, "acme/widgets#3")
	assert.Contains(t, out, "버그 수정 PR")
}
