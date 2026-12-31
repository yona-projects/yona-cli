// admin.go는 관리자 운영 명령이 쓰는 서버 REST를 감싼다: 사이트 백업(`/admin/export`,
// `/admin/import`, 사이트 관리자 전용), 프로젝트 웹훅(`$P/hooks`), 프로젝트 구성원(`$P/members`).
// 모두 번호가 아니라 로그인 ID와 프로젝트 이름으로 가리키며, 오류 본문은 `{"message": "..."}`이다.
package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
)

// ExportBackup은 `GET /admin/export`를 호출해 DB 전체 백업 JSON(`yona-data-<시각>.json`의
// 내용) 바이트를 그대로 돌려준다. 사이트 관리자이면서 `site_admin` 범위가 있는 토큰만 쓸 수
// 있다. Git 저장소 디렉터리와 첨부 파일 본문은 들어 있지 않다.
func (c *Client) ExportBackup(ctx context.Context) ([]byte, error) {
	data, err := c.DownloadRaw(ctx, apiPrefix+"/admin/export")
	if err == nil && !json.Valid(data) {
		return nil, fmt.Errorf("서버의 답이 백업(JSON)이 아닙니다. 로그인 화면일 수 있습니다")
	}
	return data, err
}

// ImportResult는 `POST /admin/import`의 응답 `SiteImportResult`다. 테이블마다 따로 확정하거나
// 되돌리며 Imported는 가져온 테이블, Failed는 되돌린 테이블이다.
type ImportResult struct {
	Imported []string `json:"imported"`
	Failed   []string `json:"failed"`
	// Aborted는 파일이 깨졌거나 JSON 객체가 아니어서 끝까지 읽지 못했으면 참이다. 읽지 못한 테이블은 옛 데이터 그대로이다.
	Aborted bool `json:"aborted"`
}

