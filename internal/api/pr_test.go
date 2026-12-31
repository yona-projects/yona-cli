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

// 명세(`PullRequestDetail`)와 같은 모양의 풀 리퀘스트 한 건.
const prDetailJSON = `{"number":5,"id":55,"title":"기능","body":null,"state":"open",
 "author":{"loginId":"alice","name":"앨리스"},"receiver":null,
 "fromProject":{"owner":"forker","name":"widgets"},"toProject":{"owner":"acme","name":"widgets"},
 "fromBranch":"feature","toBranch":"master","createdAt":"2026-10-30","updatedAt":null,"mergedAt":null,
 "mergeable":"clean","url":"http://x/acme/widgets/pullRequest/5",
 "assignees":[{"loginId":"bob","name":"밥"}],"labels":[{"id":2,"labelName":"bug","labelColor":"#f00","category":"Type"}],
 "requestedReviewers":[],"approvals":{"count":1,"required":2,"approvers":[{"loginId":"carol","name":"캐럴"}]},
 "mergeMethod":null,"mergeMethods":{},"isMerging":false,"isConflict":false}`

func TestListPullRequests_SendsSpecQueryAndDecodesPage(t *testing.T) {
	var gotPath string
	var gotQuery map[string][]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.Query()
		_, _ = w.Write([]byte(`{"page":1,"pageSize":15,"totalPages":1,"totalCount":1,"items":[` + prDetailJSON + `]}`))
	}))
	defer server.Close()

	page, err := NewClient(server.URL, "t").ListPullRequests(context.Background(), "acme", "widgets", PullRequestListOptions{
		State: "OPEN", Query: "버그", Author: "alice", Assignee: "bob", ReviewRequested: "carol", LabelIDs: []int64{2, 3}, Page: 2, Limit: 5,
	})

	require.NoError(t, err)
	assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/pullrequests", gotPath)
	assert.Equal(t, []string{"open"}, gotQuery["state"])
	assert.Equal(t, []string{"버그"}, gotQuery["q"])
	assert.Equal(t, []string{"alice"}, gotQuery["author"])
	assert.Equal(t, []string{"bob"}, gotQuery["assignee"])
	assert.Equal(t, []string{"carol"}, gotQuery["reviewRequested"])
	assert.Equal(t, []string{"2,3"}, gotQuery["labelIds"])
	assert.Equal(t, []string{"2"}, gotQuery["page"])
	assert.Equal(t, []string{"5"}, gotQuery["pageSize"])
	require.Len(t, page.Items, 1)
	assert.EqualValues(t, 5, page.Items[0].Number)
	assert.Equal(t, "forker", page.Items[0].FromProject.Owner)
	assert.Equal(t, "bug", page.Items[0].Labels[0].Name)
	assert.Equal(t, 2, page.Items[0].Approvals.Required)
}

func TestListPullRequests_OmitsEmptyOptions(t *testing.T) {
	var gotRaw string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRaw = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer server.Close()

	_, err := NewClient(server.URL, "t").ListPullRequests(context.Background(), "acme", "widgets", PullRequestListOptions{})

	require.NoError(t, err)
	assert.Equal(t, "", gotRaw)
}

func TestGetPullRequest_DecodesUnwrappedDetail(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/pullrequests/5", r.URL.Path)
		_, _ = w.Write([]byte(prDetailJSON))
	}))
	defer server.Close()

	pr, err := NewClient(server.URL, "t").GetPullRequest(context.Background(), "acme", "widgets", 5)

	require.NoError(t, err)
	assert.Equal(t, "기능", pr.Title)
	assert.Equal(t, "", pr.Body)
	assert.Equal(t, "alice", pr.Author.LoginID)
	assert.Nil(t, pr.Receiver)
}

func TestCreatePullRequest_SendsFromProjectAsOwnerAndName(t *testing.T) {
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(prDetailJSON))
	}))
	defer server.Close()

	pr, err := NewClient(server.URL, "t").CreatePullRequest(context.Background(), "acme", "widgets", CreatePullRequestRequest{
		Title: "기능", FromProject: &ProjectRef{Owner: "forker", Name: "widgets"}, FromBranch: "feature", ToBranch: "master",
	})

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"owner": "forker", "name": "widgets"}, gotBody["fromProject"])
	assert.Equal(t, "feature", gotBody["fromBranch"])
	assert.NotContains(t, gotBody, "fromProjectId")
	assert.EqualValues(t, 5, pr.Number)
}

