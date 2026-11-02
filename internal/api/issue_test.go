package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 명세(`IssueResult`/`IssueDetail`)와 같은 모양의 이슈 한 건이다.
const issueResultJSON = `{"result":{"number":3,"id":33,"title":"제목","type":"ISSUE_POST",
 "author":{"loginId":"alice","name":"앨리스","email":"a@example.com"},"createdAt":"2026-10-30","updatedAt":"",
 "body":"본문","owner":"acme","projectName":"widgets",
 "assignees":[{"loginId":"bob","name":"밥"}],"state":"OPEN",
 "labels":[{"labelName":"bug","labelColor":"#f00","category":"Type"}],
 "milestoneId":5,"milestoneTitle":"1.0","dueDate":null,"refUrl":"http://x/acme/widgets/issue/3",
 "attachments":[],"comments":[{"id":1,"type":"ISSUE_COMMENT","author":{"loginId":"bob","name":"밥"},"createdAt":"x","body":"댓글"}],
 "events":[]}}`

func TestListIssues_SendsSpecQueryAndDecodesPage(t *testing.T) {
	var gotPath string
	var gotQuery map[string][]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.Query()
		_, _ = w.Write([]byte(`{"page":1,"pageSize":5,"totalPages":1,"totalCount":1,"items":[
			{"number":1,"id":11,"title":"버그","state":"open","author":{"loginId":"alice","name":"앨리스"},
			 "assignees":[],"labels":[{"id":2,"labelName":"bug","labelColor":"#f00"}],"milestone":null,
			 "createdAt":"a","updatedAt":"b","dueDate":null,"numOfComments":2,"url":"/acme/widgets/issue/1"}]}`))
	}))
	defer server.Close()

	page, err := NewClient(server.URL, "t").ListIssues(context.Background(), "acme", "widgets", IssueListOptions{
		State: "OPEN", Assignee: "bob", Author: "alice", LabelIDs: []int64{2, 7}, Page: 2, Limit: 5,
	})

	require.NoError(t, err)
	assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/issues", gotPath)
	assert.Equal(t, []string{"open"}, gotQuery["state"])
	assert.Equal(t, []string{"bob"}, gotQuery["assignee"])
	assert.Equal(t, []string{"alice"}, gotQuery["author"])
	assert.Equal(t, []string{"2,7"}, gotQuery["labelIds"])
	assert.Equal(t, []string{"2"}, gotQuery["page"])
	assert.Equal(t, []string{"5"}, gotQuery["pageSize"])
	assert.NotContains(t, gotQuery, "size")
	require.Len(t, page.Items, 1)
	assert.EqualValues(t, 1, page.Items[0].Number)
	assert.Equal(t, "open", page.Items[0].State)
	assert.Nil(t, page.Items[0].Milestone)
	assert.Equal(t, 2, page.Items[0].NumOfComments)
}

func TestListIssues_OmitsEmptyOptions(t *testing.T) {
	var gotRaw string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRaw = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer server.Close()

	_, err := NewClient(server.URL, "t").ListIssues(context.Background(), "acme", "widgets", IssueListOptions{})

	require.NoError(t, err)
	assert.Equal(t, "", gotRaw)
}

func TestGetIssue_UnwrapsResult(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/issues/3", r.URL.Path)
		_, _ = w.Write([]byte(issueResultJSON))
	}))
	defer server.Close()

	issue, err := NewClient(server.URL, "t").GetIssue(context.Background(), "acme", "widgets", 3)

	require.NoError(t, err)
	assert.Equal(t, "제목", issue.Title)
	assert.Equal(t, "OPEN", issue.State)
	assert.Equal(t, "alice", issue.Author.LoginID)
	assert.Equal(t, "bob", issue.Assignees[0].LoginID)
	assert.Equal(t, "bug", issue.Labels[0].Name)
	assert.EqualValues(t, 5, *issue.MilestoneID)
	assert.Equal(t, "댓글", issue.Comments[0].Body)
}

// 서버는 이슈를 {"issues": [...]} 배열로 받고 만든 이슈의 주소만 돌려준다.
func TestCreateIssue_PostsIssuesArrayAndReadsNumberFromLocation(t *testing.T) {
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/issues", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`[{"status":201,"location":"/acme/widgets/issue/9"}]`))
	}))
	defer server.Close()

	number, err := NewClient(server.URL, "t").CreateIssue(context.Background(), "acme", "widgets", CreateIssueItem{Title: "새 이슈", Body: "본문"})

	require.NoError(t, err)
	assert.EqualValues(t, 9, number)
	issues := gotBody["issues"].([]interface{})
	require.Len(t, issues, 1)
	item := issues[0].(map[string]interface{})
	assert.Equal(t, "새 이슈", item["title"])
	assert.Equal(t, "본문", item["body"])
	assert.Contains(t, item, "createdAt") // 서버가 비워 두지 않도록 CLI가 항상 보낸다
}

func TestCreatedLocation_NumberFailsOnUnexpectedLocation(t *testing.T) {
	_, err := CreatedLocation{Location: "/acme/widgets/issue/abc"}.Number()

	require.Error(t, err)
}

