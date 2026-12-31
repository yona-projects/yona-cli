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
)

const issueBase = "/-_-api/v1/owners/acme/projects/widgets/issues"

// 명세(`IssueResult`/`IssueDetail`)와 같은 모양의 이슈 한 건을 만든다.
func issueResultBody(number int, title, state, body string) string {
	return `{"result":{"number":` + itoa(number) + `,"id":99,"title":"` + title + `","type":"ISSUE_POST",
 "author":{"loginId":"alice","name":"앨리스"},"createdAt":"a","updatedAt":"","body":"` + body + `",
 "owner":"acme","projectName":"widgets","assignees":[],"state":"` + state + `","labels":[],
 "refUrl":"u","attachments":[],"comments":[],"events":[]}}`
}

func issueListBody(items ...string) string {
	return `{"page":1,"pageSize":15,"totalPages":1,"totalCount":` + itoa(len(items)) + `,"items":[` + strings.Join(items, ",") + `]}`
}

func issueSummaryJSON(number int, title, state string) string {
	return `{"number":` + itoa(number) + `,"id":9,"title":"` + title + `","state":"` + state + `",
 "author":{"loginId":"alice","name":"앨리스"},"assignees":[],"labels":[],"milestone":null,
 "createdAt":"a","updatedAt":"b","dueDate":null,"numOfComments":0,"url":"u"}`
}

func TestIssueList_PrintsTable(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, issueBase, r.URL.Path)
		_, _ = w.Write([]byte(issueListBody(issueSummaryJSON(1, "버그", "open"))))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "issue", "list", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "#1")
	assert.Contains(t, out, "버그")
	assert.Contains(t, out, "open")
}

func TestIssueList_JSONFlagPrintsOnlyRequestedFields(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(issueListBody(issueSummaryJSON(1, "버그", "open"))))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "issue", "list", "--server", server.URL, "--token", "t", "--repo", "acme/widgets", "--json", "number,title")

	require.NoError(t, err)
	assert.Contains(t, out, `"number": 1`)
	assert.Contains(t, out, `"title": "버그"`)
	assert.NotContains(t, out, "numOfComments")
}

func TestIssueList_JSONFlagRequiresFieldList(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(issueListBody()))
	}))
	defer server.Close()

	_, err := runCLI(t, "", "issue", "list", "--server", server.URL, "--token", "t", "--repo", "acme/widgets", "--json=")

	require.Error(t, err)
}

func TestIssueList_RequiresRepoFlagOutsideGitContext(t *testing.T) {
	isolateConfigDir(t)
	t.Chdir(t.TempDir())

	_, err := runCLI(t, "", "issue", "list", "--server", "http://unused.invalid", "--token", "t")

	require.Error(t, err)
}

// -L은 서버의 pageSize이고 라벨은 이름을 번호(labelIds)로 바꿔 보낸다.
func TestIssueList_FlagsPassSpecQueryParams(t *testing.T) {
	isolateConfigDir(t)
	var gotQuery map[string][]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/labels") {
			_, _ = w.Write([]byte(`{"labels":[{"id":4,"labelName":"bug","labelColor":"#f00","isExclusive":false}]}`))
			return
		}
		gotQuery = r.URL.Query()
		_, _ = w.Write([]byte(issueListBody()))
	}))
	defer server.Close()

	_, err := runCLI(t, "", "issue", "list", "--server", server.URL, "--token", "t", "--repo", "acme/widgets",
		"-L", "5", "--page", "2", "--state", "closed", "--assignee", "bob", "--author", "alice", "--label", "bug")

	require.NoError(t, err)
	assert.Equal(t, []string{"5"}, gotQuery["pageSize"])
	assert.Equal(t, []string{"2"}, gotQuery["page"])
	assert.Equal(t, []string{"closed"}, gotQuery["state"])
	assert.Equal(t, []string{"bob"}, gotQuery["assignee"])
	assert.Equal(t, []string{"alice"}, gotQuery["author"])
	assert.Equal(t, []string{"4"}, gotQuery["labelIds"])
}

