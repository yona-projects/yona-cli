package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 명세(`MyIssueList`/`MyIssue`)와 같은 모양의 응답이다.
func TestListMyIssues_SendsFilterAndDecodesResult(t *testing.T) {
	var gotQuery map[string][]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/user/issues", r.URL.Path)
		gotQuery = r.URL.Query()
		_, _ = w.Write([]byte(`{"result":[{"id":11,"number":1,"state":"OPEN","title":"버그",
			"createdDate":"a","updatedDate":"b","author":{"id":1,"loginId":"alice","name":"앨리스"},
			"assignee":null,"project":{"id":5,"name":"widgets"},"owner":"acme","refUrl":"http://x/acme/widgets/issue/1"}]}`))
	}))
	defer server.Close()

	issues, err := NewClient(server.URL, "t").ListMyIssues(context.Background(), MyIssuesMentioned, 2, 20)

	require.NoError(t, err)
	assert.Equal(t, []string{"mentioned"}, gotQuery["filter"])
	assert.Equal(t, []string{"2"}, gotQuery["page"])
	assert.Equal(t, []string{"20"}, gotQuery["pageNum"])
	require.Len(t, issues, 1)
	assert.Equal(t, "acme", issues[0].Owner)
	assert.Equal(t, "widgets", issues[0].Project.Name)
	assert.Nil(t, issues[0].Assignee)
}

func TestListMyIssues_OmitsUnsetOptions(t *testing.T) {
	var gotRaw string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRaw = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"result":[]}`))
	}))
	defer server.Close()

	_, err := NewClient(server.URL, "t").ListMyIssues(context.Background(), "assigned", 1, 0)

	require.NoError(t, err)
	assert.Equal(t, "filter=assigned&page=1", gotRaw)
}
