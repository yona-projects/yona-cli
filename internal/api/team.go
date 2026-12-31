package api

import (
	"context"
	"net/http"
	"net/url"
)

// Team은 서버의 `TeamDetail`과 필드가 같다. Path는 `조직/팀`이고, Role은 토큰 주인이 팀에 있을 때만
// 있다(`member` 또는 `maintainer`). ProjectCount는 [Client.ListTeamProjects]가 돌려주는 것만 센다.
// 포인터인 항목은 값이 없으면 null이다.
type Team struct {
	Raw
	Name                  string  `json:"name"`
	Path                  string  `json:"path"`
	Description           *string `json:"description"`
	Organization          string  `json:"organization"`
	MemberCount           int     `json:"memberCount"`
	ProjectCount          int     `json:"projectCount"`
	AllProjectsPermission *string `json:"allProjectsPermission"`
	NotificationsEnabled  bool    `json:"notificationsEnabled"`
	CreatedAt             *string `json:"createdAt"`
	Role                  string  `json:"role,omitempty"`
}

// TeamRef는 다른 응답이 팀을 가리키는 값이다.
type TeamRef struct {
	Name         string `json:"name"`
	Path         string `json:"path"`
	Organization string `json:"organization"`
}

// TeamMember는 팀 구성원 한 명과 팀 안의 역할이다.
type TeamMember struct {
	Raw
	LoginID string  `json:"loginId"`
	Name    *string `json:"name"`
	Role    string  `json:"role"`
}

// TeamProject는 팀이 직접 권한을 가진 프로젝트다.
type TeamProject struct {
	Raw
	Owner      string `json:"owner"`
	Name       string `json:"name"`
	Permission string `json:"permission"`
}

func teamsPath(org string) string { return apiPrefix + "/orgs/" + url.PathEscape(org) + "/teams" }

func teamPath(org, team string) string { return teamsPath(org) + "/" + url.PathEscape(team) }

// ListTeams는 `GET /orgs/{org}/teams`를 호출한다. 조직에 속한 사람과 사이트 관리자만 볼 수 있다(아니면 403).
func (c *Client) ListTeams(ctx context.Context, org string) ([]Team, error) {
	var out struct {
		Result []Team `json:"result"`
	}
	if err := c.DoJSON(ctx, http.MethodGet, teamsPath(org), nil, &out); err != nil {
		return nil, err
	}
	return out.Result, nil
}

// GetTeam은 `GET /orgs/{org}/teams/{team}`을 호출한다.
func (c *Client) GetTeam(ctx context.Context, org, team string) (*Team, error) {
	return c.sendTeam(ctx, http.MethodGet, teamPath(org, team), nil)
}

// CreateTeamRequest는 팀 만들기의 본문이다. Description은 비우면 보내지 않는다.
type CreateTeamRequest struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// CreateTeam은 `POST /orgs/{org}/teams`를 호출한다. 조직에 속한 사람이 만들면 담당자가 된다. 이름이 규칙에 맞지 않으면
// 400, 같은 조직의 팀이나 프로젝트와 겹치면 409이다.
func (c *Client) CreateTeam(ctx context.Context, org string, req CreateTeamRequest) (*Team, error) {
	return c.sendTeam(ctx, http.MethodPost, teamsPath(org), req)
}

// UpdateTeam은 `PATCH /orgs/{org}/teams/{team}`을 호출한다. 서버가 보낸 항목만 바꾸고
// `allProjectsPermission`은 `null`이면 거두므로, 항목이 없는 것과 `null`을 구분하려고 맵으로 받는다.
func (c *Client) UpdateTeam(ctx context.Context, org, team string, fields map[string]interface{}) (*Team, error) {
	return c.sendTeam(ctx, http.MethodPatch, teamPath(org, team), fields)
}

func (c *Client) sendTeam(ctx context.Context, method, path string, body interface{}) (*Team, error) {
	var out struct {
		Result Team `json:"result"`
	}
	if err := c.DoJSON(ctx, method, path, body, &out); err != nil {
		return nil, err
	}
	return &out.Result, nil
}

// DeleteTeam은 `DELETE /orgs/{org}/teams/{team}`을 호출한다. 조직 관리자만 할 수 있다.
func (c *Client) DeleteTeam(ctx context.Context, org, team string) error {
	return c.DoJSON(ctx, http.MethodDelete, teamPath(org, team), nil, nil)
}

// ListTeamMembers는 `GET …/members`를 호출한다. 담당자가 먼저이다.
func (c *Client) ListTeamMembers(ctx context.Context, org, team string) ([]TeamMember, error) {
	var out struct {
		Result []TeamMember `json:"result"`
	}
	if err := c.DoJSON(ctx, http.MethodGet, teamPath(org, team)+"/members", nil, &out); err != nil {
		return nil, err
	}
	return out.Result, nil
}

// SetTeamMember는 `PUT …/members/{loginId}`를 호출해 팀에 넣거나 역할을 바꾼다. role이 비어 있으면 보내지
// 않으며, 새로 넣는 사람은 member이고 이미 있는 사람은 그대로이다. 조직 구성원이 아니거나 활성 계정이 아니면 409이다.
func (c *Client) SetTeamMember(ctx context.Context, org, team, loginID, role string) (*TeamMember, error) {
	body := map[string]string{}
	if role != "" {
		body["role"] = role
	}
	var out struct {
		Result TeamMember `json:"result"`
	}
	if err := c.DoJSON(ctx, http.MethodPut, teamPath(org, team)+"/members/"+url.PathEscape(loginID), body, &out); err != nil {
		return nil, err
	}
	return &out.Result, nil
}

// RemoveTeamMember는 `DELETE …/members/{loginId}`를 호출한다. 조직에는 그대로 남는다.
func (c *Client) RemoveTeamMember(ctx context.Context, org, team, loginID string) error {
	return c.DoJSON(ctx, http.MethodDelete, teamPath(org, team)+"/members/"+url.PathEscape(loginID), nil, nil)
}

// ListTeamProjects는 `GET …/projects`를 호출한다. 토큰 주인이 읽을 수 있고 토큰의 범위
// (read:repo, 공개 프로젝트는 public_repo)가 닿는 것만 나온다.
func (c *Client) ListTeamProjects(ctx context.Context, org, team string) ([]TeamProject, error) {
	var out struct {
		Result []TeamProject `json:"result"`
	}
	if err := c.DoJSON(ctx, http.MethodGet, teamPath(org, team)+"/projects", nil, &out); err != nil {
		return nil, err
	}
	return out.Result, nil
}

// SetTeamProject는 `PUT …/projects/{project}`를 호출한다. 그 프로젝트의 관리자와 조직 관리자가 할 수 있고
// 토큰에 그 프로젝트에 닿는 범위(repo, 공개 프로젝트는 public_repo)도 있어야 한다.
func (c *Client) SetTeamProject(ctx context.Context, org, team, project, permission string) (*TeamProject, error) {
	var out struct {
		Result TeamProject `json:"result"`
	}
	if err := c.DoJSON(ctx, http.MethodPut, teamPath(org, team)+"/projects/"+url.PathEscape(project), map[string]string{"permission": permission}, &out); err != nil {
		return nil, err
	}
	return &out.Result, nil
}

// RemoveTeamProject는 `DELETE …/projects/{project}`를 호출한다. 조직의 모든 프로젝트에 가진 권한은 남는다.
func (c *Client) RemoveTeamProject(ctx context.Context, org, team, project string) error {
	return c.DoJSON(ctx, http.MethodDelete, teamPath(org, team)+"/projects/"+url.PathEscape(project), nil, nil)
}
