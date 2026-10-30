package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 명세(`UserStatusResponse`)와 같은 모양의 응답이다. 최근 알림은 notifications로 온다.
func TestGetUserStatus_RequestsCorrectPathAndParsesResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/user/status", r.URL.Path)
		_, _ = w.Write([]byte(`{
			"assignedIssues": {"openCount": 2, "closedCount": 1, "items": [
				{"number":1,"id":11,"title":"담당 이슈","state":"open","author":{"loginId":"a","name":"a"},"assignees":[],"labels":[],
				 "milestone":null,"createdAt":"x","updatedAt":"y","dueDate":null,"numOfComments":0,"url":"u"}]},
			"assignedPullRequests": {"openCount": 1, "closedCount": 0, "items": [` + prDetailJSON + `]},
			"reviewRequests": {"openCount": 1, "closedCount": 0, "items": [` + prDetailJSON + `]},
			"mentionedIssues": {"openCount": 0, "closedCount": 0, "items": []},
			"notifications": [{"id": 1, "type": "NEW_ISSUE", "title": "새 이슈가 등록되었습니다.", "url": null, "createdAt": "z", "sender": {"loginId":"a","name":"a"}}]
		}`))
	}))
	defer server.Close()

	status, err := NewClient(server.URL, "t").GetUserStatus(context.Background())

	require.NoError(t, err)
	assert.Equal(t, 2, status.AssignedIssues.OpenCount)
	require.Len(t, status.AssignedIssues.Items, 1)
	assert.Equal(t, "담당 이슈", status.AssignedIssues.Items[0].Title)
	require.Len(t, status.AssignedPullRequests.Items, 1)
	assert.Equal(t, "기능", status.AssignedPullRequests.Items[0].Title)
	assert.Equal(t, 1, status.ReviewRequests.OpenCount)
	assert.Empty(t, status.MentionedIssues.Items)
	require.Len(t, status.Notifications, 1)
	assert.Equal(t, "NEW_ISSUE", status.Notifications[0].Type)
	assert.Equal(t, "a", status.Notifications[0].Sender.LoginID)
}
