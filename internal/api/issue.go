package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// UserBrief는 서버의 `UserBrief`(로그인 ID, 이름, 이메일)다.
type UserBrief struct {
	LoginID string `json:"loginId"`
	Name    string `json:"name"`
	Email   string `json:"email,omitempty"`
}

// LabelBrief는 서버의 `LabelBrief`(이슈에 붙은 라벨의 이름, 색, 분류)다. 번호가 없으므로 라벨
// 번호가 필요하면 ListLabels로 이름을 찾는다.
type LabelBrief struct {
	Name     string  `json:"labelName"`
	Color    string  `json:"labelColor"`
	Category *string `json:"category,omitempty"`
}

// CommentNode는 서버의 `CommentNode`(댓글)다. 한 줄 댓글은 부모 댓글의 ChildComments에 묶인다.
type CommentNode struct {
	ID            int64                    `json:"id"`
	Type          string                   `json:"type"`
	Author        UserBrief                `json:"author"`
	CreatedAt     string                   `json:"createdAt"`
	Body          string                   `json:"body"`
	Attachments   []map[string]interface{} `json:"attachments,omitempty"`
	ChildComments []CommentNode            `json:"childComments,omitempty"`
}

// IssueDetail은 서버의 `IssueDetail`(이슈 한 건)이다. 한 건 조회와 수정, 댓글, 옮기기 응답이
// `{"result": IssueDetail}` 껍데기에 담겨 온다. State는 `OPEN` 또는 `CLOSED`(대문자)이다. 첨부와
// 이벤트는 CLI가 해석하지 않아 느슨하게 받는다.
type IssueDetail struct {
	Number         int64                    `json:"number"`
	ID             int64                    `json:"id"`
	Title          string                   `json:"title"`
	Type           string                   `json:"type"`
	Author         UserBrief                `json:"author"`
	CreatedAt      string                   `json:"createdAt"`
	UpdatedAt      string                   `json:"updatedAt"`
	Body           string                   `json:"body"`
	Owner          string                   `json:"owner"`
	ProjectName    string                   `json:"projectName"`
	Assignees      []UserBrief              `json:"assignees"`
	State          string                   `json:"state"`
	Labels         []LabelBrief             `json:"labels"`
	MilestoneID    *int64                   `json:"milestoneId,omitempty"`
	MilestoneTitle string                   `json:"milestoneTitle,omitempty"`
	DueDate        string                   `json:"dueDate,omitempty"`
	RefURL         string                   `json:"refUrl"`
	Attachments    []map[string]interface{} `json:"attachments"`
	Comments       []CommentNode            `json:"comments"`
	Events         []map[string]interface{} `json:"events"`
}

// issueResult는 `{"result": IssueDetail}` 껍데기다.
type issueResult struct {
	Result IssueDetail `json:"result"`
}

// MilestoneRef는 마일스톤 번호와 제목(`MilestoneRef`)이다.
type MilestoneRef struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

// IssueSummary는 이슈 목록의 항목(`IssueSummary`)이다. 본문과 댓글은 담지 않는다. 목록의
// State는 `open` 또는 `closed`(소문자)로, 한 건 조회의 대문자와 다르다.
type IssueSummary struct {
	Number        int64          `json:"number"`
	ID            int64          `json:"id"`
	Title         string         `json:"title"`
	State         string         `json:"state"`
	Author        UserSummary    `json:"author"`
	Assignees     []UserSummary  `json:"assignees"`
	Labels        []LabelSummary `json:"labels"`
	Milestone     *MilestoneRef  `json:"milestone"`
	CreatedAt     string         `json:"createdAt"`
	UpdatedAt     string         `json:"updatedAt"`
	DueDate       string         `json:"dueDate,omitempty"`
	NumOfComments int            `json:"numOfComments"`
	URL           string         `json:"url"`
	// ClosedAt은 이슈를 닫은 시각(UTC)이다. 목록 조회에서만 오며 열린 이슈는 nil이다(서버의 Magpie 연동, X-23).
	ClosedAt *string `json:"closedAt"`
	// AuthorFirstTime은 작성자가 이 프로젝트에 낸 첫 이슈나 풀 리퀘스트인지이다. 목록 조회에서만 오고 모르면 nil이다.
	AuthorFirstTime *bool `json:"authorFirstTime"`
}

// IssuePage는 이슈 목록(`IssueListResponse`)이다. 쪽 번호는 1부터이다.
type IssuePage struct {
	Page       int            `json:"page"`
	PageSize   int            `json:"pageSize"`
	TotalPages int            `json:"totalPages"`
	TotalCount int64          `json:"totalCount"`
	Items      []IssueSummary `json:"items"`
}

