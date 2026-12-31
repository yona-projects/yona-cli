package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// ProjectMenus는 서버의 `ProjectMenus`(프로젝트에서 켜 둔 메뉴)다.
type ProjectMenus struct {
	Code        bool `json:"code"`
	Issue       bool `json:"issue"`
	PullRequest bool `json:"pullRequest"`
	Review      bool `json:"review"`
	Milestone   bool `json:"milestone"`
	Board       bool `json:"board"`
	Wiki        bool `json:"wiki"`
}

// ProjectMenuChanges는 서버의 `ProjectMenuChanges`다. 보낸 메뉴만 바뀌므로 바꾸지 않을 메뉴는
// nil로 둔다.
type ProjectMenuChanges struct {
	Code        *bool `json:"code,omitempty"`
	Issue       *bool `json:"issue,omitempty"`
	PullRequest *bool `json:"pullRequest,omitempty"`
	Review      *bool `json:"review,omitempty"`
	Milestone   *bool `json:"milestone,omitempty"`
	Board       *bool `json:"board,omitempty"`
	Wiki        *bool `json:"wiki,omitempty"`
}

// OriginalProjectRef는 포크의 원본 프로젝트(`OriginalProjectRef`)다.
type OriginalProjectRef struct {
	Owner string `json:"owner"`
	Name  string `json:"name"`
}

// Project는 서버의 `ProjectDetail`(프로젝트 한 건)과 필드가 같다. 설명은 널이 와도 빈 문자열로 받고,
// 조직이 없는 프로젝트의 Organization은 nil이다.
type Project struct {
	Raw
	ID              int64               `json:"id"`
	Owner           string              `json:"owner"`
	Name            string              `json:"name"`
	Overview        string              `json:"overview"`
	VCS             string              `json:"vcs"`
	Scope           string              `json:"scope"`
	CreatedAt       string              `json:"createdAt"`
	URL             string              `json:"url"`
	OriginalProject *OriginalProjectRef `json:"originalProject"`
	Organization    *string             `json:"organization"`
	Menus           ProjectMenus        `json:"menus"`
}

// projectResult는 `{"result": ProjectDetail}` 껍데기다. 만들기, 포크, 설정 바꾸기 응답이 이
// 모양이고, 한 건 조회(`GET $P`)만 껍데기 없이 ProjectDetail을 그대로 준다.
type projectResult struct {
	Result Project `json:"result"`
}

// ListProjects는 `GET /owners/{owner}/projects`를 호출한다. 사용자나 조직이 소유한 프로젝트 중
// 토큰 주인이 읽을 수 있는 것을 `{"projects": [...]}`로 준다. 서버에 쪽 나누기가 없다.
func (c *Client) ListProjects(ctx context.Context, owner string) ([]Project, error) {
	var out struct {
		Projects []Project `json:"projects"`
	}
	path := apiPrefix + "/owners/" + url.PathEscape(owner) + "/projects"
	if err := c.DoJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out.Projects, nil
}

