package cmd

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 설치 스크립트가 `yona --version`으로 확인한다.
func TestVersion_OptionWorks(t *testing.T) {
	isolateConfigDir(t)
	for _, args := range [][]string{{"--version"}, {"-v"}} {
		out, err := runCLI(t, "", args...)
		require.NoError(t, err, args)
		assert.Contains(t, out, "yona version "+Version)
	}
}

// 토큰의 범위 때문에 볼 수 없는 것을 없다고 하지 않는다.
func TestProjectList_HiddenByScope(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"projects":[],"loginId":"me","scopes":["public_repo"]}`)
	out, _, err := runCLISplit(t, "project", "list", "acme", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.Equal(t, "토큰의 범위로 볼 수 있는 프로젝트가 없습니다.\n", out)
}

func TestHiddenProjects_AreNotReportedAsNone(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-OAuth-Scopes", "read:org")
		switch {
		case strings.HasSuffix(r.URL.Path, "/owners/acme/projects"):
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"scope"}`))
		case strings.HasSuffix(r.URL.Path, "/members"), strings.HasSuffix(r.URL.Path, "/projects"):
			_, _ = w.Write([]byte(`{"result":[]}`))
		case strings.HasSuffix(r.URL.Path, "/user"):
			_, _ = w.Write([]byte(`{"loginId":"me","scopes":["read:org"]}`))
		default:
			_, _ = w.Write([]byte(`{"result":{"name":"ux","path":"acme/ux"}}`))
		}
	}))
	defer server.Close()
	for _, args := range [][]string{{"org", "view", "acme"}, {"team", "view", "acme/ux"}} {
		out, _, err := runCLISplit(t, append(args, "--server", server.URL, "--token", "t")...)
		require.NoError(t, err, args)
		assert.Contains(t, out, "프로젝트:\n  (토큰의 범위로는 볼 수 없음)", args)
	}
}
