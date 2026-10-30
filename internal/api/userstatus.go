package api

import (
	"context"
	"net/http"
)

// IssueStatusSection은 `GET /user/status`의 이슈 구역(`StatusIssueSection`)이다. 열림과 닫힘
// 수는 읽을 수 있는 것만 센 값이고 Items는 열린 항목이다.
type IssueStatusSection struct {
	OpenCount   int            `json:"openCount"`
	ClosedCount int            `json:"closedCount"`
	Items       []IssueSummary `json:"items"`
}

// PullRequestStatusSection은 풀 리퀘스트 구역(`StatusPullRequestSection`)이다. 닫힘 수에는
// 병합된 것도 들어간다.
type PullRequestStatusSection struct {
	OpenCount   int           `json:"openCount"`
	ClosedCount int           `json:"closedCount"`
	Items       []PullRequest `json:"items"`
}

// StatusNotification은 최근 알림 한 건(`StatusNotification`)이다. 이전 서버의 저장소 활동
// (`repositoryActivity`)을 대신한다.
type StatusNotification struct {
	ID        int64        `json:"id"`
	Type      string       `json:"type,omitempty"`
	Title     string       `json:"title,omitempty"`
	URL       string       `json:"url,omitempty"`
	CreatedAt string       `json:"createdAt,omitempty"`
	Sender    *UserSummary `json:"sender,omitempty"`
}

// UserStatus는 `GET /user/status`의 응답 `UserStatusResponse`다("gh status" 대응): 담당 이슈,
// 담당 풀 리퀘스트, 리뷰 요청, 멘션된 이슈, 최근 알림 10건.
type UserStatus struct {
	AssignedIssues       IssueStatusSection       `json:"assignedIssues"`
	AssignedPullRequests PullRequestStatusSection `json:"assignedPullRequests"`
	ReviewRequests       PullRequestStatusSection `json:"reviewRequests"`
	MentionedIssues      IssueStatusSection       `json:"mentionedIssues"`
	Notifications        []StatusNotification     `json:"notifications"`
}

// GetUserStatus는 `GET /user/status`를 호출한다. 비공개 프로젝트까지 걸리므로 `repo` 범위가
// 필요하다.
func (c *Client) GetUserStatus(ctx context.Context) (*UserStatus, error) {
	var out UserStatus
	if err := c.DoJSON(ctx, http.MethodGet, apiPrefix+"/user/status", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