func TestIssueList_ReturnsErrorOnServerForbidden(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"forbidden"}`))
	}))
	defer server.Close()

	_, err := runCLI(t, "", "issue", "list", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "403")
	assert.Contains(t, err.Error(), "forbidden")
}

func TestIssueView_PrintsIssueDetail(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, issueBase+"/3", r.URL.Path)
		_, _ = w.Write([]byte(issueResultBody(3, "제목", "OPEN", "본문내용")))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "issue", "view", "3", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.Contains(t, out, "#3 제목")
	assert.Contains(t, out, "OPEN")
	assert.Contains(t, out, "본문내용")
}

func TestIssueView_ErrorsOnNonNumericArg(t *testing.T) {
	isolateConfigDir(t)

	_, err := runCLI(t, "", "issue", "view", "abc", "--server", "http://unused.invalid", "--token", "t", "--repo", "acme/widgets")

	require.Error(t, err)
}

// 이슈는 {"issues": [...]} 배열 본문으로 보내고 번호는 응답의 주소에서 읽는다.
func TestIssueCreate_SendsIssuesArrayAndPrintsNumberFromLocation(t *testing.T) {
	isolateConfigDir(t)
	var gotAuth string
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, issueBase, r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`[{"status":201,"location":"/acme/widgets/issue/9"}]`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "issue", "create", "--server", server.URL, "--token", "sekrit",
		"--repo", "acme/widgets", "--title", "새 이슈", "--body", "본문")

	require.NoError(t, err)
	assert.Equal(t, "token sekrit", gotAuth)
	assert.Contains(t, out, "#9")
	issues := gotBody["issues"].([]interface{})
	item := issues[0].(map[string]interface{})
	assert.Equal(t, "새 이슈", item["title"])
	assert.Equal(t, "본문", item["body"])
	assert.Contains(t, item, "createdAt")
}

func TestIssueCreate_RequiresTitle(t *testing.T) {
	isolateConfigDir(t)

	_, err := runCLI(t, "", "issue", "create", "--server", "http://unused.invalid", "--token", "t", "--repo", "acme/widgets")

	require.Error(t, err)
}

// 담당자(로그인 ID)와 라벨(번호)은 만든 뒤 PATCH로 붙인다.
func TestIssueCreate_AssigneeAndLabelArePatchedAfterCreation(t *testing.T) {
	isolateConfigDir(t)
	var patchBody string
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		switch {
		case strings.HasSuffix(r.URL.Path, "/assignableusers"):
			_, _ = w.Write([]byte(`{"users":[{"loginId":"bob"}]}`))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/labels"):
			_, _ = w.Write([]byte(`{"labels":[{"id":2,"labelName":"bug","labelColor":"#f00","isExclusive":false}]}`))
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`[{"status":201,"location":"/acme/widgets/issue/9"}]`))
		case r.Method == http.MethodPatch:
			data, _ := io.ReadAll(r.Body)
			patchBody = string(data)
			_, _ = w.Write([]byte(issueResultBody(9, "새 이슈", "OPEN", "")))
		default:
			t.Errorf("예상치 못한 요청: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	out, err := runCLI(t, "", "issue", "create", "--server", server.URL, "--token", "t",
		"--repo", "acme/widgets", "--title", "새 이슈", "--assignee", "bob", "--label", "bug")

	require.NoError(t, err)
	assert.Contains(t, out, "#9")
	assert.Equal(t, []string{"GET " + issueBase[:len(issueBase)-len("/issues")] + "/assignableusers", "GET " + issueBase[:len(issueBase)-len("/issues")] + "/labels", "POST " + issueBase, "PATCH " + issueBase + "/9"}, requests)
	assert.JSONEq(t, `{"assignees":["bob"],"labels":[2]}`, patchBody)
}

// 없는 라벨 이름이면 이슈를 만들기 전에 실패해야 한다.
func TestIssueCreate_UnknownLabelFailsBeforeCreating(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method, "이슈를 만들면 안 된다")
		_, _ = w.Write([]byte(`{"labels":[]}`))
	}))
	defer server.Close()

	_, err := runCLI(t, "", "issue", "create", "--server", server.URL, "--token", "t",
		"--repo", "acme/widgets", "--title", "새 이슈", "--label", "nope")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "nope")
}

func TestIssueComment_PostsCommentField(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, issueBase+"/1/comments", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(issueResultBody(1, "제목", "OPEN", "")))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "issue", "comment", "1", "--server", server.URL, "--token", "t", "--repo", "acme/widgets", "--body", "댓글")

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"comment": "댓글"}, gotBody)
	assert.Contains(t, out, "댓글을 남겼습니다")
}

// 서버에 전용 close 경로가 없어 PATCH로 state만 보낸다.
func TestIssueClose_PatchesStateClosed(t *testing.T) {
	isolateConfigDir(t)
	var gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPatch, r.Method)
		assert.Equal(t, issueBase+"/1", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		gotBody = string(data)
		_, _ = w.Write([]byte(issueResultBody(1, "제목", "CLOSED", "")))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "issue", "close", "1", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.JSONEq(t, `{"state":"closed"}`, gotBody)
	assert.Contains(t, out, "닫았습니다")
}

func TestIssueReopen_PatchesStateOpen(t *testing.T) {
	isolateConfigDir(t)
	var gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPatch, r.Method)
		assert.Equal(t, issueBase+"/1", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		gotBody = string(data)
		_, _ = w.Write([]byte(issueResultBody(1, "제목", "OPEN", "")))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "issue", "reopen", "1", "--server", server.URL, "--token", "t", "--repo", "acme/widgets")

	require.NoError(t, err)
	assert.JSONEq(t, `{"state":"open"}`, gotBody)
	assert.Contains(t, out, "다시 열었습니다")
}

// 서버가 보낸 항목만 바꾸므로 제목만 바꿀 때 현재 값을 읽지 않고 다른 항목도 보내지 않는다.
func TestIssueEdit_PatchesOnlyTitleWithoutReadingCurrent(t *testing.T) {
	isolateConfigDir(t)
	var gotBody string
	var methods []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		assert.Equal(t, issueBase+"/1", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		gotBody = string(data)
		_, _ = w.Write([]byte(issueResultBody(1, "새 제목", "OPEN", "")))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "issue", "edit", "1", "--server", server.URL, "--token", "t", "--repo", "acme/widgets", "--title", "새 제목")

	require.NoError(t, err)
	assert.Equal(t, []string{http.MethodPatch}, methods)
	assert.JSONEq(t, `{"title":"새 제목"}`, gotBody)
	assert.Contains(t, out, "수정")
}

func TestIssueEdit_RequiresAtLeastOneFlag(t *testing.T) {
	isolateConfigDir(t)

	_, err := runCLI(t, "", "issue", "edit", "1", "--server", "http://unused.invalid", "--token", "t", "--repo", "acme/widgets")

	require.Error(t, err)
}

func TestIssueEdit_AssigneeSendsLoginIDArray(t *testing.T) {
	isolateConfigDir(t)
	var gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/assignableusers") {
			_, _ = w.Write([]byte(`{"users":[{"loginId":"bob"}]}`))
			return
		}
		data, _ := io.ReadAll(r.Body)
		gotBody = string(data)
		_, _ = w.Write([]byte(issueResultBody(1, "제목", "OPEN", "")))
	}))
	defer server.Close()

	_, err := runCLI(t, "", "issue", "edit", "1", "--server", server.URL, "--token", "t", "--repo", "acme/widgets", "--assignee", "bob")

	require.NoError(t, err)
	assert.JSONEq(t, `{"assignees":["bob"]}`, gotBody)
}

func TestIssueEdit_RemoveAssigneeSendsEmptyArray(t *testing.T) {
	isolateConfigDir(t)
	var gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		gotBody = string(data)
		_, _ = w.Write([]byte(issueResultBody(1, "제목", "OPEN", "")))
	}))
	defer server.Close()

	_, err := runCLI(t, "", "issue", "edit", "1", "--server", server.URL, "--token", "t", "--repo", "acme/widgets", "--remove-assignee")

	require.NoError(t, err)
	assert.JSONEq(t, `{"assignees":[]}`, gotBody)
}

func TestIssueEdit_LabelFlagReplacesSetWithLabelIDs(t *testing.T) {
	isolateConfigDir(t)
	var gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"labels":[{"id":2,"labelName":"bug","labelColor":"#f00","isExclusive":false},{"id":3,"labelName":"urgent","labelColor":"#000","isExclusive":false}]}`))
			return
		}
		data, _ := io.ReadAll(r.Body)
		gotBody = string(data)
		_, _ = w.Write([]byte(issueResultBody(1, "제목", "OPEN", "")))
	}))
	defer server.Close()

	_, err := runCLI(t, "", "issue", "edit", "1", "--server", server.URL, "--token", "t", "--repo", "acme/widgets", "--label", "bug", "--label", "urgent")

	require.NoError(t, err)
	assert.JSONEq(t, `{"labels":[2,3]}`, gotBody)
}

