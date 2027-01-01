package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yona-projects/yona-cli/internal/config"
)

func TestWeb_ShowsAddressWhenNoBrowser(t *testing.T) {
	isolateConfigDir(t)
	t.Setenv("BROWSER", "/no/such/browser")
	for _, args := range [][]string{{"browse", "issue", "3", "-R", "a/b"}, {"issue", "view", "3", "-R", "a/b", "--web"}} {
		out, err := runCLI(t, "", append(args, "--server", "http://h")...)
		assert.Error(t, err, args)
		assert.Contains(t, out, "http://h/a/b/issue/3", args)
	}
}

func TestHelp_ExplainsLimits(t *testing.T) {
	readme, err := os.ReadFile("../README.md")
	require.NoError(t, err)
	out, err := runCLI(t, "", "api", "--help")
	require.NoError(t, err)
	assert.Contains(t, out, "값은 언제나 문자열")
	assert.Contains(t, string(readme), "값은 언제나 문자열")
	out, err = runCLI(t, "", "tag", "create", "--help")
	require.NoError(t, err)
	assert.Contains(t, out, "Mercurial")
	assert.Contains(t, string(readme), "Mercurial 프로젝트에서는 태그를")
}

func TestStatus_TellsWhatIsLeftOut(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"assignedIssues":{"openCount":37,"closedCount":5,"items":[{"number":1}]},"assignedPullRequests":{"openCount":1,"items":[{"number":1}]}}`)
	_, errOut, err := runCLISplit(t, "status", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, errOut, "36건")
	assert.Equal(t, 1, strings.Count(errOut, "\n"), errOut)
}

func TestToken_WithoutServerExplains(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "issue", "list", "-R", "a/b", "--token", "abc")
	assert.ErrorContains(t, err, config.ServerEnvVar)
	t.Setenv(config.TokenEnvVar, "abc")
	_, err = runCLI(t, "", "issue", "list", "-R", "a/b")
	assert.ErrorContains(t, err, config.ServerEnvVar)
}

// git이 다른 까닭으로 거절하면 git이 한 말을 그대로 보인다.
func TestRepoDetection_KeepsGitMessage(t *testing.T) {
	isolateConfigDir(t)
	t.Chdir(t.TempDir())
	bin := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\necho 'fatal: detected dubious ownership in repository' >&2\nexit 128\n"), 0o755))
	t.Setenv("PATH", bin)
	_, err := runCLI(t, "", "issue", "list", "--server", "http://h", "--token", "t")
	assert.ErrorContains(t, err, "dubious ownership")
}
