package cmd

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProjectList_TellsWhenCut(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"projects":[{"name":"a"},{"name":"b"},{"name":"c"}]}`)
	for limit, want := range map[string]string{"2": "모두 3개", "3": ""} {
		_, errOut, err := runCLISplit(t, "project", "list", "acme", "-L", limit, "--json", "name", "--server", url, "--token", "t")
		require.NoError(t, err)
		if want == "" {
			assert.Empty(t, errOut)
			continue
		}
		assert.Contains(t, errOut, want)
	}
}

func TestExpiredToken_SaysHowToFix(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"unauthorized request"}`))
	}))
	defer server.Close()
	_, err := runCLI(t, "", "issue", "list", "-R", "a/b", "--server", server.URL, "--token", "t")
	assert.ErrorContains(t, err, "토큰이 틀렸거나 만료")
	assert.ErrorContains(t, err, "yona auth login")
}

// 있는 옵션을 명령 앞에 적으면 없다고 하지 않고 자리를 알린다.
func TestSwitchBeforeCommand_ExplainsPlace(t *testing.T) {
	isolateConfigDir(t)
	for option, args := range map[string][]string{"--web": {"--web", "issue", "list"}, "--yes": {"team", "--yes", "delete", "acme/ux"}, "--repo": {"--repo", "a/b"}, "-R": {"-R", "a/b"}} {
		_, err := runCLI(t, "", args...)
		assert.EqualError(t, err, option+" 옵션은 그 옵션을 받는 명령의 뒤에 적으세요")
	}
	_, err := runCLI(t, "", "team", "--debug", "delete", "acme/ux")
	assert.EqualError(t, err, "없는 옵션입니다: --debug")
}

func TestWikiHistory_TellsWhenPastEnd(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"history":[]}`)
	_, errOut, err := runCLISplit(t, "wiki", "history", "Home", "-R", "a/b", "--page", "1", "--json", "id", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, errOut, "리비전이 없습니다")
}
