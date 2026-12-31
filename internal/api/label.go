package api

import (
	"context"
	"fmt"
	"github.com/yona-projects/yona-cli/internal/textsafe"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Label은 서버의 `LabelDetail`(프로젝트의 라벨)과 필드가 같다. 라벨 목록(`GET $P/labels`)의
// 각 항목과 라벨 수정 응답(`PATCH $P/labels/{labelId}`)의 `result`가 이 모양이다.
type Label struct {
	ID          int64   `json:"id"`
	Name        string  `json:"labelName"`
	Color       string  `json:"labelColor"`
	Category    *string `json:"category,omitempty"`
	CategoryID  *int64  `json:"categoryId,omitempty"`
	IsExclusive bool    `json:"isExclusive"`
}

// CategoryName은 분류 이름을 돌려준다(분류가 없으면 빈 문자열).
func (l Label) CategoryName() string {
	if l.Category == nil {
		return ""
	}
	return *l.Category
}

// LabelByName은 서버의 `LabelByName`이다. 라벨 만들기 본문의 한 항목이며 번호가 아니라 이름과
// 색과 분류 이름으로 라벨을 가리킨다.
type LabelByName struct {
	Name     string `json:"labelName"`
	Color    string `json:"labelColor"`
	Category string `json:"category"`
}

// CreateLabelRequest는 `POST $P/labels`의 본문 `LabelsCreateRequest`다. 서버는 라벨을 한 번에
// 여러 개 받는다. 분류가 없으면 서버가 단일 선택이 아닌 분류로 만들며 이를 바꾸는 필드는 없다.
type CreateLabelRequest struct {
	Labels []LabelByName `json:"labels"`
}

// LabelCreatedItem은 라벨 만들기 응답의 항목이다. 항목마다 만들었으면 Status가 201, 같은 분류에
// 같은 이름이 이미 있으면 409이며 전체 응답은 항상 201이다. 서버는 만든 라벨의 번호를 돌려주지
// 않으므로 번호가 필요하면 목록을 다시 읽는다.
type LabelCreatedItem struct {
	Status   int    `json:"status"`
	Label    string `json:"label,omitempty"`
	Category string `json:"category,omitempty"`
	Color    string `json:"labelColor,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Message  string `json:"message,omitempty"`
}

// UpdateLabelRequest는 `PATCH $P/labels/{labelId}`의 본문 `LabelPatchRequest`다. 보낸 항목만
// 바뀌므로 바꾸지 않을 항목은 nil로 둔다. 분류는 번호가 아니라 이름으로 가리키며 없는 이름이면
// 서버가 새로 만든다.
type UpdateLabelRequest struct {
	Name     *string `json:"labelName,omitempty"`
	Color    *string `json:"labelColor,omitempty"`
	Category *string `json:"category,omitempty"`
}

func labelsBasePath(owner, project string) string {
	return projectPath(owner, project) + "/labels"
}

// ListLabels는 `GET $P/labels`를 호출한다. 응답은 `{"labels": [...]}`이며 분류 이름, 라벨 이름
// 순서로 정렬되어 있다.
func (c *Client) ListLabels(ctx context.Context, owner, project string) ([]Label, error) {
	var out struct {
		Labels []Label `json:"labels"`
	}
	if err := c.DoJSON(ctx, http.MethodGet, labelsBasePath(owner, project), nil, &out); err != nil {
		return nil, err
	}
	return out.Labels, nil
}

// CreateLabels는 `POST $P/labels`를 호출한다. 항목마다 결과(201 만듦, 409 이미 있음)를 돌려준다.
func (c *Client) CreateLabels(ctx context.Context, owner, project string, req CreateLabelRequest) ([]LabelCreatedItem, error) {
	var out []LabelCreatedItem
	if err := c.DoJSON(ctx, http.MethodPost, labelsBasePath(owner, project), req, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateLabel은 `PATCH $P/labels/{labelId}`를 호출하고 고친 라벨(`result`)을 돌려준다.
func (c *Client) UpdateLabel(ctx context.Context, owner, project string, id int64, req UpdateLabelRequest) (*Label, error) {
	var out struct {
		Result Label `json:"result"`
	}
	path := labelsBasePath(owner, project) + "/" + strconv.FormatInt(id, 10)
	if err := c.DoJSON(ctx, http.MethodPatch, path, req, &out); err != nil {
		return nil, err
	}
	return &out.Result, nil
}

// DeleteLabel은 `DELETE $P/labels/{labelId}`를 호출한다(성공하면 204).
func (c *Client) DeleteLabel(ctx context.Context, owner, project string, id int64) error {
	path := labelsBasePath(owner, project) + "/" + strconv.FormatInt(id, 10)
	return c.DoJSON(ctx, http.MethodDelete, path, nil, nil)
}

// ResolveLabelIDs는 라벨 이름들을 프로젝트의 라벨 번호로 바꾼다(목록은 한 번만 읽는다). 서버는
// 이슈와 풀 리퀘스트의 라벨을 번호(`labels`, `labelIds`, `attachingLabelIds`)로만 받으므로,
// 사람이 입력하는 이름을 번호로 바꿀 때 쓴다. 분류가 달라 이름이 같은 라벨이 여럿이면 `분류/이름`으로 정하게
// 한다. 먼저 나오는 것을 고르면 붙어 있지 않은 라벨을 떼고 성공한 것으로 끝난다. 없는 이름이 하나라도 있으면 오류다.
func (c *Client) ResolveLabelIDs(ctx context.Context, owner, project string, names []string) ([]int64, error) {
	labels, err := c.ListLabels(ctx, owner, project)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(names))
	for _, name := range names {
		var named, qualified []Label
		for _, l := range labels {
			if l.Name == name {
				named = append(named, l)
			}
			if l.CategoryName()+"/"+l.Name == name {
				qualified = append(qualified, l)
			}
		}
		if len(named) == 0 {
			named = qualified
		}
		switch len(named) {
		case 0:
			return nil, fmt.Errorf("라벨 %q를 찾을 수 없습니다(프로젝트에 먼저 `yona label create`로 만들어야 합니다)", name)
		case 1:
			ids = append(ids, named[0].ID)
		default:
			choices := make([]string, len(named))
			for i, l := range named {
				choices[i] = l.CategoryName() + "/" + l.Name
			}
			return nil, fmt.Errorf("이름이 %q인 라벨이 여럿입니다. `분류/이름`으로 적으세요: %s", name, textsafe.VisibleName(strings.Join(choices, ", ")))
		}
	}
	return ids, nil
}

// encodeQuery는 비어 있지 않은 쿼리를 "?a=b" 꼴로 돌려준다(비었으면 빈 문자열).
func encodeQuery(q url.Values) string {
	if encoded := q.Encode(); encoded != "" {
		return "?" + encoded
	}
	return ""
}
