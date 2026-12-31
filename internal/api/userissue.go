package api

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// 내 이슈의 구분(`GET /user/issues`의 `filter`)이다. `all`은 담당, 작성, 멘션, 즐겨찾기를
// 합친 것이다.
const (
	MyIssuesAssigned  = "assigned"
	MyIssuesCreated   = "created"
	MyIssuesMentioned = "mentioned"
	MyIssuesFavorite  = "favorite"
	MyIssuesCommented = "commented"
	MyIssuesShared    = "shared"
	MyIssuesAll       = "all"
)

// MyIssueUser는 내 이슈 목록의 사용자(`MyIssueUser`)다.
type MyIssueUser struct {
	ID      *int64 `json:"id,omitempty"`
	LoginID string `json:"loginId,omitempty"`
	Name    string `json:"name,omitempty"`
}

// MyIssueProject는 내 이슈 목록의 프로젝트(`MyIssueProject`)다.
type MyIssueProject struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// MyIssue는 내 이슈 목록의 항목(`MyIssue`)이다. Owner는 프로젝트 소유자이고, 프로젝트는 이름만
// 있다. State는 서버가 주는 값 그대로(`OPEN`, `CLOSED`)이다.
type MyIssue struct {
	Raw
	ID          int64          `json:"id"`
	Number      int64          `json:"number"`
	State       string         `json:"state"`
	Title       string         `json:"title"`
	CreatedDate string         `json:"createdDate"`
	UpdatedDate string         `json:"updatedDate"`
	Author      MyIssueUser    `json:"author"`
	Assignee    *MyIssueUser   `json:"assignee,omitempty"`
	Project     MyIssueProject `json:"project"`
	Owner       string         `json:"owner"`
	RefURL      string         `json:"refUrl"`
}

// ListMyIssues는 `GET /user/issues?filter=`를 호출한다. 토큰 주인의 이슈를 구분별로 최근 수정
// 순서로 돌려주며 응답은 `{"result": [...]}`이다. page는 1부터, perPage는 한 쪽의 개수(`pageNum`,
// 기본 10)이고 0이면 생략한다.
func (c *Client) ListMyIssues(ctx context.Context, filter string, page, perPage int) ([]MyIssue, error) {
	q := url.Values{}
	if filter != "" {
		q.Set("filter", filter)
	}
	if page > 0 {
		q.Set("page", strconv.Itoa(page))
	}
	if perPage > 0 {
		q.Set("pageNum", strconv.Itoa(perPage))
	}
	var out struct {
		Result []MyIssue `json:"result"`
	}
	if err := c.DoJSON(ctx, http.MethodGet, apiPrefix+"/user/issues"+encodeQuery(q), nil, &out); err != nil {
		return nil, err
	}
	return out.Result, nil
}
