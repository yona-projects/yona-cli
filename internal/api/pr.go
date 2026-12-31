package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/yona-projects/yona-cli/internal/textsafe"
)

// UserSummary는 서버의 `UserSummary`(로그인 ID와 이름)다.
type UserSummary struct {
	LoginID string `json:"loginId"`
	Name    string `json:"name"`
}

// LabelSummary는 서버의 `LabelSummary`(라벨 번호와 이름, 색, 분류)다.
type LabelSummary struct {
	ID       int64   `json:"id"`
	Name     string  `json:"labelName"`
	Color    string  `json:"labelColor"`
	Category *string `json:"category,omitempty"`
}

// ProjectRef는 서버의 `ProjectRef`(소유자와 이름)다. 풀 리퀘스트를 만들 때 보내는 프로젝트를
// 가리키는 데도 쓴다.
type ProjectRef struct {
	Owner string `json:"owner"`
	Name  string `json:"name"`
}

// ApprovalState는 풀 리퀘스트의 승인 현황(`ApprovalState`)이다.
type ApprovalState struct {
	Count     int           `json:"count"`
	Required  int           `json:"required"`
	Approvers []UserSummary `json:"approvers"`
}

// PullRequest는 서버의 `PullRequestDetail`과 필드가 같다. 목록, 상세, 검색이 모두 같은 모양이다.
// State는 `open`, `closed`, `merged` 중 하나이고 Mergeable은 `clean`, `conflicting`, `unknown`
// 중 하나이다.
type PullRequest struct {
	Number             int64          `json:"number"`
	ID                 int64          `json:"id"`
	Title              string         `json:"title"`
	Body               string         `json:"body"`
	State              string         `json:"state"`
	Author             *UserSummary   `json:"author"`
	Receiver           *UserSummary   `json:"receiver"`
	FromProject        ProjectRef     `json:"fromProject"`
	ToProject          ProjectRef     `json:"toProject"`
	FromBranch         string         `json:"fromBranch"`
	ToBranch           string         `json:"toBranch"`
	CreatedAt          string         `json:"createdAt"`
	UpdatedAt          string         `json:"updatedAt"`
	MergedAt           *string        `json:"mergedAt"`
	Mergeable          string         `json:"mergeable"`
	URL                string         `json:"url"`
	Assignees          []UserSummary  `json:"assignees"`
	Labels             []LabelSummary `json:"labels"`
	RequestedReviewers []UserSummary  `json:"requestedReviewers"`
	RequestedTeams     []TeamRef      `json:"requestedTeams"`
	Approvals          ApprovalState  `json:"approvals"`
	MergeMethod        *string        `json:"mergeMethod"`
	// MergeMethods는 방식(`merge`, `squash`, `rebase`)마다 허용 여부와 가능 여부이다.
	MergeMethods json.RawMessage `json:"mergeMethods,omitempty"`
	// CheckedCommitID는 마지막 병합 검사가 본 보내는 브랜치의 커밋이다.
	CheckedCommitID *string `json:"checkedCommitId"`
	IsMerging       bool    `json:"isMerging"`
	IsConflict      bool    `json:"isConflict"`
	// MergedCommitIDFrom은 변경을 견줄 받는 브랜치의 커밋이다. 서버가 아직 계산하지 않았거나 할 수 없으면 nil이다.
	MergedCommitIDFrom *string `json:"mergedCommitIdFrom"`
	// MergedCommitIDTo는 병합한 결과의 커밋이다. 열린 것이면 서버가 견주어 보려고 만든 것이고, 아직 계산하지 않았으면 nil이다.
	MergedCommitIDTo *string `json:"mergedCommitIdTo"`
	// AuthorFirstTime은 작성자가 이 프로젝트에 낸 첫 이슈나 풀 리퀘스트인지이다. 목록 조회에서만 오고 모르면 nil이다(서버의 Magpie 연동, X-23).
	AuthorFirstTime *bool `json:"authorFirstTime"`
}

// PullRequestPage는 풀 리퀘스트 목록(`PullRequestListResponse`)이다. 쪽 번호는 1부터이다.
type PullRequestPage struct {
	Page       int           `json:"page"`
	PageSize   int           `json:"pageSize"`
	TotalPages int           `json:"totalPages"`
	TotalCount int64         `json:"totalCount"`
	Items      []PullRequest `json:"items"`
}