func TestUpdatePullRequest_PatchesOnlyGivenFields(t *testing.T) {
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPatch, r.Method)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		_, _ = w.Write([]byte(prDetailJSON))
	}))
	defer server.Close()

	title := "새 제목"
	_, err := NewClient(server.URL, "t").UpdatePullRequest(context.Background(), "acme", "widgets", 5, UpdatePullRequestRequest{Title: &title})

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"title": "새 제목"}, gotBody)
}

func TestPullRequestStateTransitions_PostToActionPaths(t *testing.T) {
	var gotMethod, gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		_, _ = w.Write([]byte(prDetailJSON))
	}))
	defer server.Close()
	client := NewClient(server.URL, "t")
	base := "/-_-api/v1/owners/acme/projects/widgets/pullrequests/5/"

	_, err := client.MergePullRequest(context.Background(), "acme", "widgets", 5)
	require.NoError(t, err)
	assert.Equal(t, http.MethodPost, gotMethod)
	assert.Equal(t, base+"merge", gotPath)

	_, err = client.ClosePullRequest(context.Background(), "acme", "widgets", 5)
	require.NoError(t, err)
	assert.Equal(t, base+"close", gotPath)

	_, err = client.ReopenPullRequest(context.Background(), "acme", "widgets", 5)
	require.NoError(t, err)
	assert.Equal(t, base+"reopen", gotPath)
}

func TestGetPullRequestFiles_DecodesFilesWrapper(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/pullrequests/5/files", r.URL.Path)
		_, _ = w.Write([]byte(`{"files":[
			{"path":"b.txt","oldPath":"a.txt","status":"renamed","additions":1,"deletions":2,"binary":false,"patch":"@@ -1 +1 @@\n-x\n+y","truncated":false},
			{"path":"img.png","status":"added","additions":0,"deletions":0,"binary":true,"patch":null,"truncated":false}]}`))
	}))
	defer server.Close()

	files, err := NewClient(server.URL, "t").GetPullRequestFiles(context.Background(), "acme", "widgets", 5)

	require.NoError(t, err)
	require.Len(t, files, 2)
	assert.Equal(t, "renamed", files[0].Status)
	assert.Equal(t, "a.txt", files[0].OldPath)
	assert.Contains(t, files[0].Patch, "+y")
	assert.True(t, files[1].Binary)
	assert.Equal(t, "", files[1].Patch)
}

func TestAddPullRequestComment_PostsBodyAndDecodesThread(t *testing.T) {
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/pullrequests/5/comments", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"comment":{"id":9,"body":"댓글","pending":false,"author":{"loginId":"a","name":"a"}},"threadId":3}`))
	}))
	defer server.Close()

	out, err := NewClient(server.URL, "t").AddPullRequestComment(context.Background(), "acme", "widgets", 5, PullRequestCommentRequest{Body: "댓글"})

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"body": "댓글"}, gotBody)
	assert.EqualValues(t, 3, out.ThreadID)
	assert.EqualValues(t, 9, out.Comment.ID)
}

func TestSubmitPullRequestReview_PostsVerdictAndDecodesResponse(t *testing.T) {
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/pullrequests/5/reviews", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"review":{"id":4,"verdict":"APPROVED","body":"좋음","author":{"loginId":"a","name":"a"},"dismissed":false},"publishedComments":2}`))
	}))
	defer server.Close()

	out, err := NewClient(server.URL, "t").SubmitPullRequestReview(context.Background(), "acme", "widgets", 5,
		SubmitPullRequestReviewRequest{Verdict: ReviewApproved, Body: "좋음"})

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"verdict": "APPROVED", "body": "좋음"}, gotBody)
	assert.Equal(t, 2, out.PublishedComments)
	assert.Equal(t, "APPROVED", out.Review.Verdict)
}

func TestSetPullRequestAssignees_SendsLoginIDArrayAndEmptyArrayToClear(t *testing.T) {
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/pullrequests/5/assignees", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(data))
		_, _ = w.Write([]byte(prDetailJSON))
	}))
	defer server.Close()
	client := NewClient(server.URL, "t")

	_, err := client.SetPullRequestAssignees(context.Background(), "acme", "widgets", 5, []string{"bob"})
	require.NoError(t, err)
	_, err = client.SetPullRequestAssignees(context.Background(), "acme", "widgets", 5, nil)
	require.NoError(t, err)

	assert.Equal(t, []string{`{"assignees":["bob"]}`, `{"assignees":[]}`}, bodies)
}

