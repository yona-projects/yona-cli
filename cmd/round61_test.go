package cmd

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 병합한 기간만 주면 병합된 것을 찾는다. 열린 요청에는 병합한 때가 없다.
func TestPRList_MergedPeriodMeansMerged(t *testing.T) {
	isolateConfigDir(t)
	state := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state = r.URL.Query().Get("state")
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer server.Close()
	for want, args := range map[string][]string{"merged": {"--merged-since", "2026-12-01"}, "all": {"--merged-until", "2026-12-01", "--state", "all"}, "": {}} {
		_, err := runCLI(t, "", append([]string{"pr", "list", "-R", "a/b", "--server", server.URL, "--token", "t"}, args...)...)
		require.NoError(t, err)
		assert.Equal(t, want, state, args)
	}
}

func TestLogin_WithoutGitSaysSo(t *testing.T) {
	isolateConfigDir(t)
	f := newFakeYona(t)
	t.Setenv("PATH", t.TempDir())
	_, errOut, err := runCLISplit(t, "auth", "login", "--server", f.URL, "--token", f.ValidToken)
	require.NoError(t, err)
	assert.Contains(t, errOut, "git이 설치되어 있지 않습니다")
	assert.NotContains(t, errOut, "yona-cli-include")
}

func TestDeviceLogin_ReadsServerErrors(t *testing.T) {
	isolateConfigDir(t)
	for body, want := range map[string]string{`{"message":"잠시 뒤에 다시 하세요"}`: "HTTP 500: 잠시 뒤에 다시 하세요", "": "HTTP 500"} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(body))
		}))
		_, err := runCLI(t, "", "auth", "login", "--server", server.URL)
		require.Error(t, err)
		assert.Regexp(t, want+"$", err.Error())
		server.Close()
	}
}

// 두 도우미는 진짜 프로그램처럼 별칭과 앞에 적은 옵션을 읽는다.
func TestRunCLISplit_ReadsAlias(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"items":[]}`)
	_, err := runCLI(t, "", "alias", "set", "il", "issue list")
	require.NoError(t, err)
	_, _, err = runCLISplit(t, "il", "-R", "a/b", "--server", url, "--token", "t")
	assert.NoError(t, err)
}