func TestIssueTransfer_SendsTargetProject(t *testing.T) {
	isolateConfigDir(t)
	var gotBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, issueBase+"/1/transfer", r.URL.Path)
		data, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(data, &gotBody))
		_, _ = w.Write([]byte(issueResultBody(4, "제목", "OPEN", "")))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "issue", "transfer", "1", "--server", server.URL, "--token", "t", "--repo", "acme/widgets", "--to", "acme/other")

	require.NoError(t, err)
	assert.Equal(t, map[string]interface{}{"targetOwner": "acme", "targetProject": "other"}, gotBody)
	assert.Contains(t, out, "acme/other#4")
}

func myIssueJSON(number int, title, state string) string {
	return `{"id":` + itoa(number+100) + `,"number":` + itoa(number) + `,"state":"` + state + `","title":"` + title + `",
 "createdDate":"a","updatedDate":"b","author":{"id":1,"loginId":"alice","name":"앨리스"},"assignee":null,
 "project":{"id":5,"name":"widgets"},"owner":"acme","refUrl":"u"}`
}

// filter를 주지 않으면 여섯 구분을 각각 불러 구분별로 보여 준다(기본은 열린 이슈만).
func TestIssueStatus_RequestsEachSectionAndPrintsThem(t *testing.T) {
	isolateConfigDir(t)
	var filters []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/-_-api/v1/user/issues", r.URL.Path)
		filter := r.URL.Query().Get("filter")
		filters = append(filters, filter)
		switch filter {
		case "assigned":
			_, _ = w.Write([]byte(`{"result":[` + myIssueJSON(1, "담당 일", "OPEN") + `,` + myIssueJSON(5, "닫힌 일", "CLOSED") + `]}`))
		case "mentioned":
			_, _ = w.Write([]byte(`{"result":[` + myIssueJSON(2, "멘션 일", "OPEN") + `]}`))
		default:
			_, _ = w.Write([]byte(`{"result":[]}`))
		}
	}))
	defer server.Close()

	out, err := runCLI(t, "", "issue", "status", "--server", server.URL, "--token", "t")

	require.NoError(t, err)
	assert.Equal(t, []string{"assigned", "created", "commented", "mentioned", "favorite", "shared"}, filters)
	assert.Contains(t, out, "담당 중인 이슈 (1건)")
	assert.Contains(t, out, "acme/widgets#1")
	assert.NotContains(t, out, "닫힌 일", "기본은 열린 이슈만 보여 준다")
	assert.Contains(t, out, "멘션된 이슈 (1건)")
	assert.Contains(t, out, "acme/widgets#2")
	assert.Contains(t, out, "즐겨찾기한 이슈")
	assert.Contains(t, out, "공유받은 이슈")
}

