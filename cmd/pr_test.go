package cmd

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yona-projects/yona-cli/internal/api"
)

const prBase = "/-_-api/v1/owners/acme/projects/widgets/pullrequests"

// 명세(`PullRequestDetail`)와 같은 모양의 풀 리퀘스트 한 건을 만든다.
func prJSON(number int, title, state string) string {
	return `{"number":` + itoa(number) + `,"id":9,"title":"` + title + `","body":"설명","state":"` + state + `",
 "author":{"loginId":"alice","name":"앨리스"},"receiver":null,
 "fromProject":{"owner":"forker","name":"widgets"},"toProject":{"owner":"acme","name":"widgets"},
 "fromBranch":"feature","toBranch":"main","createdAt":"2026-10-30","updatedAt":null,"mergedAt":null,
 "mergeable":"clean","url":"u","assignees":[],"labels":[],"requestedReviewers":[],
 "approvals":{"count":0,"required":0,"approvers":[]},"mergeMethod":null,"mergeMethods":{},"isMerging":false,"isConflict":false}`
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func prPage(items ...string) string {
	return `{"page":1,"pageSize":15,"totalPages":1,"totalCount":` + itoa(len(items)) + `,"items":[` + strings.Join(items, ",") + `]}`
}

func TestPRList_PrintsTable(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, prBase, r.URL.Path)
		_, _ = w.Write([]byte(prPage(prJSON(1, "기능 추가", "open"))))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "pr", "list", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "#1")
	assert.Contains(t, out, "open")
	assert.Contains(t, out, "기능 추가")
}

// 새 조건(q, author, assignee, reviewRequested, labelIds)과 쪽 나누기를 서버에 그대로 보낸다.
// 라벨은 이름을 받아 프로젝트의 라벨 번호로 바꿔 보낸다.
func TestPRList_FlagsPassSpecQueryParams(t *testing.T) {
	isolateConfigDir(t)
	var gotQuery map[string][]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/labels") {
			_, _ = w.Write([]byte(`{"labels":[{"id":4,"labelName":"bug","labelColor":"#f00","isExclusive":false}]}`))
			return
		}
		gotQuery = r.URL.Query()
		_, _ = w.Write([]byte(prPage()))
	}))
	defer server.Close()

	_, err := runCLI(t, "", "pr", "list", "--server", server.URL, "--token", "t", "--repo", "acme/widgets",
		"--state", "closed", "--author", "alice", "--assignee", "bob", "--review-requested", "carol",
		"--search", "버그", "--label", "bug", "-L", "5", "--page", "2")

	require.NoError(t, err)
	assert.Equal(t, []string{"closed"}, gotQuery["state"])
	assert.Equal(t, []string{"alice"}, gotQuery["author"])
	assert.Equal(t, []string{"bob"}, gotQuery["assignee"])
	assert.Equal(t, []string{"carol"}, gotQuery["reviewRequested"])
	assert.Equal(t, []string{"버그"}, gotQuery["q"])
	assert.Equal(t, []string{"4"}, gotQuery["labelIds"])
	assert.Equal(t, []string{"5"}, gotQuery["pageSize"])
	assert.Equal(t, []string{"2"}, gotQuery["page"])
}

func TestPRList_JSONFlagPicksItemFields(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(prPage(prJSON(1, "기능", "open"))))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "pr", "list", "--server", server.URL, "--token", "t", "--repo", "acme/widgets", "--json", "number,title")

	require.NoError(t, err)
	assert.Contains(t, out, `"title": "기능"`)
	assert.NotContains(t, out, "fromBranch")
}

func TestPRView_PrintsDetail(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, prBase+"/5", r.URL.Path)
		_, _ = w.Write([]byte(prJSON(5, "제목", "open")))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "pr", "view", "5", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "#5 제목")
	assert.Contains(t, out, "feature -> main")
	assert.Contains(t, out, "설명")
}

