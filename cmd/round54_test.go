package cmd

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 표준입력을 뜻하는 `-`로 끝나는 별칭도 된다.
func TestAlias_EndingWithDash(t *testing.T) {
	isolateConfigDir(t)
	body := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		body = string(data)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	_, err := runCLI(t, "", "alias", "set", "post", "api -X POST --input -")
	require.NoError(t, err)
	for _, args := range [][]string{{"post", "/x"}, {"--token", "t", "post", "/x"}} {
		body = ""
		_, err = runCLI(t, `{"a":1}`, append(args, "--server", server.URL, "--token", "t")...)
		require.NoError(t, err, args)
		assert.Equal(t, `{"a":1}`, body)
	}
}

func TestIsolation_DoesNotOpenBrowser(t *testing.T) {
	isolateConfigDir(t)
	assert.NotEmpty(t, os.Getenv("BROWSER"))
}

func TestJSON_SwallowedArgument(t *testing.T) {
	isolateConfigDir(t)
	for _, args := range [][]string{{"issue", "view", "--json", "42", "-R", "a/b"}, {"team", "view", "--json", "acme/ux"}} {
		_, err := runCLI(t, "", args...)
		assert.ErrorContains(t, err, "쓸 수 있는 이름:", args)
	}
}

func TestAPI_BareServerAddress(t *testing.T) {
	isolateConfigDir(t)
	path := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	for base, want := range map[string]string{server.URL: "/", server.URL + "/yona": "/yona/"} {
		_, err := runCLI(t, "", "api", base, "--server", base, "--token", "t")
		require.NoError(t, err, base)
		assert.Equal(t, want, path)
	}
}

func TestTeamListHelp_NamesSiteAdministrators(t *testing.T) {
	out, err := runCLI(t, "", "team", "list", "--help")
	require.NoError(t, err)
	assert.Contains(t, out, "사이트 관리자")
}
