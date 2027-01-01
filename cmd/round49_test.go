package cmd

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 셸의 자동 완성은 별칭과, 명령 앞에 적은 옵션을 지나서도 된다.
func TestCompletion_WorksAfterAliasAndOption(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "alias", "set", "pv", "pr view")
	require.NoError(t, err)
	for want, args := range map[string][]string{"--json": {"pv", "--js"}, "list": {"-R", "a/b", "issue", "li"}, "status": {"issue", "-R", "a/b", "sta"}} {
		out, err := runCLI(t, "", append([]string{"__complete"}, args...)...)
		require.NoError(t, err, args)
		assert.Contains(t, out, want, args)
		assert.False(t, strings.HasPrefix(out, ":"), args)
	}
}

func TestJSON_RepeatedNamesAreJoined(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"items":[{"number":7,"title":"x"}]}`)
	out, err := runCLI(t, "", "issue", "list", "-R", "a/b", "--json", "number", "--json", "title", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.JSONEq(t, `[{"number":7,"title":"x"}]`, out)
	_, err = runCLI(t, "", "issue", "list", "-R", "a/b", "--json", "nope", "--json", "title", "--server", url, "--token", "t")
	assert.ErrorContains(t, err, "쓸 수 없는 이름")
}

func TestOption_BlamesTheWrongOne(t *testing.T) {
	isolateConfigDir(t)
	for want, args := range map[string][]string{
		"--web 옵션은 그 옵션을 받는 명령의 뒤에 적으세요": {"issue", "-R", "a/b", "--web", "list"}, "없는 옵션입니다: -x": {"issue", "-R", "a/b", "-x", "list"}, "--yes 옵션은 그 옵션을 받는 명령의 뒤에 적으세요": {"team", "--json", "path", "--yes", "delete", "acme/ux"},
	} {
		_, err := runCLI(t, "", args...)
		assert.EqualError(t, err, want, args)
	}
}

func TestHelp_AfterOptionKeepsSubcommand(t *testing.T) {
	isolateConfigDir(t)
	out, err := runCLI(t, "", "issue", "-R", "a/b", "--help", "list")
	require.NoError(t, err)
	assert.Contains(t, out, "yona issue list")
	_, err = runCLI(t, "", "issue", "-R", "a/b", "--help", "lst")
	assert.ErrorContains(t, err, "yona issue에 없는 명령")
}

func TestAliasSet_RejectsWrongSubcommandAfterOption(t *testing.T) {
	isolateConfigDir(t)
	for _, expansion := range []string{"issue -R a/b lst", "issue --web list"} {
		_, err := runCLI(t, "", "alias", "set", "q", expansion)
		assert.Error(t, err, expansion)
	}
	_, err := runCLI(t, "", "alias", "set", "q", "issue -R a/b list")
	assert.NoError(t, err)
}

func TestEmptyLists_SayNone(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/members") || strings.HasSuffix(r.URL.Path, "/projects") {
			_, _ = w.Write([]byte(`{"result":[],"projects":[]}`))
			return
		}
		_, _ = w.Write([]byte(`{"result":{"name":"ux","path":"acme/ux"}}`))
	}))
	defer server.Close()
	out, err := runCLI(t, "", "org", "view", "acme", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, out, "소속 프로젝트:\n  (없음)")
	out, err = runCLI(t, "", "team", "view", "acme/ux", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, out, "구성원:\n  (없음)")
	assert.Contains(t, out, "프로젝트:\n  (없음)")
}
