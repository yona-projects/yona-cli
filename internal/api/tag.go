package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

// TagTagger는 주석 태그를 단 사람과 시각(`TagTagger`)이다.
type TagTagger struct {
	Name string `json:"name"`
	Date string `json:"date"`
}

// TagCommit은 태그가 가리키는 커밋(`TagCommit`)이다. 주석 태그를 모두 벗긴 끝의 커밋이다.
type TagCommit struct {
	ID   string `json:"id"`
	Date string `json:"date"`
}

// Tag는 서버의 `TagNode`(Git 태그 한 개)와 필드가 같다. 경량 태그는 Message와 Tagger가 없고,
// 커밋이 아닌 대상을 가리키면 Commit이 없다.
type Tag struct {
	Raw
	Name      string     `json:"name"`
	Annotated bool       `json:"annotated"`
	Message   string     `json:"message,omitempty"`
	Tagger    *TagTagger `json:"tagger,omitempty"`
	Commit    *TagCommit `json:"commit,omitempty"`
	// Verification은 서명 판정이다. 주석 태그에만 있다.
	Verification json.RawMessage `json:"verification,omitempty"`
}

// CreateTagRequest는 `POST $P/tags`의 본문 `TagCreateRequest`다. Message를 비워 두면 경량
// 태그, 채우면 주석 태그가 만들어지고 Target을 비우면 기본 브랜치의 끝에 만든다.
type CreateTagRequest struct {
	Name    string `json:"name"`
	Target  string `json:"target,omitempty"`
	Message string `json:"message,omitempty"`
}

func tagsBasePath(owner, project string) string {
	return projectPath(owner, project) + "/tags"
}

// ListTags는 `GET $P/tags`를 호출한다. 응답은 `{"tags": [...]}`이며 태그 시각이 최근인 순서다.
func (c *Client) ListTags(ctx context.Context, owner, project string) ([]Tag, error) {
	var out struct {
		Tags []Tag `json:"tags"`
	}
	if err := c.DoJSON(ctx, http.MethodGet, tagsBasePath(owner, project), nil, &out); err != nil {
		return nil, err
	}
	return out.Tags, nil
}

// CreateTag는 `POST $P/tags`를 호출하고 만든 태그(`result`)를 돌려준다. 같은 이름이 있으면 409,
// 이름 규칙 위반이나 없는 대상이면 400이다.
func (c *Client) CreateTag(ctx context.Context, owner, project string, req CreateTagRequest) (*Tag, error) {
	var out struct {
		Result Tag `json:"result"`
	}
	if err := c.DoJSON(ctx, http.MethodPost, tagsBasePath(owner, project), req, &out); err != nil {
		return nil, err
	}
	return &out.Result, nil
}

// DeleteTag는 `DELETE $P/tags/{name}`을 호출한다(성공하면 204). 태그 이름에 슬래시가 있어도 되며
// (`release/1.0`) 서버가 그대로 받으므로, 슬래시는 이스케이프하지 않고 조각마다 이스케이프한다.
func (c *Client) DeleteTag(ctx context.Context, owner, project, name string) error {
	segments := strings.Split(name, "/")
	for i, s := range segments {
		segments[i] = url.PathEscape(s)
	}
	return c.DoJSON(ctx, http.MethodDelete, tagsBasePath(owner, project)+"/"+strings.Join(segments, "/"), nil, nil)
}