// GetProject는 `GET $P`를 호출한다(응답에 `result` 껍데기가 없다).
func (c *Client) GetProject(ctx context.Context, owner, project string) (*Project, error) {
	var out Project
	if err := c.DoJSON(ctx, http.MethodGet, projectPath(owner, project), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateProjectRequest는 `POST /user/projects`와 `POST /orgs/{org}/projects`가 같이 쓰는 본문
// `ProjectManageCreateRequest`다. 공개 범위, 저장소 종류, 메뉴를 생략하면 서버가 사이트 설정의
// 기본값을 쓴다.
type CreateProjectRequest struct {
	Name        string              `json:"name"`
	Description string              `json:"description,omitempty"`
	Scope       string              `json:"scope,omitempty"`
	VCS         string              `json:"vcs,omitempty"`
	Menus       *ProjectMenuChanges `json:"menus,omitempty"`
}

// CreateUserProject는 `POST /user/projects`로 토큰 주인 자신의 계정에 프로젝트를 만든다.
// 이름 규칙을 어기면 400, 같은 이름이 있으면 409이다.
func (c *Client) CreateUserProject(ctx context.Context, req CreateProjectRequest) (*Project, error) {
	var out projectResult
	if err := c.DoJSON(ctx, http.MethodPost, apiPrefix+"/user/projects", req, &out); err != nil {
		return nil, err
	}
	return &out.Result, nil
}

// CreateOrgProject는 `POST /orgs/{org}/projects`로 조직에 프로젝트를 만든다(조직 관리자만).
func (c *Client) CreateOrgProject(ctx context.Context, org string, req CreateProjectRequest) (*Project, error) {
	var out projectResult
	path := apiPrefix + "/orgs/" + url.PathEscape(org) + "/projects"
	if err := c.DoJSON(ctx, http.MethodPost, path, req, &out); err != nil {
		return nil, err
	}
	return &out.Result, nil
}

// ForkProjectRequest는 `POST $P/forks`의 본문 `ForkRequest`다. 모두 선택이며, Owner를 비우면
// 토큰 주인 자신의 계정으로 포크된다(조직 이름을 주면 그 조직의 관리자여야 하고 아니면 403).
// Name을 비우면 서버가 소유자에게 비어 있는 이름을 고른다.
type ForkProjectRequest struct {
	Owner        string `json:"owner,omitempty"`
	Name         string `json:"name,omitempty"`
	ProjectScope string `json:"projectScope,omitempty"`
}

// ForkProject는 `POST $P/forks`를 호출하고 만들어진 포크(`result`)를 돌려준다.
func (c *Client) ForkProject(ctx context.Context, owner, project string, req ForkProjectRequest) (*Project, error) {
	var out projectResult
	if err := c.Patient().DoJSON(ctx, http.MethodPost, projectPath(owner, project)+"/forks", req, &out); err != nil {
		return nil, err
	}
	return &out.Result, nil
}

// UpdateProjectRequest는 `PATCH $P`의 본문 `ProjectUpdateRequest`다. 보낸 항목만 바뀌므로
// 바꾸지 않을 항목은 nil로 둔다(서버가 읽고-고쳐-쓰기를 요구하지 않는다). 이 CLI가 다루는 항목만
// 담았고, 병합 방식과 승인 설정 같은 나머지 항목은 `yona api`로 직접 보낸다.
type UpdateProjectRequest struct {
	Name          *string             `json:"name,omitempty"`
	Description   *string             `json:"description,omitempty"`
	Scope         *string             `json:"scope,omitempty"`
	DefaultBranch *string             `json:"defaultBranch,omitempty"`
	Menus         *ProjectMenuChanges `json:"menus,omitempty"`
}

// UpdateProject는 `PATCH $P`를 호출하고 고친 프로젝트(`result`)를 돌려준다. 프로젝트 관리자,
// 조직 관리자, 사이트 관리자만 할 수 있다.
func (c *Client) UpdateProject(ctx context.Context, owner, project string, req UpdateProjectRequest) (*Project, error) {
	var out projectResult
	if err := c.Patient().DoJSON(ctx, http.MethodPatch, projectPath(owner, project), req, &out); err != nil {
		return nil, err
	}
	return &out.Result, nil
}

// DeleteProject는 `DELETE $P`를 호출한다(성공하면 204). 저장소와 이슈, 풀 리퀘스트 등 속한 것을
// 모두 지우며 되돌릴 수 없다.
func (c *Client) DeleteProject(ctx context.Context, owner, project string) error {
	return c.Patient().DoJSON(ctx, http.MethodDelete, projectPath(owner, project), nil, nil)
}

// maxAssignable은 서버가 한 번에 주는 담당자 후보의 수이다.
const maxAssignable = 100

// ResolveAssignee는 이슈의 담당자로 정할 사람의 로그인 ID를 서버에 등록된 표기로 돌려준다(`GET $P/assignableusers`). 정할 수 없는
// 사람이면 오류다. 후보가 많아 다 오지 않았으면 적은 그대로 돌려주어 서버가 확인하게 한다. 공개 프로젝트의 이슈는 구성원이 아닌
// 사람도 맡을 수 있으므로 있는 사람인지만 본다.
func (c *Client) ResolveAssignee(ctx context.Context, owner, project, loginID string) (string, error) {
	found, err := c.resolveAssignee(ctx, projectPath(owner, project)+"/assignableusers", loginID)
	if err == nil || !errors.Is(err, errNotAssignable) {
		return found, err
	}
	if target, failed := c.GetProject(ctx, owner, project); failed != nil || target.Scope != "PUBLIC" {
		return "", err
	}
	var user UserSummary
	var refused *APIError
	switch failed := c.DoJSON(ctx, http.MethodGet, apiPrefix+"/users/"+url.PathEscape(loginID), nil, &user); {
	case failed == nil && user.LoginID != "":
		return user.LoginID, nil
	case errors.As(failed, &refused) && refused.StatusCode == http.StatusForbidden:
		// 토큰의 범위로는 사용자를 볼 수 없다. 담당자로 찾아 보면 없는 사람은 서버가 400으로 답한다
		_, failed := c.ListIssues(ctx, owner, project, IssueListOptions{Assignee: loginID, Limit: 1})
		if errors.As(failed, &refused) && refused.StatusCode == http.StatusBadRequest {
			return "", err
		}
		return loginID, nil
	}
	return "", err
}

// errNotAssignable은 후보에 없는 사람일 때의 오류다.
var errNotAssignable = errors.New("담당자로 정할 수 없습니다")

// ResolvePullRequestAssignee는 [Client.ResolveAssignee]와 같되 풀 리퀘스트의 후보에서 찾는다(`GET $P/pullrequests/{number}/assigneecandidates`).
// 코드를 구성원에게만 연 프로젝트에서는 이슈의 후보보다 적다.
func (c *Client) ResolvePullRequestAssignee(ctx context.Context, owner, project string, number int64, loginID string) (string, error) {
	return c.resolveAssignee(ctx, pullRequestPath(owner, project, number)+"/assigneecandidates", loginID)
}

func (c *Client) resolveAssignee(ctx context.Context, candidates, loginID string) (string, error) {
	var out struct {
		Users []UserSummary `json:"users"`
	}
	if err := c.DoJSON(ctx, http.MethodGet, candidates+encodeQuery(url.Values{"query": {loginID}}), nil, &out); err != nil {
		return "", err
	}
	for _, user := range out.Users {
		if strings.EqualFold(user.LoginID, loginID) {
			return user.LoginID, nil
		}
	}
	if len(out.Users) >= maxAssignable {
		return loginID, nil
	}
	return "", fmt.Errorf("%q은(는) %w", loginID, errNotAssignable)
}

// OwnerMissing은 owner라는 조직도 사용자도 없으면 참이다. 프로젝트 목록은 없는 소유자에게도 빈 목록을 주므로 비었을 때 확인한다. 토큰의 범위가
// 모자라는 등 확인하지 못하면 거짓이다.
func (c *Client) OwnerMissing(ctx context.Context, owner string) bool {
	for _, kind := range []string{"/orgs/", "/users/"} {
		var failed *APIError
		err := c.DoJSON(ctx, http.MethodGet, apiPrefix+kind+url.PathEscape(owner), nil, nil)
		if !errors.As(err, &failed) || failed.StatusCode != http.StatusNotFound {
			return false
		}
	}
	return true
}