// --from은 번호를 조회하지 않고 fromProject({owner, name})로 그대로 보낸다.
func TestPRCreate_SendsFromProjectAsOwnerAndName(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]any
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(prJSON(10, "새 PR", "open")))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "pr", "create", "--server", server.URL, "--token", "t", "--repo", "acme/widgets",
		"--title", "새 PR", "--from", "forker/widgets", "--from-branch", "feature", "--to-branch", "main")

	require.NoError(t, err)
	assert.Equal(t, []string{"POST " + prBase}, requests)
	assert.Contains(t, out, "#10")
	assert.Equal(t, map[string]any{"owner": "forker", "name": "widgets"}, gotBody["fromProject"])
	assert.Equal(t, "feature", gotBody["fromBranch"])
	assert.Equal(t, "main", gotBody["toBranch"])
}

func TestPRCreate_RequiresFrom(t *testing.T) {
	isolateConfigDir(t)

	_, err := runCLI(t, "", "pr", "create", "--server", "http://unused.invalid", "--token", "t", "--repo", "acme/widgets",
		"--title", "새 PR", "--from-branch", "feature", "--to-branch", "main")

	require.Error(t, err)
}

func TestPRMerge_ReportsSuccess(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, prBase+"/1/merge", r.URL.Path)
		_, _ = w.Write([]byte(prJSON(1, "기능", "merged")))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "pr", "merge", "1", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "머지했습니다")
}

// 충돌이나 규칙 묶음 조건은 서버가 409와 이유를 돌려주므로 오류로 전달된다.
func TestPRMerge_ConflictSurfacesServerMessage(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"message":"충돌이 있어 병합할 수 없습니다"}`))
	}))
	defer server.Close()

	_, err := runCLI(t, "", "pr", "merge", "1", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "409")
	assert.Contains(t, err.Error(), "충돌이 있어 병합할 수 없습니다")
}

// 판정 플래그 없이 review를 부르면 옛 자기 등록 동작 대신 사용법 오류를 낸다.
func TestPRReview_WithoutVerdictFlagIsUsageError(t *testing.T) {
	isolateConfigDir(t)

	_, err := runCLI(t, "", "pr", "review", "1", "--server", "http://unused.invalid", "--token", "t", "--repo", "acme/widgets")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "--approve")
}

func TestPRReviewer_OldSubcommandIsGone(t *testing.T) {
	isolateConfigDir(t)

	_, err := runCLI(t, "", "pr", "reviewer", "add", "1", "--server", "http://unused.invalid", "--token", "t", "--repo", "acme/widgets")

	require.Error(t, err)
}

// --add-reviewer/--remove-reviewer는 반복과 쉼표를 모두 받고 사용자마다 요청을 보낸다.
func TestPREdit_AddAndRemoveReviewersCallRequestedReviewers(t *testing.T) {
	isolateConfigDir(t)
	var requests []string
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+strings.TrimPrefix(r.URL.Path, prBase))
		data, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(data))
		_, _ = w.Write([]byte(prJSON(5, "제목", "open")))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "pr", "edit", "5", "--server", server.URL, "--token", "t", "--repo", "acme/widgets",
		"--add-reviewer", "carol,dave", "--add-reviewer", "erin", "--remove-reviewer", "frank", "--title", "새 제목")

	require.NoError(t, err)
	assert.Equal(t, []string{
		"PATCH /5",
		"POST /5/requestedreviewers", "POST /5/requestedreviewers", "POST /5/requestedreviewers",
		"DELETE /5/requestedreviewers/frank",
	}, requests)
	assert.JSONEq(t, `{"reviewer":"carol"}`, bodies[1])
	assert.JSONEq(t, `{"reviewer":"dave"}`, bodies[2])
	assert.JSONEq(t, `{"reviewer":"erin"}`, bodies[3])
	assert.Contains(t, out, "수정")
}

// reviewServer는 리뷰 제출 요청의 본문을 gotBody에 담는다.
func reviewServer(t *testing.T, gotBody *map[string]interface{}) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, prBase+"/1/reviews", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"review":{"id":1,"verdict":"APPROVED","author":{"loginId":"a","name":"a"},"dismissed":false},"publishedComments":0}`))
	}))
	t.Cleanup(server.Close)
	return server
}

