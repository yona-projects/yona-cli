package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
)

// yona 서버의 프로젝트 위키 REST(X-17, D-60, ExternalWikiApiController)를 감싼다. 위키 페이지는 DB 엔티티가
// 아니라 프로젝트별 bare git 저장소("<owner>/<project>.wiki.git") 안의 마크다운 파일이다. 페이지는 "이름"으로
// 가리키며, 이름은 제목의 공백을 하이픈으로 바꾼 값이다. 서버는 공백 표기와 하이픈 표기를 같은 페이지로 보므로
// 이 클라이언트는 사용자가 준 제목을 그대로 한 경로 구간으로 이스케이프해 보낸다. 하위 경로(슬래시)는 1차에서
// 지원하지 않는다.

// WikiPageRef는 서버의 `WikiPageRef`다. 목록의 한 줄이고 만들기와 고치기의 응답이기도 하다.
type WikiPageRef struct {
	Raw
	Name  string `json:"name"`
	Title string `json:"title"`
}

// WikiCommitAuthor는 위키 커밋을 올린 사람이다.
type WikiCommitAuthor struct {
	Name string `json:"name"`
}

// WikiCommit은 서버의 `WikiCommitNode`(위키 커밋 한 건)다.
type WikiCommit struct {
	Raw
	ID      string           `json:"id"`
	Message string           `json:"message"`
	Author  WikiCommitAuthor `json:"author"`
	Date    string           `json:"date"`
}

// WikiPage는 서버의 `WikiPageNode`(위키 페이지 한 건)다. LastCommit은 이 내용을 마지막으로 바꾼 커밋이다.
type WikiPage struct {
	Raw
	Name       string      `json:"name"`
	Title      string      `json:"title"`
	Content    string      `json:"content"`
	LastCommit *WikiCommit `json:"lastCommit,omitempty"`
}

// CreateWikiPageRequest는 `POST .../wiki/pages`의 본문 `WikiCreateRequest`다.
type CreateWikiPageRequest struct {
	Title   string `json:"title"`
	Content string `json:"content,omitempty"`
	Message string `json:"message,omitempty"`
}

// UpdateWikiPageRequest는 `PATCH .../wiki/pages/{name}`의 본문 `WikiUpdateRequest`다. Title과 Content는
// 포인터이고 nil이면 보내지 않는다(Title만 보내면 이름만 바뀌고, Content만 보내면 본문만 바뀐다).
type UpdateWikiPageRequest struct {
	Title   *string `json:"title,omitempty"`
	Content *string `json:"content,omitempty"`
	Message string  `json:"message,omitempty"`
}

func wikiBasePath(owner, project string) string {
	return projectPath(owner, project) + "/wiki"
}

func wikiPagePath(owner, project, title string) string {
	return wikiBasePath(owner, project) + "/pages/" + url.PathEscape(title)
}

// ListWikiPages는 `GET .../wiki/pages`(옵션 q=제목 검색어)를 호출한다. 응답은 `{"pages": [...]}`다.
func (c *Client) ListWikiPages(ctx context.Context, owner, project, query string) ([]WikiPageRef, error) {
	path := wikiBasePath(owner, project) + "/pages"
	if query != "" {
		path += "?q=" + url.QueryEscape(query)
	}
	var out struct {
		Pages []WikiPageRef `json:"pages"`
	}
	if err := c.DoJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out.Pages, nil
}

// GetWikiPage는 `GET .../wiki/pages/{name}`(옵션 revision=커밋 번호)을 호출한다. 응답은 `{"page": {...}}`다.
func (c *Client) GetWikiPage(ctx context.Context, owner, project, title, revision string) (*WikiPage, error) {
	path := wikiPagePath(owner, project, title)
	if revision != "" {
		path += "?revision=" + url.QueryEscape(revision)
	}
	var out struct {
		Page WikiPage `json:"page"`
	}
	if err := c.DoJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return &out.Page, nil
}

// CreateWikiPage는 `POST .../wiki/pages`를 호출하고 만든 페이지(`page`)를 돌려준다. 같은 이름이 있으면 409,
// 제목 규칙을 어기면 400이다.
func (c *Client) CreateWikiPage(ctx context.Context, owner, project string, req CreateWikiPageRequest) (*WikiPageRef, error) {
	var out struct {
		Page WikiPageRef `json:"page"`
	}
	if err := c.DoJSON(ctx, http.MethodPost, wikiBasePath(owner, project)+"/pages", req, &out); err != nil {
		return nil, err
	}
	return &out.Page, nil
}