// CreatePullRequestRequest는 `POST $P/pullrequests`의 본문 `PullRequestCreateRequest`다. 경로의
// 프로젝트가 받는 프로젝트이고, FromProject는 보내는 프로젝트(받는 프로젝트 자신이거나 그 포크나
// 원본)를 번호가 아니라 소유자와 이름으로 가리킨다.
type CreatePullRequestRequest struct {
	Title       string      `json:"title"`
	Body        string      `json:"body,omitempty"`
	FromProject *ProjectRef `json:"fromProject,omitempty"`
	FromBranch  string      `json:"fromBranch"`
	ToBranch    string      `json:"toBranch"`
}

// UpdatePullRequestRequest는 `PATCH $P/pullrequests/{number}`의 본문 `PullRequestPatchRequest`다.
// 주어진 항목만 고치며 아무것도 주지 않으면 서버가 400을 돌려준다.
type UpdatePullRequestRequest struct {
	Title      *string `json:"title,omitempty"`
	Body       *string `json:"body,omitempty"`
	FromBranch *string `json:"fromBranch,omitempty"`
	ToBranch   *string `json:"toBranch,omitempty"`
}

// PullRequestListOptions는 `GET $P/pullrequests`의 선택 쿼리다. 비어 있는 값은 생략한다.
//   - State: `open`, `closed`(닫힌 것과 병합된 것), `merged`, `all`
//   - Query: 제목, 본문, 커밋 메시지, 리뷰 댓글에서 찾을 낱말(`q`)
//   - Author, Assignee, ReviewRequested: 로그인 ID. 없는 사용자는 서버가 400으로 답한다
//   - LabelIDs: 모두 가진 풀 리퀘스트만 찾는다
//   - Page: 1부터, Limit: 한 쪽의 개수(`pageSize`, 1에서 100)
type PullRequestListOptions struct {
	State           string
	Query           string
	Author          string
	Assignee        string
	ReviewRequested string
	LabelIDs        []int64
	Page            int
	Limit           int
	// 기간과 정렬(서버의 Magpie 연동, X-23). 값은 `2026-02-01`(UTC 0시) 또는 ISO-8601이다.
	CreatedSince  string
	CreatedUntil  string
	UpdatedBefore string
	MergedSince   string
	MergedUntil   string
	// Sort는 `updated` 또는 `created`(내림차순)이다.
	Sort string
}

func pullRequestsBasePath(owner, project string) string {
	return projectPath(owner, project) + "/pullrequests"
}

func pullRequestPath(owner, project string, number int64) string {
	return pullRequestsBasePath(owner, project) + "/" + strconv.FormatInt(number, 10)
}

