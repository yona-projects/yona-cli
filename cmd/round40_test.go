package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yona-projects/yona-cli/internal/config"
	"github.com/yona-projects/yona-cli/internal/gitutil"
)

// 폴더에 새 파일을 만들 수 없는 곳의 백업과 설정도 다른 사람이 읽지 못하게 한다.
func TestSave_NarrowsModeInReadOnlyFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root는 권한과 상관없이 쓴다")
	}
	isolateConfigDir(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "b.json")
	require.NoError(t, os.WriteFile(file, []byte("old"), 0o644))
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	url, _ := answering(t, `{"a":1}`)
	_, err := runCLI(t, "", "admin", "backup", "export", "-o", file, "--server", url, "--token", "t")
	require.NoError(t, err)
	info, err := os.Stat(file)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

// 그룹이 함께 쓰는 백업은 그룹이 계속 쓸 수 있고, 그 밖의 사람만 읽지 못한다.
func TestBackupExport_KeepsGroup(t *testing.T) {
	isolateConfigDir(t)
	file := filepath.Join(t.TempDir(), "b.json")
	require.NoError(t, os.WriteFile(file, []byte("old"), 0o600))
	require.NoError(t, os.Chmod(file, 0o664))
	url, _ := answering(t, `{"a":1}`)
	_, err := runCLI(t, "", "admin", "backup", "export", "-o", file, "--server", url, "--token", "t")
	require.NoError(t, err)
	info, err := os.Stat(file)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o660), info.Mode().Perm())
}

func TestJSON_KeepsNullInSearchStatusAndOrganizations(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"items":[{"name":"web","overview":null,"originalProject":null,"title":"x","snippets":[]}],"notifications":[{"id":1,"title":"x","sender":null}],"result":{"name":"acme","description":null}}`)
	for want, args := range map[string][]string{
		`[{"overview":null,"originalProject":null}]`: {"search", "projects", "x", "--json", "overview,originalProject"},
		`[{"snippets":[]}]`:                          {"search", "issues", "x", "--json", "snippets"},
		`{"description":null}`:                       {"org", "view", "acme", "--json", "description"},
	} {
		out, err := runCLI(t, "", append(args, "--server", url, "--token", "t")...)
		require.NoError(t, err, args)
		assert.JSONEq(t, want, out, args)
	}
	out, err := runCLI(t, "", "status", "--json", "notifications", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, out, `"sender": null`)
}

func TestOpenInBrowser_ErrorDoesNotRepeatAddress(t *testing.T) {
	isolateConfigDir(t)
	t.Setenv("BROWSER", "/없는-브라우저")
	err := gitutil.OpenInBrowser("http://h/a")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "http://h/a")
}

func TestSpacedSwitch_HintWithoutArguments(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "admin", "webhook", "create", "-R", "a/b", "--url", "https://h", "--git-push", "false", "--server", "http://h", "--token", "t")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--옵션=false")
}

func TestLogout_TellsEnvironmentToken(t *testing.T) {
	isolateConfigDir(t)
	cfg, err := config.Load()
	require.NoError(t, err)
	cfg.SetHost("http://h", "saved")
	require.NoError(t, config.Save(cfg))
	t.Setenv(config.TokenEnvVar, "other")
	_, errOut, err := runCLISplit(t, "auth", "logout", "--server", "http://h")
	require.NoError(t, err)
	assert.Contains(t, errOut, config.TokenEnvVar)
}
