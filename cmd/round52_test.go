package cmd

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 별칭에 든 옵션보다 사용자가 적은 옵션이 이긴다. 별칭의 앞에 적어도 같다.
func TestAlias_TypedOptionWins(t *testing.T) {
	isolateConfigDir(t)
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer server.Close()
	_, err := runCLI(t, "", "alias", "set", "il", "issue list -R a/b")
	require.NoError(t, err)
	for _, args := range [][]string{{"-R", "c/d", "il"}, {"il", "-R", "c/d"}, {"--server", server.URL, "-R", "c/d", "il"}} {
		paths = nil
		_, err = runCLI(t, "", append(args, "--server", server.URL, "--token", "t")...)
		require.NoError(t, err, args)
		assert.Equal(t, []string{"/-_-api/v1/owners/c/projects/d/issues"}, paths, args)
	}
}

func TestJSON_WithoutNamesBeforeOption(t *testing.T) {
	isolateConfigDir(t)
	for _, args := range [][]string{{"issue", "list", "--json", "-R", "e/f"}, {"issue", "list", "-R", "e/f", "--json", "--limit", "3"}, {"team", "view", "acme/ux", "--json", "--server", "http://h"}} {
		_, err := runCLI(t, "", args...)
		assert.ErrorContains(t, err, "쓸 수 있는 이름:", args)
	}
	_, err := runCLI(t, "", "issue", "list", "-R", "e/f", "--json", "number,", "title")
	assert.ErrorContains(t, err, "붙여")
}

func TestAPI_FullAddressInOtherSpelling(t *testing.T) {
	isolateConfigDir(t)
	got := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.RequestURI()
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	at := strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	for _, address := range []string{strings.Replace(at, "http://localhost", "HTTP://LOCALHOST", 1), at + "/base"} {
		_, err := runCLI(t, "", "api", address+"/-_-api/v1/a%2Fb?x=1", "--server", strings.ToLower(address), "--token", "t")
		require.NoError(t, err, address)
		assert.True(t, strings.HasSuffix(got, "/-_-api/v1/a%2Fb?x=1") && !strings.Contains(got, "localhost") && !strings.Contains(got, "LOCALHOST"), got)
	}
}

func TestTeamReviewer_SaysServerVersion(t *testing.T) {
	out, err := runCLI(t, "", "pr", "edit", "--help")
	require.NoError(t, err)
	assert.Contains(t, out, "Yona 2.1")
}