// IssueListOptions는 `GET $P/issues`의 선택 쿼리다. 비어 있는(또는 0인) 값은 생략하고 서버
// 기본값에 맡긴다.
//   - State: `open`, `closed`, `all`
//   - Assignee, Author: 로그인 ID
//   - LabelIDs: 모두 가진 이슈만 찾는다(서버가 이름이 아니라 번호를 받는다)
//   - Page: 1부터, Limit: 한 쪽의 개수(`pageSize`, 1에서 100)
type IssueListOptions struct {
	State    string
	Assignee string
	Author   string
	LabelIDs []int64
	Page     int
	Limit    int
	// CreatedSince는 이 시각 이상에 만든 이슈만, CreatedUntil은 이 시각 미만에 만든 이슈만 찾는다.
	// `2026-02-01`(UTC 0시) 또는 ISO-8601이다.
	CreatedSince string
	CreatedUntil string
}

func issuesBasePath(owner, project string) string {
	return projectPath(owner, project) + "/issues"
}

func issuePath(owner, project string, number int64) string {
	return issuesBasePath(owner, project) + "/" + strconv.FormatInt(number, 10)
}

// ListIssues는 `GET $P/issues`를 호출한다.
func (c *Client) ListIssues(ctx context.Context, owner, project string, opts IssueListOptions) (*IssuePage, error) {
	q := url.Values{}
	if opts.State != "" {
		q.Set("state", strings.ToLower(opts.State))
	}
	if opts.Assignee != "" {
		q.Set("assignee", opts.Assignee)
	}
	if opts.Author != "" {
		q.Set("author", opts.Author)
	}
	if len(opts.LabelIDs) > 0 {
		q.Set("labelIds", joinInt64s(opts.LabelIDs))
	}
	if opts.Page > 0 {
		q.Set("page", strconv.Itoa(opts.Page))
	}
	if opts.Limit > 0 {
		q.Set("pageSize", strconv.Itoa(opts.Limit))
	}
	if opts.CreatedSince != "" {
		q.Set("createdSince", opts.CreatedSince)
	}
	if opts.CreatedUntil != "" {
		q.Set("createdUntil", opts.CreatedUntil)
	}
	var out IssuePage
	if err := c.DoJSON(ctx, http.MethodGet, issuesBasePath(owner, project)+encodeQuery(q), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetIssue는 `GET $P/issues/{number}`를 호출하고 `result`를 돌려준다.
func (c *Client) GetIssue(ctx context.Context, owner, project string, number int64) (*IssueDetail, error) {
	var out issueResult
	// 서버는 비어 있는 목록의 항목을 빼므로, 목록처럼 빈 배열이 되게 한다
	out.Result.Assignees, out.Result.Labels = []UserBrief{}, []LabelBrief{}
	out.Result.Comments, out.Result.Attachments, out.Result.Events = []CommentNode{}, []map[string]interface{}{}, []map[string]interface{}{}
	if err := c.DoJSON(ctx, http.MethodGet, issuePath(owner, project, number), nil, &out); err != nil {
		return nil, err
	}
	return &out.Result, nil
}

// CreateIssueItem은 만들 이슈 한 건(`IssueCreateItem`) 중 이 CLI가 쓰는 항목이다. 담당자와 라벨은
// 서버가 이메일과 라벨 이름·색·분류로 받아 로그인 ID와 맞지 않으므로, 만든 뒤 UpdateIssue로 붙인다.
type CreateIssueItem struct {
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
	// CreatedAt은 만든 시각이다(`yyyy-MM-dd a hh:mm:ss Z`, 영어 AM/PM). 지금 서버는 이 값이 없으면 지금 시각으로 채우지만, 예전 서버는
	// 비워 두어 기간 조건(`createdSince`)에 걸리지 않으므로 [Client.CreateIssue]가 채운다.
	CreatedAt string `json:"createdAt,omitempty"`
}

// CreateIssuesRequest는 `POST $P/issues`의 본문 `IssuesCreateRequest`다. 서버는 이슈를 배열
// (`{"issues": [...]}`)로 받는다.
type CreateIssuesRequest struct {
	Issues []CreateIssueItem `json:"issues"`
	// SendNotification이 참이면 지켜보는 사람과 본문에서 부른 사람에게 알린다. 서버의 기본은 가져오기용이라 알리지 않는다.
	SendNotification bool `json:"sendNotification"`
}

// CreatedLocation은 여러 건을 한꺼번에 만든 결과의 한 항목(`CreatedLocation`)이다.
// Location은 만든 자원의 웹 주소(`/{owner}/{project}/issue/{number}`)이다.
type CreatedLocation struct {
	Status   int    `json:"status"`
	Location string `json:"location"`
}

// Number는 Location의 마지막 조각에서 이슈 번호를 읽는다.
func (l CreatedLocation) Number() (int64, error) {
	i := strings.LastIndex(l.Location, "/")
	n, err := strconv.ParseInt(l.Location[i+1:], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("만든 이슈의 번호를 주소(%q)에서 읽을 수 없습니다", l.Location)
	}
	return n, nil
}

// CreateIssue는 `POST $P/issues`로 이슈 하나를 만들어 화면에서 만들 때처럼 알리고, 새 이슈의 번호를 돌려준다. 서버는 만든
// 이슈의 주소만 `201`로 돌려주고 이슈 본문은 주지 않는다.
func (c *Client) CreateIssue(ctx context.Context, owner, project string, item CreateIssueItem) (int64, error) {
	if item.CreatedAt == "" {
		item.CreatedAt = time.Now().Format("2006-01-02 PM 03:04:05 -0700")
	}
	var out []CreatedLocation
	if err := c.DoJSON(ctx, http.MethodPost, issuesBasePath(owner, project), CreateIssuesRequest{Issues: []CreateIssueItem{item}, SendNotification: true}, &out); err != nil {
		return 0, err
	}
	if len(out) == 0 {
		return 0, fmt.Errorf("서버가 만든 이슈의 주소를 돌려주지 않았습니다")
	}
	return out[0].Number()
}

// UpdateIssueRequest는 `PATCH $P/issues/{number}`의 본문 `IssuePatchRequest`다. 보낸 항목만
// 바뀌므로 바꾸지 않을 항목은 nil로 둔다. 슬라이스는 포인터로 받아 빈 배열(담당자 해제, 라벨 모두
// 떼기)과 생략을 구분한다. State는 `open` 또는 `closed`, Assignees는 로그인 ID(한 명까지),
// Labels는 라벨 번호이다.
type UpdateIssueRequest struct {
	Title     *string   `json:"title,omitempty"`
	Body      *string   `json:"body,omitempty"`
	State     *string   `json:"state,omitempty"`
	Assignees *[]string `json:"assignees,omitempty"`
	Labels    *[]int64  `json:"labels,omitempty"`
}

// UpdateIssue는 `PATCH $P/issues/{number}`를 호출한다. 항목 하나라도 틀리면 서버가 아무것도
// 바꾸지 않고 400으로 답한다.
func (c *Client) UpdateIssue(ctx context.Context, owner, project string, number int64, req UpdateIssueRequest) (*IssueDetail, error) {
	var out issueResult
	if err := c.DoJSON(ctx, http.MethodPatch, issuePath(owner, project, number), req, &out); err != nil {
		return nil, err
	}
	return &out.Result, nil
}

// CloseIssue는 상태만 `closed`로 바꾸는 PATCH이다(서버에 전용 close 경로가 없다).
func (c *Client) CloseIssue(ctx context.Context, owner, project string, number int64) (*IssueDetail, error) {
	state := "closed"
	return c.UpdateIssue(ctx, owner, project, number, UpdateIssueRequest{State: &state})
}

// ReopenIssue는 상태만 `open`으로 바꾸는 PATCH이다.
func (c *Client) ReopenIssue(ctx context.Context, owner, project string, number int64) (*IssueDetail, error) {
	state := "open"
	return c.UpdateIssue(ctx, owner, project, number, UpdateIssueRequest{State: &state})
}

// IssueCommentRequest는 `POST $P/issues/{number}/comments`의 본문 중 일반 흐름이다. `comment`가
// 있으면 토큰 주인이 다는 댓글이다. 서버는 REST의 댓글로는 알림을 보내지 않는다(`body`, `author`를 쓰는 흐름은 가져오기용이다).
type IssueCommentRequest struct {
	Comment string `json:"comment"`
}

// AddIssueComment는 `POST $P/issues/{number}/comments`를 호출한다. 일반 흐름은 이슈 전체를
// `201`로 돌려준다.
func (c *Client) AddIssueComment(ctx context.Context, owner, project string, number int64, req IssueCommentRequest) (*IssueDetail, error) {
	var out issueResult
	if err := c.DoJSON(ctx, http.MethodPost, issuePath(owner, project, number)+"/comments", req, &out); err != nil {
		return nil, err
	}
	return &out.Result, nil
}

// TransferIssueRequest는 `POST $P/issues/{number}/transfer`의 본문 `IssueTransferRequest`다.
// 옮길 프로젝트를 소유자와 이름으로 가리킨다.
type TransferIssueRequest struct {
	TargetOwner   string `json:"targetOwner"`
	TargetProject string `json:"targetProject"`
}

// TransferIssue는 `POST $P/issues/{number}/transfer`를 호출한다. 이슈는 대상 프로젝트의 다음
// 번호를 받고 마일스톤은 지워지며 댓글이 따라간다. 이슈를 고칠 수 있고 대상 프로젝트에 이슈를
// 만들 수 있어야 한다.
func (c *Client) TransferIssue(ctx context.Context, owner, project string, number int64, req TransferIssueRequest) (*IssueDetail, error) {
	var out issueResult
	if err := c.Patient().DoJSON(ctx, http.MethodPost, issuePath(owner, project, number)+"/transfer", req, &out); err != nil {
		return nil, err
	}
	return &out.Result, nil
}
