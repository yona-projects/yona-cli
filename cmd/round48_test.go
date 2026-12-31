package cmd

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yona-projects/yona-cli/internal/api"
)

// 옵션이 앞에 있어도 틀린 하위 명령과 빠진 하위 명령을 알린다.
func TestSubcommand_NamedAfterOption(t *testing.T) {
	isolateConfigDir(t)
	for want, args := range map[string][]string{`"lst"은(는) yona issue에 없는 명령`: {"-R", "a/b", "issue", "lst"}, `"vew"은(는) yona team에 없는 명령`: {"team", "--json", "path", "vew", "acme/ux"}, "yona issue 뒤에 하위 명령": {"-R", "a/b", "issue"}} {
		_, err := runCLI(t, "", args...)
		assert.ErrorContains(t, err, want, args)
	}
	out, err := runCLI(t, "", "-R", "a/b", "issue", "--help")
	require.NoError(t, err)
	assert.Contains(t, out, "yona issue")
}

func TestBareJSON_ListsNames(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "issue", "list", "-R", "a/b", "--json")
	assert.ErrorContains(t, err, "쓸 수 있는 이름: number")
}

func TestUnauthorized_WithoutBody(t *testing.T) {
	err := &api.APIError{Method: "GET", Path: "/x", StatusCode: 401}
	assert.True(t, strings.HasPrefix(err.Error(), "GET /x: HTTP 401: 토큰이"), err.Error())
}

func TestIssueEdit_ExplainsExclusiveLabels(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"message":"labels of an exclusive category cannot be combined"}`))
			return
		}
		_, _ = w.Write([]byte(`{"labels":[{"id":1,"labelName":"bug","category":"k","isExclusive":true},{"id":2,"labelName":"ui","category":"k","isExclusive":true}]}`))
	}))
	defer server.Close()
	_, err := runCLI(t, "", "issue", "edit", "3", "-R", "a/b", "--label", "bug", "--label", "ui", "--server", server.URL, "--token", "t")
	assert.ErrorContains(t, err, `분류 "k"에서는`)
}

func TestTeamCreateHelp_SaysWhoMay(t *testing.T) {
	out, err := runCLI(t, "", "team", "create", "--help")
	require.NoError(t, err)
	assert.Contains(t, out, "조직 관리자만 만들도록")
}
