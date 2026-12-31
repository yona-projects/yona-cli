package api

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// SearchAuthor는 검색 결과의 작성자(`SearchAuthor`)다.
type SearchAuthor struct {
	LoginID string `json:"loginId"`
	Name    string `json:"name"`
}

// SearchItem은 검색 결과 한 항목(`SearchItem`)이다. 어떤 필드가 채워지는지는 검색 종류에 따라
// 다르다. 이슈는 Number, Title, URL, Project(`소유자/이름`), Author, CreatedAt이고, 프로젝트는
// Owner, Name, Overview, OriginalProject(포크의 원본), CreatedAt이다.
type SearchItem struct {
	Number          *int64              `json:"number,omitempty"`
	Title           string              `json:"title,omitempty"`
	URL             string              `json:"url,omitempty"`
	Snippets        []string            `json:"snippets,omitempty"`
	Project         string              `json:"project,omitempty"`
	Author          *SearchAuthor       `json:"author,omitempty"`
	CreatedAt       string              `json:"createdAt,omitempty"`
	LoginID         string              `json:"loginId,omitempty"`
	Name            string              `json:"name,omitempty"`
	Owner           string              `json:"owner,omitempty"`
	Overview        string              `json:"overview,omitempty"`
	OriginalProject *OriginalProjectRef `json:"originalProject,omitempty"`
}

// SearchPage는 사이트 전체 검색(`GET /search`)의 응답 `SearchResponse`다. SearchType은 서버가
// 확정한 검색 종류이고 쪽 번호는 1부터이며 한 쪽은 20개이다.
type SearchPage struct {
	Keyword    string       `json:"keyword"`
	SearchType string       `json:"searchType"`
	Items      []SearchItem `json:"items"`
	Page       int          `json:"page"`
	TotalPages int          `json:"totalPages"`
}

// 검색 종류 값이다(`GET /search`의 `searchType`).
const (
	SearchTypeIssue   = "issue"
	SearchTypeProject = "project"
)

// SearchIssues는 `GET /search?searchType=issue&keyword=`를 호출한다. page가 0이면 첫 쪽이다.
func (c *Client) SearchIssues(ctx context.Context, keyword string, page int) (*SearchPage, error) {
	return c.search(ctx, SearchTypeIssue, keyword, page)
}

// SearchProjects는 `GET /search?searchType=project&keyword=`를 호출한다.
func (c *Client) SearchProjects(ctx context.Context, keyword string, page int) (*SearchPage, error) {
	return c.search(ctx, SearchTypeProject, keyword, page)
}

func (c *Client) search(ctx context.Context, searchType, keyword string, page int) (*SearchPage, error) {
	q := url.Values{"searchType": {searchType}, "keyword": {keyword}}
	if page > 0 {
		q.Set("pageNum", strconv.Itoa(page))
	}
	var out SearchPage
	if err := c.DoJSON(ctx, http.MethodGet, apiPrefix+"/search"+encodeQuery(q), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PullRequestSearchPage는 풀 리퀘스트 검색(`GET /search/pullrequests`)의 응답
// `PullRequestSearchResponse`다. 항목은 목록과 같은 PullRequest 모양이다.
type PullRequestSearchPage struct {
	Keyword    string        `json:"keyword"`
	State      string        `json:"state"`
	Page       int           `json:"page"`
	PageSize   int           `json:"pageSize"`
	TotalPages int           `json:"totalPages"`
	TotalCount int64         `json:"totalCount"`
	Items      []PullRequest `json:"items"`
}

// SearchPullRequests는 `GET /search/pullrequests?keyword=`를 호출한다. 토큰 주인이 읽을 수 있는
// 프로젝트(받는 쪽)의 풀 리퀘스트만 나온다. state는 `all`, `open`, `closed`이며 비우면 서버
// 기본값이다.
func (c *Client) SearchPullRequests(ctx context.Context, keyword, state string, page int) (*PullRequestSearchPage, error) {
	q := url.Values{"keyword": {keyword}}
	if state != "" {
		q.Set("state", strings.ToLower(state))
	}
	if page > 0 {
		q.Set("pageNum", strconv.Itoa(page))
	}
	var out PullRequestSearchPage
	if err := c.DoJSON(ctx, http.MethodGet, apiPrefix+"/search/pullrequests"+encodeQuery(q), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