func TestUpdateIssue_PatchesOnlyGivenFieldsAndKeepsEmptyArrays(t *testing.T) {
	var gotRaw string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPatch, r.Method)
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/issues/3", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		gotRaw = string(data)
		_, _ = w.Write([]byte(issueResultJSON))
	}))
	defer server.Close()

	title := "새 제목"
	noAssignees := []string{}
	labels := []int64{2}
	issue, err := NewClient(server.URL, "t").UpdateIssue(context.Background(), "acme", "widgets", 3,
		UpdateIssueRequest{Title: &title, Assignees: &noAssignees, Labels: &labels})

	require.NoError(t, err)
	assert.JSONEq(t, `{"title":"새 제목","assignees":[],"labels":[2]}`, gotRaw)
	assert.EqualValues(t, 3, issue.Number)
}

func TestCloseAndReopenIssue_PatchOnlyState(t *testing.T) {
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPatch, r.Method)
		data, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(data))
		_, _ = w.Write([]byte(issueResultJSON))
	}))
	defer server.Close()
	client := NewClient(server.URL, "t")

	_, err := client.CloseIssue(context.Background(), "acme", "widgets", 3)
	require.NoError(t, err)
	_, err = client.ReopenIssue(context.Background(), "acme", "widgets", 3)
	require.NoError(t, err)

	assert.Equal(t, []string{`{"state":"closed"}`, `{"state":"open"}`}, bodies)
}

func TestAddIssueComment_PostsCommentField(t *testing.T) {
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/issues/3/comments", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(issueResultJSON))
	}))
	defer server.Close()

	_, err := NewClient(server.URL, "t").AddIssueComment(context.Background(), "acme", "widgets", 3, IssueCommentRequest{Comment: "댓글"})

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"comment": "댓글"}, gotBody)
}

func TestTransferIssue_PostsTargetOwnerAndProject(t *testing.T) {
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/issues/3/transfer", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		_, _ = w.Write([]byte(issueResultJSON))
	}))
	defer server.Close()

	_, err := NewClient(server.URL, "t").TransferIssue(context.Background(), "acme", "widgets", 3, TransferIssueRequest{TargetOwner: "acme", TargetProject: "other"})

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"targetOwner": "acme", "targetProject": "other"}, gotBody)
}

func TestListIssues_SendsCreatedWindowAndDecodesMagpieFields(t *testing.T) {
	var gotQuery map[string][]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		_, _ = w.Write([]byte(`{"items":[{"number":1,"id":11,"title":"닫힘","state":"closed","author":{"loginId":"a","name":"a"},"assignees":[],"labels":[],
			"createdAt":"c","updatedAt":"u","numOfComments":0,"url":"/x","closedAt":"2026-01-20T09:00:00Z","authorFirstTime":true},
			{"number":2,"id":12,"title":"열림","state":"open","author":{"loginId":"a","name":"a"},"assignees":[],"labels":[],
			"createdAt":"c","updatedAt":"u","numOfComments":0,"url":"/y","closedAt":null,"authorFirstTime":false}]}`))
	}))
	defer server.Close()

	page, err := NewClient(server.URL, "t").ListIssues(context.Background(), "acme", "widgets", IssueListOptions{
		State: "all", CreatedSince: "2026-02-01", CreatedUntil: "2026-03-01T00:00:00Z",
	})

	require.NoError(t, err)
	assert.Equal(t, []string{"2026-02-01"}, gotQuery["createdSince"])
	assert.Equal(t, []string{"2026-03-01T00:00:00Z"}, gotQuery["createdUntil"])
	require.Len(t, page.Items, 2)
	require.NotNil(t, page.Items[0].ClosedAt)
	assert.Equal(t, "2026-01-20T09:00:00Z", *page.Items[0].ClosedAt)
	require.NotNil(t, page.Items[0].AuthorFirstTime)
	assert.True(t, *page.Items[0].AuthorFirstTime)
	assert.Nil(t, page.Items[1].ClosedAt)
	require.NotNil(t, page.Items[1].AuthorFirstTime)
	assert.False(t, *page.Items[1].AuthorFirstTime)
}

func TestCreateIssue_SendsCreatedAtInServerFormat(t *testing.T) {
	var gotBody map[string][]map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`[{"status":201,"location":"/acme/widgets/issue/7"}]`))
	}))
	defer server.Close()

	number, err := NewClient(server.URL, "t").CreateIssue(context.Background(), "acme", "widgets", CreateIssueItem{Title: "제목", Body: "본문"})

	require.NoError(t, err)
	assert.EqualValues(t, 7, number)
	require.Len(t, gotBody["issues"], 1)
	// 서버(v1.6 계약)는 `createdAt`이 없으면 만든 시각을 비워 두므로 CLI가 항상 보낸다. 형식은 `yyyy-MM-dd a hh:mm:ss Z`(영어 AM/PM)이다.
	assert.Regexp(t, `^\d{4}-\d{2}-\d{2} (AM|PM) \d{2}:\d{2}:\d{2} [+-]\d{4}$`, gotBody["issues"][0]["createdAt"])
}

func TestCreateIssue_KeepsExplicitCreatedAt(t *testing.T) {
	var gotBody map[string][]map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`[{"status":201,"location":"/acme/widgets/issue/8"}]`))
	}))
	defer server.Close()

	_, err := NewClient(server.URL, "t").CreateIssue(context.Background(), "acme", "widgets", CreateIssueItem{Title: "t", CreatedAt: "2026-01-01 AM 09:00:00 +0000"})

	require.NoError(t, err)
	assert.Equal(t, "2026-01-01 AM 09:00:00 +0000", gotBody["issues"][0]["createdAt"])
}