// UpdateWikiPage는 `PATCH .../wiki/pages/{name}`을 호출하고 고친 페이지(`page`)를 돌려준다. Title을 채우면
// 이름 바꾸기까지 한 커밋으로 반영된다.
func (c *Client) UpdateWikiPage(ctx context.Context, owner, project, title string, req UpdateWikiPageRequest) (*WikiPageRef, error) {
	var out struct {
		Page WikiPageRef `json:"page"`
	}
	if err := c.DoJSON(ctx, http.MethodPatch, wikiPagePath(owner, project, title), req, &out); err != nil {
		return nil, err
	}
	return &out.Page, nil
}

// DeleteWikiPage는 `DELETE .../wiki/pages/{name}`(옵션 message=커밋 메시지)을 호출한다(성공하면 204).
func (c *Client) DeleteWikiPage(ctx context.Context, owner, project, title, message string) error {
	path := wikiPagePath(owner, project, title)
	if message != "" {
		path += "?message=" + url.QueryEscape(message)
	}
	return c.DoJSON(ctx, http.MethodDelete, path, nil, nil)
}

// ListWikiHistory는 `GET .../wiki/pages/{name}/history`를 호출한다. 그 페이지 파일을 바꾼 커밋을 최신순으로
// 돌려준다. pageNum은 0부터이고 0 이하의 pageSize는 보내지 않는다(서버 기본 30).
func (c *Client) ListWikiHistory(ctx context.Context, owner, project, title string, pageNum, pageSize int) ([]WikiCommit, error) {
	path := wikiPagePath(owner, project, title) + "/history"
	query := url.Values{}
	if pageNum > 0 {
		query.Set("page", strconv.Itoa(pageNum))
	}
	if pageSize > 0 {
		query.Set("size", strconv.Itoa(pageSize))
	}
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var out struct {
		History []WikiCommit `json:"history"`
	}
	if err := c.DoJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out.History, nil
}

// GetWikiDiff는 `GET .../wiki/pages/{name}/diff?commit=`을 호출한다. 그 커밋이 이 페이지에 가한 변경을 통합 diff
// 글로 돌려준다(첫 커밋이면 전부 추가).
func (c *Client) GetWikiDiff(ctx context.Context, owner, project, title, commitID string) (string, error) {
	return c.wikiDiff(ctx, wikiPagePath(owner, project, title)+"/diff?commit="+url.QueryEscape(commitID))
}

// CompareWikiRevisions는 `GET .../wiki/pages/{name}/diff?from=&to=`를 호출한다. 두 리비전 사이에서 이 페이지가
// 어떻게 달라졌는지 통합 diff 글로 돌려준다.
func (c *Client) CompareWikiRevisions(ctx context.Context, owner, project, title, revA, revB string) (string, error) {
	return c.wikiDiff(ctx, fmt.Sprintf("%s/diff?from=%s&to=%s", wikiPagePath(owner, project, title), url.QueryEscape(revA), url.QueryEscape(revB)))
}

func (c *Client) wikiDiff(ctx context.Context, path string) (string, error) {
	var out struct {
		Diff string `json:"diff"`
	}
	if err := c.DoJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return "", err
	}
	return out.Diff, nil
}

// WikiFile은 서버의 `WikiFileNode`(위키 첨부 파일 한 건)다. Markdown은 본문에 끼워 넣을 조각이다.
type WikiFile struct {
	Name     string `json:"name"`
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Markdown string `json:"markdown"`
}

// UploadWikiFile은 `POST .../wiki/files`(멀티파트 `file` 항목, 옵션 message=커밋 메시지)를 호출하고 올린
// 파일(`file`)을 돌려준다. 서버는 이름을 정리하고 같은 이름이 있으면 번호를 붙인다.
func (c *Client) UploadWikiFile(ctx context.Context, owner, project, fileName string, content io.Reader, message string) (*WikiFile, error) {
	path := wikiBasePath(owner, project) + "/files"
	if message != "" {
		path += "?message=" + url.QueryEscape(message)
	}
	var out struct {
		File WikiFile `json:"file"`
	}
	if err := c.UploadMultipartJSON(ctx, path, "file", fileName, content, &out); err != nil {
		return nil, err
	}
	return &out.File, nil
}

// DownloadWikiFile은 `GET .../wiki/files/{name}`의 내용을 그대로 돌려준다.
func (c *Client) DownloadWikiFile(ctx context.Context, owner, project, name string) ([]byte, error) {
	return c.DownloadRaw(ctx, wikiBasePath(owner, project)+"/files/"+url.PathEscape(name))
}
