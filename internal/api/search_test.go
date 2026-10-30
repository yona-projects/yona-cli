package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 명세(`SearchResponse`)와 같은 모양의 응답이다. counts는 CLI가 쓰지 않아도 함께 온다.
const searchIssueJSON = `{"keyword":"버그","searchType":"issue",
 "counts":{"users":0,"projects":0,"issues":1,"posts":0,"milestones":0,"issueComments":0,"postComments":0,"reviews":0},
 "items":[{"number":3,"title":"버그 수정","url":"/acme/widgets/issue/3","snippets":["..버그.."],"project":"acme/widgets",
   "author":{"loginId":"alice","name":"앨리스"},"createdAt":"2026-10-30"}],"page":1,"totalPages":1}`

func TestSearchIssues_SendsSearchTypeKeywordAndPageNum(t *testing.T) {
	var gotPath string
	var gotQuery map[string][]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.Query()
		_, _ = w.Write([]byte(searchIssueJSON))
	}))
	defer server.Close()

	page, err := NewClient(server.URL, "t").SearchIssues(context.Background(), "버그", 2)

	require.NoError(t, err)
	assert.Equal(t, "/-_-api/v1/search", gotPath)
	assert.Equal(t, []string{"issue"}, gotQuery["searchType"])
	assert.Equal(t, []string{"버그"}, gotQuery["keyword"])
	assert.Equal(t, []string{"2"}, gotQuery["pageNum"])
	require.Len(t, page.Items, 1)
	assert.EqualValues(t, 3, *page.Items[0].Number)
	assert.Equal(t, "acme/widgets", page.Items[0].Project)
	assert.Equal(t, "alice", page.Items[0].Author.LoginID)
}

func TestSearchProjects_SendsProjectSearchType(t *testing.T) {
	var gotQuery map[string][]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		_, _ = w.Write([]byte(`{"keyword":"w","searchType":"project","items":[{"owner":"acme","name":"widgets","overview":"설명","createdAt":"x"}],"page":1,"totalPages":1}`))
	}))
	defer server.Close()

	page, err := NewClient(server.URL, "t").SearchProjects(context.Background(), "w", 0)

	require.NoError(t, err)
	assert.Equal(t, []string{"project"}, gotQuery["searchType"])
	assert.NotContains(t, gotQuery, "pageNum")
	assert.Equal(t, "acme", page.Items[0].Owner)
}

func TestSearchPullRequests_UsesDedicatedPathWithKeywordAndState(t *testing.T) {
	var gotPath string
	var gotQuery map[string][]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.Query()
		_, _ = w.Write([]byte(`{"page":1,"pageSize":20,"totalPages":1,"totalCount":1,"keyword":"버그","state":"all","items":[` + prDetailJSON + `]}`))
	}))
	defer server.Close()

	page, err := NewClient(server.URL, "t").SearchPullRequests(context.Background(), "버그", "ALL", 3)

	require.NoError(t, err)
	assert.Equal(t, "/-_-api/v1/search/pullrequests", gotPath)
	assert.Equal(t, []string{"버그"}, gotQuery["keyword"])
	assert.Equal(t, []string{"all"}, gotQuery["state"])
	assert.Equal(t, []string{"3"}, gotQuery["pageNum"])
	require.Len(t, page.Items, 1)
	assert.Equal(t, "acme", page.Items[0].ToProject.Owner)
}