func TestIssueStatus_FilterAndStateAndPageFlags(t *testing.T) {
	isolateConfigDir(t)
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		assert.Equal(t, "commented", r.URL.Query().Get("filter"))
		assert.Equal(t, "2", r.URL.Query().Get("page"))
		_, _ = w.Write([]byte(`{"result":[` + myIssueJSON(1, "열림", "OPEN") + `,` + myIssueJSON(2, "닫힘", "CLOSED") + `]}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "issue", "status", "--filter", "commented", "--state", "closed", "--page", "2", "--server", server.URL, "--token", "t")

	require.NoError(t, err)
	assert.Equal(t, 1, requests)
	assert.Contains(t, out, "닫힘")
	assert.NotContains(t, out, "열림")
}

func TestIssueStatus_JSONFlagPicksSections(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"result":[` + myIssueJSON(1, "담당 일", "OPEN") + `]}`))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "issue", "status", "--json", "assigned", "--server", server.URL, "--token", "t")

	require.NoError(t, err)
	assert.Contains(t, out, `"assigned"`)
	assert.NotContains(t, out, `"created"`)
}

func TestIssueList_PassesCreatedWindowFlags(t *testing.T) {
	isolateConfigDir(t)
	var gotQuery map[string][]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		_, _ = w.Write([]byte(issueListBody(issueSummaryJSON(1, "버그", "open"))))
	}))
	defer server.Close()

	out, err := runCLI(t, "", "issue", "list", "--server", server.URL, "--token", "t", "--repo", "acme/widgets", "--state", "all",
		"--created-since", "2026-02-01", "--created-until", "2026-03-01", "--json", "number,closedAt,authorFirstTime")

	require.NoError(t, err)
	assert.Equal(t, []string{"2026-02-01"}, gotQuery["createdSince"])
	assert.Equal(t, []string{"2026-03-01"}, gotQuery["createdUntil"])
	assert.Contains(t, out, `"number": 1`)
}
