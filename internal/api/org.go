package api

import (
	"context"
	"net/http"
	"net/url"
)

// Organization은 서버의 `OrganizationDetail`(조직 한 건)과 필드가 같다. ProjectCount는 토큰
// 주인이 볼 수 있는 프로젝트 수이고, Role은 토큰 주인이 구성원일 때만 있다(`admin` 또는
// `member`). 조직의 프로젝트 목록은 이 응답에 없고 ListProjects(조직 이름)로 얻는다.
type Organization struct {
	Raw
	Name         string  `json:"name"`
	Description  *string `json:"description"`
	CreatedAt    string  `json:"createdAt"`
	ProjectCount int     `json:"projectCount"`
	Role         string  `json:"role,omitempty"`
}

// ListMyOrganizations는 `GET /user/organizations`를 호출한다. 서버에는 사이트 전체 조직 목록이
// 없으므로 토큰 주인이 구성원인 조직과 그 안에서의 역할만 나온다. 응답은 `{"result": [...]}`이다.
func (c *Client) ListMyOrganizations(ctx context.Context) ([]Organization, error) {
	var out struct {
		Result []Organization `json:"result"`
	}
	if err := c.DoJSON(ctx, http.MethodGet, apiPrefix+"/user/organizations", nil, &out); err != nil {
		return nil, err
	}
	return out.Result, nil
}

// GetOrganization은 `GET /orgs/{org}`를 호출한다(응답은 `{"result": {...}}`).
func (c *Client) GetOrganization(ctx context.Context, name string) (*Organization, error) {
	var out struct {
		Result Organization `json:"result"`
	}
	if err := c.DoJSON(ctx, http.MethodGet, apiPrefix+"/orgs/"+url.PathEscape(name), nil, &out); err != nil {
		return nil, err
	}
	return &out.Result, nil
}

// CreateOrganizationRequest는 `POST /orgs`의 본문이다. Description은 비우면 보내지 않는다.
type CreateOrganizationRequest struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// CreateOrganization은 `POST /orgs`를 호출하고 만든 조직(`result`)을 돌려준다. 만든 사람이 조직
// 관리자가 된다. 이름의 형식이 틀리면 400, 사용자나 다른 조직과 겹치면 409, 게스트이면 403이다.
func (c *Client) CreateOrganization(ctx context.Context, req CreateOrganizationRequest) (*Organization, error) {
	var out struct {
		Result Organization `json:"result"`
	}
	if err := c.DoJSON(ctx, http.MethodPost, apiPrefix+"/orgs", req, &out); err != nil {
		return nil, err
	}
	return &out.Result, nil
}

// UpdateOrganizationRequest는 `PATCH /orgs/{org}`의 본문이다. 보낸 항목만 바뀌므로 바꾸지 않을
// 항목은 nil로 둔다. 로고는 웹 화면에서만 바꾼다.
type UpdateOrganizationRequest struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
}

// UpdateOrganization은 `PATCH /orgs/{org}`를 호출하고 고친 조직(`result`)을 돌려준다. 이름을 바꾸면
// 조직에 속한 모든 프로젝트의 소유자 이름과 저장소 주소도 바뀐다. 조직 관리자만 할 수 있다.
func (c *Client) UpdateOrganization(ctx context.Context, name string, req UpdateOrganizationRequest) (*Organization, error) {
	var out struct {
		Result Organization `json:"result"`
	}
	if err := c.Patient().DoJSON(ctx, http.MethodPatch, apiPrefix+"/orgs/"+url.PathEscape(name), req, &out); err != nil {
		return nil, err
	}
	return &out.Result, nil
}
