package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yona-projects/yona-cli/internal/config"
)

// 브라우저에서 베낀 주소의 끝에 `#`이나 `?`만 남아 있어도 같은 서버이다.
func TestServerAddress_BareHashAndQuestion(t *testing.T) {
	isolateConfigDir(t)
	for _, given := range []string{"https://y.example.com/#", "https://y.example.com#", "https://y.example.com/?", "https://y.example.com/?#"} {
		server, err := config.ResolveServer(given)
		require.NoError(t, err, given)
		assert.Equal(t, "https://y.example.com", server, given)
	}
	f := newFakeYona(t)
	_, err := runCLI(t, "", "auth", "login", "--server", f.URL+"/#", "--token", f.ValidToken)
	require.NoError(t, err)
	cfg, err := config.Load()
	require.NoError(t, err)
	assert.Len(t, cfg.Hosts, 1)
}

func TestBackupExport_MessageGoesToErrorOutput(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"a":1}`)
	out, errOut, err := runCLISplit(t, "admin", "backup", "export", "-o", filepath.Join(t.TempDir(), "b.json"), "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.Empty(t, out)
	assert.Contains(t, errOut, "저장했습니다")
	_, err = runCLI(t, "", "admin", "backup", "export", "-o", filepath.Join(t.TempDir(), "nodir", "b.json"), "--server", url, "--token", "t")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), ".config-")
	assert.Contains(t, err.Error(), "nodir")
}

// 설정 폴더를 따로 정했으면 그 환경 변수가 없는 곳에서 부른 git도 저장된 토큰을 쓴다.
func TestGitHelper_RemembersConfigDir(t *testing.T) {
	isolateConfigDir(t)
	f := newFakeYona(t)
	_, err := runCLI(t, "", "auth", "login", "--server", f.URL, "--token", f.ValidToken)
	require.NoError(t, err)
	dir := os.Getenv(config.ConfigDirEnvVar)
	out, err := exec.Command("git", "config", "--global", "--includes", "--get-regexp", `credential\..*\.helper`).Output()
	require.NoError(t, err)
	assert.Contains(t, string(out), config.ConfigDirEnvVar+"='"+dir+"'")
	assert.True(t, strings.Contains(string(out), "auth git-credential"))
}

func TestRepoDetection_ShowsRealLocalPath(t *testing.T) {
	isolateConfigDir(t)
	t.Chdir(t.TempDir())
	require.NoError(t, exec.Command("git", "init", "-q").Run())
	require.NoError(t, exec.Command("git", "remote", "add", "origin", "/srv/a/b.git").Run())
	_, err := runCLI(t, "", "issue", "list", "--server", "http://h", "--token", "t")
	assert.ErrorContains(t, err, "/srv/a/b.git")
}
