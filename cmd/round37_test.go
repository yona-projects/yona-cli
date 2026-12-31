package cmd

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yona-projects/yona-cli/internal/config"
)

// 공개 프로젝트의 이슈는 서버처럼 구성원이 아닌 사람도 맡는다. 없는 사람이면 만들기 전에 끝난다. 다른 프로젝트에서는 후보만 된다.
func TestAssignee_PublicProjectTakesAnyone(t *testing.T) {
	isolateConfigDir(t)
	scope := "PUBLIC"
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/assignableusers"):
			fmt.Fprint(w, `{"users":[]}`)
		case strings.HasSuffix(r.URL.Path, "/projects/b"):
			fmt.Fprintf(w, `{"owner":"a","name":"b","scope":%q}`, scope)
		case strings.HasSuffix(r.URL.Path, "/users/Outsider"):
			fmt.Fprint(w, `{"loginId":"outsider"}`)
		case strings.Contains(r.URL.Path, "/users/"):
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodPost:
			bodies = append(bodies, "POST")
			fmt.Fprint(w, `[{"status":201,"location":"/a/b/issue/7"}]`)
		default:
			data, _ := io.ReadAll(r.Body)
			bodies = append(bodies, string(data))
			fmt.Fprint(w, `{"result":{"number":7}}`)
		}
	}))
	defer server.Close()
	base := []string{"issue", "create", "-R", "a/b", "--title", "t", "--server", server.URL, "--token", "t", "--assignee"}
	_, err := runCLI(t, "", append(base, "typo")...)
	assert.ErrorContains(t, err, "typo")
	assert.Empty(t, bodies)
	_, err = runCLI(t, "", append(base, "Outsider")...)
	require.NoError(t, err)
	assert.Contains(t, bodies[len(bodies)-1], `["outsider"]`)
	scope, bodies = "PRIVATE", nil
	_, err = runCLI(t, "", append(base, "Outsider")...)
	assert.ErrorContains(t, err, "Outsider")
	assert.Empty(t, bodies)
}

func TestAPI_EncodesHashAndPercent(t *testing.T) {
	isolateConfigDir(t)
	var uri string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { uri = r.RequestURI; fmt.Fprint(w, `{}`) }))
	defer server.Close()
	_, err := runCLI(t, "", "api", "/tags/v1#2/100%?q=#12&p=50%&r=%2F%zz", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Equal(t, "/tags/v1%232/100%25?q=%2312&p=50%25&r=%2F%25zz", uri)
}

func TestJSON_KeepsNull(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"number":1,"owner":"a","name":"b","mergedAt":null,"mergeMethod":null,"checkedCommitId":null,"mergedCommitIdFrom":null,"mergedCommitIdTo":null,"organization":null}`)
	out, err := runCLI(t, "", "pr", "view", "1", "-R", "a/b", "--json", "mergedAt,mergeMethod,checkedCommitId,mergedCommitIdFrom,mergedCommitIdTo", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.JSONEq(t, `{"mergedAt":null,"mergeMethod":null,"checkedCommitId":null,"mergedCommitIdFrom":null,"mergedCommitIdTo":null}`, out)
	out, err = runCLI(t, "", "project", "view", "a/b", "--json", "organization", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.JSONEq(t, `{"organization":null}`, out)
}

func TestArguments_ExplainSwitches(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "team", "edit", "a/b", "--notifications", "false", "--server", "http://h", "--token", "t")
	assert.ErrorContains(t, err, "=false")
}

func TestLogin_TellsHostEvenWithServer(t *testing.T) {
	isolateConfigDir(t)
	f := newFakeYona(t)
	t.Setenv(config.ServerEnvVar, "https://a.example")
	_, errOut, err := runCLISplit(t, "auth", "login", "--server", f.URL, "--token", f.ValidToken, "--no-git-setup")
	require.NoError(t, err)
	assert.Contains(t, errOut, config.ServerEnvVar)
}