func TestPRReview_ApproveSubmitsApprovedVerdict(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	server := reviewServer(t, &gotBody)

	out, err := runCLI(t, "", "pr", "review", "1", "--approve", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"verdict": "APPROVED"}, gotBody)
	assert.Contains(t, out, "승인")
}

func TestPRReview_RequestChangesRequiresBody(t *testing.T) {
	isolateConfigDir(t)

	_, err := runCLI(t, "", "pr", "review", "1", "--request-changes", "--server", "http://unused.invalid", "--token", "t", "--repo", "acme/widgets")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "--body")
}

func TestPRReview_RequestChangesSubmitsChangesRequestedVerdictWithBody(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	server := reviewServer(t, &gotBody)

	out, err := runCLI(t, "", "pr", "review", "1", "--request-changes", "--body", "테스트를 추가해 주세요",
		"--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"verdict": "CHANGES_REQUESTED", "body": "테스트를 추가해 주세요"}, gotBody)
	assert.Contains(t, out, "변경 요청")
}

func TestPRReview_CommentSubmitsCommentedVerdictWithBody(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	server := reviewServer(t, &gotBody)

	out, err := runCLI(t, "", "pr", "review", "1", "--comment", "--body", "의견입니다",
		"--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"verdict": "COMMENTED", "body": "의견입니다"}, gotBody)
	assert.Contains(t, out, "코멘트")
}

func TestPRReview_MultipleVerdictFlagsRejected(t *testing.T) {
	isolateConfigDir(t)

	_, err := runCLI(t, "", "pr", "review", "1", "--approve", "--request-changes", "--body", "x",
		"--server", "http://unused.invalid", "--token", "t", "--repo", "acme/widgets")

	require.Error(t, err)
}

// 자기 자신의 PR 승인은 서버가 {"message": ...}로 거부한다 — 그 이유가 사용자에게 보여야 한다.
func TestPRReview_SelfApproveErrorSurfacesServerMessage(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"자기 자신의 풀 리퀘스트는 승인하거나 변경을 요청할 수 없습니다."}`))
	}))
	defer server.Close()

	_, err := runCLI(t, "", "pr", "review", "1", "--approve", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "자기 자신의 풀 리퀘스트는 승인")
}

// 서버가 보낸 항목만 고치므로 제목만 바꿀 때 현재 값을 읽어 오지 않는다.
func TestPREdit_PatchesOnlyTitleWithoutReadingCurrent(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	var methods []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		assert.Equal(t, prBase+"/5", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		_, _ = w.Write([]byte(prJSON(5, "새 제목", "open")))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "pr", "edit", "5", "--server", server.URL, "--token", "t", "--repo", "acme/widgets", "--title", "새 제목")

	require.NoError(t, err)
	assert.Equal(t, []string{http.MethodPatch}, methods)
	assert.Equal(t, map[string]interface{}{"title": "새 제목"}, gotBody)
	assert.Contains(t, out, "수정")
}

func TestPREdit_BodyOnlyPatchesBody(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		_, _ = w.Write([]byte(prJSON(5, "제목", "open")))
	}))
	defer server.Close()

	_, err := runCLI(t, "", "pr", "edit", "5", "--server", server.URL, "--token", "t", "--repo", "acme/widgets", "--body", "새 본문")

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"body": "새 본문"}, gotBody)
}

// 담당자는 로그인 ID 배열로 보낸다(번호를 조회하지 않는다).
func TestPREdit_AssigneeSendsLoginIDArray(t *testing.T) {
	isolateConfigDir(t)
	var requests []string
	var gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/assigneecandidates") {
			_, _ = w.Write([]byte(`{"users":[{"loginId":"bob"}]}`))
			return
		}
		requests = append(requests, r.Method+" "+r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		gotBody = string(data)
		_, _ = w.Write([]byte(prJSON(5, "제목", "open")))
	}))
	defer server.Close()

	_, err := runCLI(t, "", "pr", "edit", "5", "--server", server.URL, "--token", "t", "--repo", "acme/widgets", "--assignee", "bob")

	require.NoError(t, err)
	assert.Equal(t, []string{"POST " + prBase + "/5/assignees"}, requests)
	assert.JSONEq(t, `{"assignees":["bob"]}`, gotBody)
}

func TestPREdit_RemoveAssigneeSendsEmptyArray(t *testing.T) {
	isolateConfigDir(t)
	var gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, prBase+"/5/assignees", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		gotBody = string(data)
		_, _ = w.Write([]byte(prJSON(5, "제목", "open")))
	}))
	defer server.Close()

	_, err := runCLI(t, "", "pr", "edit", "5", "--server", server.URL, "--token", "t", "--repo", "acme/widgets", "--remove-assignee")

	require.NoError(t, err)
	assert.JSONEq(t, `{"assignees":[]}`, gotBody)
}

// 라벨 이름을 번호로 바꿔 붙일 것과 뗄 것을 한 번의 요청으로 보낸다.
func TestPREdit_AddAndRemoveLabelSendOneRequestWithIDs(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	var posts int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/labels"):
			_, _ = w.Write([]byte(`{"labels":[{"id":2,"labelName":"bug","labelColor":"#f00","isExclusive":false},{"id":3,"labelName":"old","labelColor":"#000","isExclusive":false}]}`))
		case r.Method == http.MethodPost:
			posts++
			assert.Equal(t, prBase+"/5/labels", r.URL.Path)
			data, _ := io.ReadAll(r.Body)
			require.NoError(t, json.Unmarshal(data, &gotBody))
			_, _ = w.Write([]byte(prJSON(5, "제목", "open")))
		default:
			t.Errorf("예상치 못한 요청: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	_, err := runCLI(t, "", "pr", "edit", "5", "--server", server.URL, "--token", "t", "--repo", "acme/widgets",
		"--add-label", "bug", "--remove-label", "old")

	require.NoError(t, err)
	assert.Equal(t, 1, posts)
	assert.Equal(t, map[string]interface{}{"attachingLabelIds": []interface{}{float64(2)}, "detachingLabelIds": []interface{}{float64(3)}}, gotBody)
}

func TestPREdit_RequiresAtLeastOneFlag(t *testing.T) {
	isolateConfigDir(t)

	_, err := runCLI(t, "", "pr", "edit", "5", "--server", "http://unused.invalid", "--token", "t", "--repo", "acme/widgets")

	require.Error(t, err)
}

func TestPRClose_PostsToClosePath(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, prBase+"/1/close", r.URL.Path)
		_, _ = w.Write([]byte(prJSON(1, "기능", "closed")))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "pr", "close", "1", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "닫았습니다")
}

func TestPRReopen_PostsToReopenPath(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, prBase+"/1/reopen", r.URL.Path)
		_, _ = w.Write([]byte(prJSON(1, "기능", "open")))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "pr", "reopen", "1", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "다시 열었습니다")
}

func TestPRDiff_PrintsChangedFilesAndPatch(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, prBase+"/1/files", r.URL.Path)
		_, _ = w.Write([]byte(`{"files":[
			{"path":"b.txt","oldPath":"a.txt","status":"renamed","additions":1,"deletions":1,"binary":false,"patch":"@@ -1 +1 @@\n-x\n+y","truncated":false},
			{"path":"logo.png","status":"added","additions":0,"deletions":0,"binary":true,"patch":null,"truncated":false}]}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "pr", "diff", "1", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "renamed\ta.txt -> b.txt")
	assert.Contains(t, out, "+y")
	assert.Contains(t, out, "added\tlogo.png -> logo.png")
}

