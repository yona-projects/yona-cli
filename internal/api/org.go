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
	Name         string `json:"name"`
	Description  string `json:"description"`
	CreatedAt    string `json:"createdAt"`
	ProjectCount int    `json:"projectCount"`
	Role         string `json:"role,omitempty"`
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