// ImportBackup은 `POST /admin/import`에 `data` 파트(multipart)로 백업 파일을 올린다. 기존 데이터가
// 지워지므로 되돌릴 수 없다.
func (c *Client) ImportBackup(ctx context.Context, fileName string, content io.Reader) (*ImportResult, error) {
	var out ImportResult
	if err := c.UploadMultipartJSON(ctx, apiPrefix+"/admin/import", "data", fileName, content, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Webhook은 서버의 `HookDetail`(웹훅 한 건)이다. 비밀 값은 응답에 없고 HasSecret만 알린다.
// WebhookType은 `SIMPLE`, `DETAIL_SLACK`, `DETAIL_HANGOUT_CHAT`, `JSON` 중 하나이다.
type Webhook struct {
	Raw
	ID          int64   `json:"id"`
	PayloadURL  string  `json:"payloadUrl"`
	WebhookType string  `json:"webhookType"`
	GitPush     bool    `json:"gitPush"`
	HasSecret   bool    `json:"hasSecret"`
	CreatedAt   *string `json:"createdAt"`
}

// CreateWebhookRequest는 `POST $P/hooks`의 본문 `HookCreateRequest`다. payloadUrl만 필수이다.
// GitPush를 nil로 두면 서버가 JSON 형식만 푸시 이벤트를 켠다.
type CreateWebhookRequest struct {
	PayloadURL  string `json:"payloadUrl"`
	Secret      string `json:"secret,omitempty"`
	WebhookType string `json:"webhookType,omitempty"`
	GitPush     *bool  `json:"gitPush,omitempty"`
}

func hooksBasePath(owner, project string) string {
	return projectPath(owner, project) + "/hooks"
}

// ListWebhooks는 `GET $P/hooks`를 호출한다(응답은 `{"result": [...]}`이고 만든 순서다).
// 프로젝트를 고칠 수 있는 사용자만 쓸 수 있다.
func (c *Client) ListWebhooks(ctx context.Context, owner, project string) ([]Webhook, error) {
	var out struct {
		Result []Webhook `json:"result"`
	}
	if err := c.DoJSON(ctx, http.MethodGet, hooksBasePath(owner, project), nil, &out); err != nil {
		return nil, err
	}
	return out.Result, nil
}

// CreateWebhook은 `POST $P/hooks`를 호출하고 만든 웹훅(`result`)을 돌려준다.
func (c *Client) CreateWebhook(ctx context.Context, owner, project string, req CreateWebhookRequest) (*Webhook, error) {
	var out struct {
		Result Webhook `json:"result"`
	}
	if err := c.DoJSON(ctx, http.MethodPost, hooksBasePath(owner, project), req, &out); err != nil {
		return nil, err
	}
	return &out.Result, nil
}

// DeleteWebhook은 `DELETE $P/hooks/{hookId}`를 호출한다(성공하면 204, 이 프로젝트의 웹훅이
// 아니면 404).
func (c *Client) DeleteWebhook(ctx context.Context, owner, project string, id int64) error {
	return c.DoJSON(ctx, http.MethodDelete, hooksBasePath(owner, project)+"/"+strconv.FormatInt(id, 10), nil, nil)
}

// 프로젝트 구성원의 역할이다(`ProjectMember.role`).
const (
	RoleManager = "manager"
	RoleMember  = "member"
)

// ProjectMember는 서버의 `ProjectMember`(프로젝트 구성원)다. Role은 `manager` 또는 `member`
// 이다.
type ProjectMember struct {
	Raw
	LoginID string `json:"loginId"`
	Name    string `json:"name"`
	Role    string `json:"role,omitempty"`
}

func membersBasePath(owner, project string) string {
	return projectPath(owner, project) + "/members"
}

// ListProjectMembers는 `GET $P/members`를 호출한다(응답은 `{"members": [...]}`이고 사이트 관리자
// 역할은 빠진다).
func (c *Client) ListProjectMembers(ctx context.Context, owner, project string) ([]ProjectMember, error) {
	var out struct {
		Members []ProjectMember `json:"members"`
	}
	if err := c.DoJSON(ctx, http.MethodGet, membersBasePath(owner, project), nil, &out); err != nil {
		return nil, err
	}
	return out.Members, nil
}

// AddProjectMember는 `POST $P/members`로 사용자를 구성원으로 더한다. role을 비우면 서버 기본값인
// `member`이다. 없는 사용자는 404, 이미 구성원이면 409, 역할이 틀리면 400이다.
func (c *Client) AddProjectMember(ctx context.Context, owner, project, loginID, role string) (*ProjectMember, error) {
	body := struct {
		LoginID string `json:"loginId"`
		Role    string `json:"role,omitempty"`
	}{loginID, role}
	var out struct {
		Result ProjectMember `json:"result"`
	}
	if err := c.DoJSON(ctx, http.MethodPost, membersBasePath(owner, project), body, &out); err != nil {
		return nil, err
	}
	return &out.Result, nil
}

// UpdateProjectMemberRole은 `PATCH $P/members/{loginId}`로 구성원의 역할을 `manager`와
// `member` 사이에서 바꾼다. 구성원이 아니면 404이다.
func (c *Client) UpdateProjectMemberRole(ctx context.Context, owner, project, loginID, role string) (*ProjectMember, error) {
	var out struct {
		Result ProjectMember `json:"result"`
	}
	path := membersBasePath(owner, project) + "/" + url.PathEscape(loginID)
	if err := c.DoJSON(ctx, http.MethodPatch, path, map[string]string{"role": role}, &out); err != nil {
		return nil, err
	}
	return &out.Result, nil
}

// RemoveProjectMember는 `DELETE $P/members/{loginId}`를 호출한다(성공하면 204). 소유자는 내보낼
// 수 없고(403) 구성원이 아니면 404이다.
func (c *Client) RemoveProjectMember(ctx context.Context, owner, project, loginID string) error {
	return c.DoJSON(ctx, http.MethodDelete, membersBasePath(owner, project)+"/"+url.PathEscape(loginID), nil, nil)
}