func TestPRDiff_EmptyListPrintsPlaceholder(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"files":[],"number":5,"mergedCommitIdFrom":"a","mergedCommitIdTo":"a"}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "pr", "diff", "1", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "서버가 돌려준 변경 파일이 없습니다")
}

func TestPRComment_PostsBody(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, prBase+"/1/comments", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"comment":{"id":1,"body":"댓글","pending":false,"author":{"loginId":"a","name":"a"}},"threadId":2}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "pr", "comment", "1", "--server", server.URL, "--token", "t", "--repo", "acme/widgets", "--body", "댓글")

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"body": "댓글"}, gotBody)
	assert.Contains(t, out, "댓글을 남겼습니다")
}

func TestPlanCheckout_ComputesRemoteURLBranchAndLocalBranch(t *testing.T) {
	pr := &api.PullRequest{
		FromBranch:  "refs/heads/feature",
		FromProject: api.ProjectRef{Owner: "bob", Name: "widgets"},
	}

	remoteURL, branch, localBranch, err := planCheckout(pr, "http://yona.example.com/", 7)

	require.NoError(t, err)
	assert.Equal(t, "http://yona.example.com/bob/widgets", remoteURL)
	assert.Equal(t, "feature", branch)
	assert.Equal(t, "pr-7", localBranch)
}

