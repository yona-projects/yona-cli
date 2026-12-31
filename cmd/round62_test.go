package cmd

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 없는 소유자의 이름을 프로젝트가 없는 것과 가린다.
func TestProjectList_UnknownOwner(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/-_-api/v1/orgs/acme":
			_, _ = w.Write([]byte(`{"result":{"name":"acme"}}`))
		case "/-_-api/v1/users/kim":
			_, _ = w.Write([]byte(`{"loginId":"kim"}`))
		case "/-_-api/v1/user":
			_, _ = w.Write([]byte(`{"loginId":"me","scopes":["repo"]}`))
		case "/-_-api/v1/orgs/locked", "/-_-api/v1/users/locked":
			w.WriteHeader(http.StatusForbidden)
		case "/-_-api/v1/owners/acmee/projects", "/-_-api/v1/owners/acme/projects", "/-_-api/v1/owners/kim/projects", "/-_-api/v1/owners/locked/projects":
			_, _ = w.Write([]byte(`{"projects":[]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	for owner, unknown := range map[string]bool{"acmee": true, "acme": false, "kim": false, "locked": false} {
		_, err := runCLI(t, "", "project", "list", owner, "--server", server.URL, "--token", "t")
		if unknown {
			assert.ErrorContains(t, err, `"acmee"`)
			continue
		}
		assert.NoError(t, err, owner)
	}
}

func TestDeviceLogin_ProxyAuthentication(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer server.Close()
	_, err := runCLI(t, "", "auth", "login", "--server", server.URL)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "yona auth login")
	assert.Contains(t, err.Error(), "프록시")
}

func TestAliasSet_RejectsUnknownOption(t *testing.T) {
	isolateConfigDir(t)
	for expansion, ok := range map[string]bool{"issue list --nosuch": false, "issue list -Z": false, "issue list --web=x": false, "issue list --author": true, "issue list -R a/b --state open": true, "api -X POST --input -": true, "issue": true} {
		_, err := runCLI(t, "", "alias", "set", "q", expansion)
		assert.Equal(t, ok, err == nil, "%s: %v", expansion, err)
	}
}

func TestPRDiffHelp_MentionsContent(t *testing.T) {
	out, err := runCLI(t, "", "pr", "diff", "--help")
	require.NoError(t, err)
	assert.Contains(t, out, "변경된 파일과 내용")
}
