package cmd

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 명세(`UserStatusResponse`)와 같은 모양의 응답이다. 이전 서버의 repositoryActivity는
// notifications로 바뀌었다.
func TestStatus_PrintsAllSections(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/user/status", r.URL.Path)
		_, _ = w.Write([]byte(`{
			"assignedIssues": {"openCount": 2, "closedCount": 1, "items": [` + issueSummaryJSON(1, "담당 이슈", "open") + `]},
			"assignedPullRequests": {"openCount": 1, "closedCount": 0, "items": [` + prJSON(5, "담당 PR", "open") + `]},
			"reviewRequests": {"openCount": 1, "closedCount": 0, "items": [` + prJSON(6, "리뷰요청 PR", "open") + `]},
			"mentionedIssues": {"openCount": 0, "closedCount": 0, "items": []},
			"notifications": [{"id": 1, "type": "NEW_ISSUE", "title": "새 이슈가 등록되었습니다.", "url": null, "createdAt": "x", "sender": null}]
		}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "status", "--server", server.URL, "--token", "t")

	require.NoError(t, err)
	assert.Contains(t, out, "담당 이슈 (Assigned Issues) (열림 2 / 닫힘 1)")
	assert.Contains(t, out, "#1")
	assert.Contains(t, out, "acme/widgets#5")
	assert.Contains(t, out, "담당 PR")
	assert.Contains(t, out, "리뷰요청 PR")
	assert.Contains(t, out, "(없음)")
	assert.Contains(t, out, "[NEW_ISSUE]")
	assert.Contains(t, out, "새 이슈가 등록되었습니다.")
}

func TestStatus_JSONFlagSelectsFields(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"assignedIssues": {"openCount": 3, "closedCount": 0, "items": []},
			"assignedPullRequests": {"openCount": 0, "closedCount": 0, "items": []},
			"reviewRequests": {"openCount": 0, "closedCount": 0, "items": []},
			"mentionedIssues": {"openCount": 0, "closedCount": 0, "items": []},
			"notifications": []
		}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "status", "--server", server.URL, "--token", "t", "--json", "assignedIssues")

	require.NoError(t, err)
	assert.Contains(t, out, "\"openCount\": 3")
	assert.NotContains(t, out, "reviewRequests")
}