func TestPlanCheckout_ErrorsWhenFromProjectMissing(t *testing.T) {
	_, _, _, err := planCheckout(&api.PullRequest{FromBranch: "feature"}, "http://yona.example.com", 7)

	assert.Error(t, err)
}

func TestPRList_PassesMagpieWindowFlags(t *testing.T) {
	isolateConfigDir(t)
	var gotQuery map[string][]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer server.Close()

	_, err := runCLI(t, "", "pr", "list", "--server", server.URL, "--token", "t", "--repo", "acme/widgets", "--state", "merged",
		"--created-since", "2026-01-01", "--created-until", "2026-02-01", "--updated-before", "2026-03-01", "--merged-since", "2026-01-10", "--merged-until", "2026-01-20", "--sort", "updated")

	require.NoError(t, err)
	assert.Equal(t, []string{"merged"}, gotQuery["state"])
	assert.Equal(t, []string{"2026-01-01"}, gotQuery["createdSince"])
	assert.Equal(t, []string{"2026-02-01"}, gotQuery["createdUntil"])
	assert.Equal(t, []string{"2026-03-01"}, gotQuery["updatedBefore"])
	assert.Equal(t, []string{"2026-01-10"}, gotQuery["mergedSince"])
	assert.Equal(t, []string{"2026-01-20"}, gotQuery["mergedUntil"])
	assert.Equal(t, []string{"updated"}, gotQuery["sort"])
}

func TestPRMerge_MethodFlagAndJSONOutput(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`{"number":1,"id":11,"title":"기능","state":"merged","mergeMethod":"rebase","mergedCommitIdTo":"deadbeef"}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "pr", "merge", "1", "--server", server.URL, "--token", "t", "--repo", "acme/widgets", "--method", "rebase", "--json", "state,mergeMethod,mergedCommitIdTo")

	require.NoError(t, err)
	assert.Equal(t, "rebase", gotBody["method"])
	assert.Contains(t, out, `"mergedCommitIdTo": "deadbeef"`)
	assert.Contains(t, out, `"mergeMethod": "rebase"`)
	assert.NotContains(t, out, "머지했습니다")
}

func TestPRMerge_RejectsUnknownMethod(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "pr", "merge", "1", "--server", "http://127.0.0.1:1", "--token", "t", "--repo", "acme/widgets", "--method", "octopus")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "merge, squash, rebase")
}