func TestChangePullRequestLabels_SendsAttachingAndDetachingIDs(t *testing.T) {
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/owners/acme/projects/widgets/pullrequests/5/labels", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		_, _ = w.Write([]byte(prDetailJSON))
	}))
	defer server.Close()

	_, err := NewClient(server.URL, "t").ChangePullRequestLabels(context.Background(), "acme", "widgets", 5, []int64{2}, []int64{3})

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"attachingLabelIds": []interface{}{float64(2)}, "detachingLabelIds": []interface{}{float64(3)}}, gotBody)
}

func TestRequestAndCancelReviewer_UseRequestedReviewersPaths(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		gotBody = nil
		data, _ := io.ReadAll(r.Body)
		if len(data) > 0 {
			require.NoError(t, json.Unmarshal(data, &gotBody))
		}
		_, _ = w.Write([]byte(prDetailJSON))
	}))
	defer server.Close()
	client := NewClient(server.URL, "t")
	base := "/-_-api/v1/owners/acme/projects/widgets/pullrequests/5/requestedreviewers"

	_, err := client.RequestPullRequestReviewer(context.Background(), "acme", "widgets", 5, "carol")
	require.NoError(t, err)
	assert.Equal(t, http.MethodPost, gotMethod)
	assert.Equal(t, base, gotPath)
	assert.Equal(t, map[string]interface{}{"reviewer": "carol"}, gotBody)

	_, err = client.CancelPullRequestReviewer(context.Background(), "acme", "widgets", 5, "carol")
	require.NoError(t, err)
	assert.Equal(t, http.MethodDelete, gotMethod)
	assert.Equal(t, base+"/carol", gotPath)
}

func TestListPullRequests_SendsMagpieWindowAndSort(t *testing.T) {
	var gotQuery map[string][]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		_, _ = w.Write([]byte(`{"items":[{"number":3,"id":33,"title":"t","state":"merged","createdAt":"c","updatedAt":"u","mergedAt":"m","url":"/z","authorFirstTime":true}]}`))
	}))
	defer server.Close()

	page, err := NewClient(server.URL, "t").ListPullRequests(context.Background(), "acme", "widgets", PullRequestListOptions{
		State: "merged", CreatedSince: "2026-01-01", CreatedUntil: "2026-02-01", UpdatedBefore: "2026-03-01", MergedSince: "2026-01-10", MergedUntil: "2026-01-20", Sort: "updated",
	})

	require.NoError(t, err)
	assert.Equal(t, []string{"merged"}, gotQuery["state"])
	assert.Equal(t, []string{"2026-01-01"}, gotQuery["createdSince"])
	assert.Equal(t, []string{"2026-02-01"}, gotQuery["createdUntil"])
	assert.Equal(t, []string{"2026-03-01"}, gotQuery["updatedBefore"])
	assert.Equal(t, []string{"2026-01-10"}, gotQuery["mergedSince"])
	assert.Equal(t, []string{"2026-01-20"}, gotQuery["mergedUntil"])
	assert.Equal(t, []string{"updated"}, gotQuery["sort"])
	require.Len(t, page.Items, 1)
	require.NotNil(t, page.Items[0].AuthorFirstTime)
	assert.True(t, *page.Items[0].AuthorFirstTime)
}

func TestMergePullRequestWith_SendsMethodTitleAndMessage(t *testing.T) {
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`{"number":4,"id":44,"title":"t","state":"merged","mergeMethod":"squash","mergedCommitIdTo":"abc123"}`))
	}))
	defer server.Close()

	pr, err := NewClient(server.URL, "t").MergePullRequestWith(context.Background(), "acme", "widgets", 4, MergeOptions{Method: "squash", CommitTitle: "제목", CommitMessage: "본문"})

	require.NoError(t, err)
	assert.Equal(t, map[string]any{"method": "squash", "commitTitle": "제목", "commitMessage": "본문"}, gotBody)
	assert.Equal(t, "squash", *pr.MergeMethod)
	assert.Equal(t, "abc123", *pr.MergedCommitIDTo)
}

func TestMergePullRequestWith_OmitsBodyWhenNoOptions(t *testing.T) {
	var gotLength int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotLength = r.ContentLength
		_, _ = w.Write([]byte(`{"number":4,"id":44,"title":"t","state":"merged"}`))
	}))
	defer server.Close()

	_, err := NewClient(server.URL, "t").MergePullRequestWith(context.Background(), "acme", "widgets", 4, MergeOptions{})

	require.NoError(t, err)
	assert.LessOrEqual(t, gotLength, int64(0))
}
