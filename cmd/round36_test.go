package cmd

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yona-projects/yona-cli/internal/config"
)

// 서버(Tomcat)가 주소에서 받지 않는 글자를 모두 %로 적는다.
func TestAPI_EncodesWhatTomcatRefuses(t *testing.T) {
	isolateConfigDir(t)
	var uri string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { uri = r.RequestURI; fmt.Fprint(w, `{}`) }))
	defer server.Close()
	_, err := runCLI(t, "", "api", "/x[1]?q=[a]\"<>\\^`{|}&b=%5B+c", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Equal(t, "/x%5B1%5D?q=%5Ba%5D%22%3C%3E%5C%5E%60%7B%7C%7D&b=%5B+c", uri)
}

func TestTexts_MatchWhatHappens(t *testing.T) {
	isolateConfigDir(t)
	out, err := runCLI(t, "", "auth", "token", "--help")
	require.NoError(t, err)
	assert.NotContains(t, out, "저장된 토큰을")
	url, _ := answering(t, `{"files":[],"number":1,"mergedCommitIdFrom":"a","mergedCommitIdTo":"a"}`)
	out, err = runCLI(t, "", "pr", "diff", "1", "-R", "a/b", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.Equal(t, "변경된 파일이 없습니다.\n", out)
	readme, err := os.ReadFile("../README.md")
	require.NoError(t, err)
	assert.NotContains(t, string(readme), "`create`와 `edit`은 알린다")
}

func TestEnvironmentNotice_FollowsOptions(t *testing.T) {
	isolateConfigDir(t)
	f := newFakeYona(t)
	loginTo(t, f)
	t.Setenv(config.TokenEnvVar, "envtoken12345")
	_, errOut, err := runCLISplit(t, "auth", "status", "--token", "zzzzzzzzzzzz")
	require.NoError(t, err)
	assert.Empty(t, errOut)
	_, errOut, err = runCLISplit(t, "auth", "login", "--server", f.URL, "--token", f.ValidToken, "--no-git-setup")
	require.NoError(t, err)
	assert.Contains(t, errOut, "환경 변수 YONA_TOKEN의 값을")
}