// ListPullRequests는 `GET $P/pullrequests`를 호출한다.
func (c *Client) ListPullRequests(ctx context.Context, owner, project string, opts PullRequestListOptions) (*PullRequestPage, error) {
	q := url.Values{}
	if opts.State != "" {
		q.Set("state", strings.ToLower(opts.State))
	}
	if opts.Query != "" {
		q.Set("q", opts.Query)
	}
	if opts.Author != "" {
		q.Set("author", opts.Author)
	}
	if opts.Assignee != "" {
		q.Set("assignee", opts.Assignee)
	}
	if opts.ReviewRequested != "" {
		q.Set("reviewRequested", opts.ReviewRequested)
	}
	if len(opts.LabelIDs) > 0 {
		q.Set("labelIds", joinInt64s(opts.LabelIDs))
	}
	if opts.Page > 0 {
		q.Set("page", strconv.Itoa(opts.Page))
	}
	for name, value := range map[string]string{
		"createdSince": opts.CreatedSince, "createdUntil": opts.CreatedUntil, "updatedBefore": opts.UpdatedBefore,
		"mergedSince": opts.MergedSince, "mergedUntil": opts.MergedUntil, "sort": opts.Sort,
	} {
		if value != "" {
			q.Set(name, value)
		}
	}
	if opts.Limit > 0 {
		q.Set("pageSize", strconv.Itoa(opts.Limit))
	}
	var out PullRequestPage
	if err := c.DoJSON(ctx, http.MethodGet, pullRequestsBasePath(owner, project)+encodeQuery(q), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// joinInt64s는 번호들을 쉼표로 이어 붙인다(서버가 쉼표 구분 목록을 받는다).
func joinInt64s(ids []int64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(parts, ",")
}

// GetPullRequest는 `GET $P/pullrequests/{number}`를 호출한다(응답에 `result` 껍데기가 없다).
func (c *Client) GetPullRequest(ctx context.Context, owner, project string, number int64) (*PullRequest, error) {
	var out PullRequest
	if err := c.DoJSON(ctx, http.MethodGet, pullRequestPath(owner, project, number), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreatePullRequest는 `POST $P/pullrequests`를 호출한다. 같은 브랜치 쌍의 열린 풀 리퀘스트가
// 있으면 서버가 409로 답한다.
func (c *Client) CreatePullRequest(ctx context.Context, owner, project string, req CreatePullRequestRequest) (*PullRequest, error) {
	var out PullRequest
	if err := c.Patient().DoJSON(ctx, http.MethodPost, pullRequestsBasePath(owner, project), req, &out); err != nil {
		var refused *APIError
		var open struct {
			PullRequest PullRequest `json:"pullRequest"`
		}
		if errors.As(err, &refused) && json.Unmarshal([]byte(refused.Body), &open) == nil && open.PullRequest.Number > 0 {
			address := open.PullRequest.URL // 서버는 경로만 준다
			if base, err := url.Parse(c.BaseURL); err == nil {
				address = base.Scheme + "://" + base.Host + address
			}
			return nil, fmt.Errorf("%w (#%d %s)", err, open.PullRequest.Number, textsafe.Printable(address))
		}
		return nil, err
	}
	return &out, nil
}

// UpdatePullRequest는 `PATCH $P/pullrequests/{number}`를 호출한다.
func (c *Client) UpdatePullRequest(ctx context.Context, owner, project string, number int64, req UpdatePullRequestRequest) (*PullRequest, error) {
	var out PullRequest
	if err := c.DoJSON(ctx, http.MethodPatch, pullRequestPath(owner, project, number), req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// changePullRequestState는 본문 없는 상태 전이 POST(`merge`, `close`, `reopen`)를 부른다.
func (c *Client) changePullRequestState(ctx context.Context, owner, project string, number int64, action string) (*PullRequest, error) {
	var out PullRequest
	if err := c.DoJSON(ctx, http.MethodPost, pullRequestPath(owner, project, number)+"/"+action, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// MergePullRequest는 `POST $P/pullrequests/{number}/merge`를 본문 없이 호출한다. 방식을
// 생략하면 프로젝트의 기본 방식으로 병합한다. 충돌하거나 규칙 묶음의 조건에 걸리면 서버가 409로
// 답한다.
func (c *Client) MergePullRequest(ctx context.Context, owner, project string, number int64) (*PullRequest, error) {
	return c.Patient().changePullRequestState(ctx, owner, project, number, "merge")
}

// MergeOptions는 병합 방식과 커밋 문구이다. 모두 생략하면 프로젝트의 기본 방식이다.
type MergeOptions struct {
	// Method는 `merge`, `squash`, `rebase`이다.
	Method        string
	CommitTitle   string
	CommitMessage string
}

// MergePullRequestWith는 `POST $P/pullrequests/{number}/merge`를 [MergeOptions]와 함께 호출한다.
// 프로젝트가 허용하지 않은 방식은 서버가 400으로 답한다. 옵션이 모두 비어 있으면 본문 없이 호출한다.
func (c *Client) MergePullRequestWith(ctx context.Context, owner, project string, number int64, opts MergeOptions) (*PullRequest, error) {
	body := map[string]string{}
	if opts.Method != "" {
		body["method"] = opts.Method
	}
	if opts.CommitTitle != "" {
		body["commitTitle"] = opts.CommitTitle
	}
	if opts.CommitMessage != "" {
		body["commitMessage"] = opts.CommitMessage
	}
	if len(body) == 0 {
		return c.MergePullRequest(ctx, owner, project, number)
	}
	var out PullRequest
	if err := c.Patient().DoJSON(ctx, http.MethodPost, pullRequestPath(owner, project, number)+"/merge", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ClosePullRequest는 `POST $P/pullrequests/{number}/close`를 호출한다(병합된 것은 409, 이미 닫힌
// 것은 그대로 성공).
func (c *Client) ClosePullRequest(ctx context.Context, owner, project string, number int64) (*PullRequest, error) {
	return c.changePullRequestState(ctx, owner, project, number, "close")
}

// ReopenPullRequest는 `POST $P/pullrequests/{number}/reopen`을 호출한다(이미 열렸거나 병합된
// 것은 409).
func (c *Client) ReopenPullRequest(ctx context.Context, owner, project string, number int64) (*PullRequest, error) {
	return c.changePullRequestState(ctx, owner, project, number, "reopen")
}

// PullRequestFile은 변경된 파일 하나(`PullRequestFileNode`)다. Status는 `added`, `removed`,
// `renamed`, `copied`, `modified` 중 하나이고, Patch는 헝크를 이은 통합 diff이다(이진 파일이거나
// 너무 크면 비어 있다).
type PullRequestFile struct {
	Path      string `json:"path"`
	OldPath   string `json:"oldPath,omitempty"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Binary    bool   `json:"binary"`
	Patch     string `json:"patch,omitempty"`
	Truncated bool   `json:"truncated"`
}

// GetPullRequestFiles는 `GET $P/pullrequests/{number}/files`를 호출한다. 병합할 수 없어 변경을 알
// 수 없으면 빈 목록이다.
func (c *Client) GetPullRequestFiles(ctx context.Context, owner, project string, number int64) ([]PullRequestFile, error) {
	var out struct {
		Files []PullRequestFile `json:"files"`
	}
	if err := c.DoJSON(ctx, http.MethodGet, pullRequestPath(owner, project, number)+"/files", nil, &out); err != nil {
		return nil, err
	}
	return out.Files, nil
}

// PullRequestCommentRequest는 `POST $P/pullrequests/{number}/comments`의 본문
// `ReviewCommentCreateRequest` 중 이 CLI가 쓰는 부분이다. 파일 경로와 줄 범위를 주지 않으면
// 변경 전체에 다는 스레드 댓글이 된다.
type PullRequestCommentRequest struct {
	Body string `json:"body"`
	// CommitID는 댓글이 가리키는 커밋이다. 병합 결과가 없는 풀 리퀘스트(충돌)에만 필요하다.
	CommitID string `json:"commitId,omitempty"`
}

// PullRequestCommentCreated는 댓글 달기 응답(`ReviewCommentCreated`)이다.
type PullRequestCommentCreated struct {
	Comment struct {
		ID      int64  `json:"id"`
		Body    string `json:"body"`
		Pending bool   `json:"pending"`
	} `json:"comment"`
	ThreadID int64 `json:"threadId"`
}

// AddPullRequestComment는 `POST $P/pullrequests/{number}/comments`를 호출한다.
func (c *Client) AddPullRequestComment(ctx context.Context, owner, project string, number int64, req PullRequestCommentRequest) (*PullRequestCommentCreated, error) {
	var out PullRequestCommentCreated
	path := pullRequestPath(owner, project, number)
	err := c.DoJSON(ctx, http.MethodPost, path+"/comments", req, &out)
	var refused *APIError
	if req.CommitID == "" && errors.As(err, &refused) && refused.StatusCode == http.StatusConflict {
		// 충돌이 있어 병합 결과가 없으면 서버가 커밋을 요구한다. 마지막 커밋에 단다
		var list struct {
			Commits []struct {
				ID string `json:"commitId"`
			} `json:"commits"`
		}
		if c.DoJSON(ctx, http.MethodGet, path+"/commits", nil, &list) == nil && len(list.Commits) > 0 {
			req.CommitID = list.Commits[len(list.Commits)-1].ID
			err = c.DoJSON(ctx, http.MethodPost, path+"/comments", req, &out)
		}
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// RequestPullRequestReviewer는 `POST $P/pullrequests/{number}/requestedreviewers`로 사용자 한
// 명이나 팀 하나(`조직/팀`)에 리뷰를 요청한다(본문 `{"reviewer": 로그인 ID}`). 없는 사용자, 후보가 아닌 사람(작성자,
// 프로젝트나 조직에 속하지 않은 사람), 열려 있지 않은 풀 리퀘스트는 400이다.
func (c *Client) RequestPullRequestReviewer(ctx context.Context, owner, project string, number int64, reviewer string) (*PullRequest, error) {
	var out PullRequest
	body := map[string]string{"reviewer": reviewer}
	if err := c.DoJSON(ctx, http.MethodPost, pullRequestPath(owner, project, number)+"/requestedreviewers", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CancelPullRequestReviewer는 `DELETE $P/pullrequests/{number}/requestedreviewers/{reviewer}`로
// 대기 중인 리뷰 요청을 취소한다. 팀(`조직/팀`)이면 `…/requestedreviewers/{org}/{team}`이다. 그 사용자나 팀이 없으면 404이고 대기 중이 아니면 그대로 성공이다.
func (c *Client) CancelPullRequestReviewer(ctx context.Context, owner, project string, number int64, reviewer string) (*PullRequest, error) {
	var out PullRequest
	path := pullRequestPath(owner, project, number) + "/requestedreviewers/" + url.PathEscape(reviewer)
	if i := strings.LastIndex(reviewer, "/"); i > 0 {
		path = pullRequestPath(owner, project, number) + "/requestedreviewers/" + url.PathEscape(reviewer[:i]) + "/" + url.PathEscape(reviewer[i+1:])
	}
	if err := c.DoJSON(ctx, http.MethodDelete, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// 리뷰 판정 값이다. 서버의 `ReviewSubmitRequest.verdict`가 이 세 값만 받는다.
const (
	ReviewApproved         = "APPROVED"
	ReviewChangesRequested = "CHANGES_REQUESTED"
	ReviewCommented        = "COMMENTED"
)

// SubmitPullRequestReviewRequest는 `POST $P/pullrequests/{number}/reviews`의 본문
// `ReviewSubmitRequest`다. Verdict는 ReviewApproved 등 세 값 중 하나이다.
type SubmitPullRequestReviewRequest struct {
	Verdict string `json:"verdict"`
	Body    string `json:"body,omitempty"`
}

// ReviewNode는 리뷰 판정 하나(`ReviewNode`)다.
type ReviewNode struct {
	ID        int64       `json:"id"`
	Verdict   string      `json:"verdict"`
	Body      string      `json:"body"`
	CreatedAt string      `json:"createdAt"`
	Author    UserSummary `json:"author"`
	Dismissed bool        `json:"dismissed"`
}

// SubmitPullRequestReviewResponse는 리뷰 제출 응답(`ReviewSubmitResponse`)이다. 임시 줄 댓글만
// 공개되고 판정이 없으면 Review가 비어 있을 수 있다.
type SubmitPullRequestReviewResponse struct {
	Review            *ReviewNode `json:"review"`
	PublishedComments int         `json:"publishedComments"`
}

// SubmitPullRequestReview는 `POST $P/pullrequests/{number}/reviews`를 호출한다. 닫힌 요청의 승인과
// 변경 요청은 400, 권한이 없거나 작성자 본인이면 403이다.
func (c *Client) SubmitPullRequestReview(ctx context.Context, owner, project string, number int64, req SubmitPullRequestReviewRequest) (*SubmitPullRequestReviewResponse, error) {
	var out SubmitPullRequestReviewResponse
	if err := c.DoJSON(ctx, http.MethodPost, pullRequestPath(owner, project, number)+"/reviews", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetPullRequestAssignees는 `POST $P/pullrequests/{number}/assignees`를 호출한다. 본문은 담당자의
// 로그인 ID 배열이고(지금은 한 명까지) 빈 배열이면 담당자를 해제한다. 없는 사용자와 후보가 아닌
// 사람은 400이다.
func (c *Client) SetPullRequestAssignees(ctx context.Context, owner, project string, number int64, loginIDs []string) (*PullRequest, error) {
	if loginIDs == nil {
		loginIDs = []string{}
	}
	var out PullRequest
	body := struct {
		Assignees []string `json:"assignees"`
	}{loginIDs}
	if err := c.DoJSON(ctx, http.MethodPost, pullRequestPath(owner, project, number)+"/assignees", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ChangePullRequestLabels는 `POST $P/pullrequests/{number}/labels`를 호출한다. 붙일 라벨과 뗄
// 라벨의 번호를 한 번에 보내며(둘 다 생략 가능), 하나라도 이 프로젝트의 라벨이 아니면 서버가
// 아무것도 바꾸지 않고 400으로 답한다.
func (c *Client) ChangePullRequestLabels(ctx context.Context, owner, project string, number int64, attach, detach []int64) (*PullRequest, error) {
	body := struct {
		Attaching []int64 `json:"attachingLabelIds,omitempty"`
		Detaching []int64 `json:"detachingLabelIds,omitempty"`
	}{attach, detach}
	var out PullRequest
	if err := c.DoJSON(ctx, http.MethodPost, pullRequestPath(owner, project, number)+"/labels", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
