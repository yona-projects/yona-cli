package cmd

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yona-projects/yona-cli/internal/config"
)

// 기본 로그인은 기기 인증이다: 코드를 요청하고, 승인 주소와 일회용 코드를 보여 주고, 토큰을 받아 저장한다.
func TestAuthLogin_DeviceFlow_SavesTokenAndUser(t *testing.T) {
	isolateConfigDir(t)
	f := newFakeYona(t)

	out, err := runCLI(t, "", "auth", "login", "--server", f.URL, "--no-browser", "--no-git-setup")

	require.NoError(t, err)
	assert.Contains(t, out, "BCDF-GHJK")
	assert.Contains(t, out, f.URL+"/users/device?user_code=BCDF-GHJK")
	assert.Contains(t, out, "jiho")
	cfg, loadErr := config.Load()
	require.NoError(t, loadErr)
	assert.Equal(t, f.URL, cfg.CurrentHost)
	assert.Equal(t, f.ValidToken, cfg.Hosts[f.URL].Token)
	assert.Equal(t, "jiho", cfg.Hosts[f.URL].User)
	require.Len(t, f.DeviceForms, 1)
	assert.Contains(t, f.DeviceForms[0].Get("client_name"), "yona-cli", "기기 이름에 CLI 이름이 들어 있다")
	assert.Equal(t, "", f.DeviceForms[0].Get("scope"), "범위를 지정하지 않으면 서버 기본(사이트 관리자를 뺀 모든 일반 범위)에 맡긴다")
}

func TestAuthLogin_DeviceFlow_OpensTheBrowserUnlessAsked(t *testing.T) {
	isolateConfigDir(t)
	f := newFakeYona(t)
	var opened []string
	openBrowser = func(u string) error { opened = append(opened, u); return nil }

	_, err := runCLI(t, "", "auth", "login", "--server", f.URL, "--no-git-setup")

	require.NoError(t, err)
	assert.Equal(t, []string{f.URL + "/users/device?user_code=BCDF-GHJK"}, opened)
}

func TestAuthLogin_DeviceFlow_PassesRequestedScopes(t *testing.T) {
	isolateConfigDir(t)
	f := newFakeYona(t)

	_, err := runCLI(t, "", "auth", "login", "--server", f.URL, "--no-browser", "--no-git-setup", "--scopes", "repo,read:org")

	require.NoError(t, err)
	assert.Equal(t, "repo read:org", f.DeviceForms[0].Get("scope"))
}

func TestAuthLogin_DeviceFlow_DeniedDoesNotSave(t *testing.T) {
	isolateConfigDir(t)
	f := newFakeYona(t)
	f.DenyDevice = true

	_, err := runCLI(t, "", "auth", "login", "--server", f.URL, "--no-browser", "--no-git-setup")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "거절")
	cfg, loadErr := config.Load()
	require.NoError(t, loadErr)
	assert.Empty(t, cfg.Hosts)
}

// 로그인하면 Git 전역 설정에 자격 증명 도우미가 걸려 git clone/push가 저장된 토큰을 쓴다.
func TestAuthLogin_ConfiguresGitCredentialHelper(t *testing.T) {
	isolateConfigDir(t)
	f := newFakeYona(t)

	out, err := runCLI(t, "", "auth", "login", "--server", f.URL, "--no-browser")

	require.NoError(t, err)
	assert.Contains(t, out, "Git")
	helpers, gitErr := exec.Command("git", "config", "--global", "--includes", "--get-all", "credential."+f.URL+".helper").Output()
	require.NoError(t, gitErr)
	assert.Contains(t, string(helpers), "auth git-credential")
}

func TestAuthLogin_NoGitSetupLeavesGitConfigAlone(t *testing.T) {
	isolateConfigDir(t)
	f := newFakeYona(t)

	_, err := runCLI(t, "", "auth", "login", "--server", f.URL, "--no-browser", "--no-git-setup")

	require.NoError(t, err)
	_, gitErr := exec.Command("git", "config", "--global", "--includes", "--get-all", "credential."+f.URL+".helper").Output()
	assert.Error(t, gitErr, "설정한 적이 없으면 git config가 실패한다")
}

func TestAuthSetupGit_ConfiguresEveryLoggedInHostAndIsIdempotent(t *testing.T) {
	isolateConfigDir(t)
	f := newFakeYona(t)
	loginTo(t, f)

	_, err := runCLI(t, "", "auth", "setup-git")
	require.NoError(t, err)
	_, err = runCLI(t, "", "auth", "setup-git")
	require.NoError(t, err)

	helpers, gitErr := exec.Command("git", "config", "--global", "--includes", "--get-all", "credential."+f.URL+".helper").Output()
	require.NoError(t, gitErr)
	lines := strings.Split(strings.TrimSuffix(string(helpers), "\n"), "\n")
	assert.Equal(t, 2, len(lines), "비어 있는 줄(기존 도우미 끊기)과 yona 도우미 한 줄뿐이다: %q", lines)
	assert.Equal(t, "", lines[0])
	assert.Contains(t, lines[1], "auth git-credential")
}

func TestAuthSetupGit_ErrorsWhenNotLoggedIn(t *testing.T) {
	isolateConfigDir(t)

	_, err := runCLI(t, "", "auth", "setup-git")

	require.Error(t, err)
}

// --- git credential helper 프로토콜 ---

func TestGitCredential_GetAnswersWithUserAndTokenForKnownHost(t *testing.T) {
	isolateConfigDir(t)
	cfg := &config.Config{Hosts: map[string]config.Host{}}
	cfg.SetHostUser("https://yona.example.com", "tok-abc", "alice")
	require.NoError(t, config.Save(cfg))

	out, err := runCLI(t, "protocol=https\nhost=yona.example.com\npath=alice/proj.git\n\n", "auth", "git-credential", "get")

	require.NoError(t, err)
	assert.Equal(t, "username=alice\npassword=tok-abc\n", out)
}

func TestGitCredential_GetIsSilentForUnknownHost(t *testing.T) {
	isolateConfigDir(t)
	cfg := &config.Config{Hosts: map[string]config.Host{}}
	cfg.SetHostUser("https://yona.example.com", "tok-abc", "alice")
	require.NoError(t, config.Save(cfg))

	out, err := runCLI(t, "protocol=https\nhost=github.com\n\n", "auth", "git-credential", "get")

	require.NoError(t, err)
	assert.Equal(t, "", out, "모르는 호스트에는 아무것도 답하지 않아 다음 도우미에게 넘어간다")
}

func TestGitCredential_GetLooksUpTheUserWhenTheConfigHasNone(t *testing.T) {
	isolateConfigDir(t)
	f := newFakeYona(t)
	cfg := &config.Config{Hosts: map[string]config.Host{}}
	cfg.SetHost(f.URL, f.ValidToken) // 옛 설정 파일: 로그인 ID가 없다
	require.NoError(t, config.Save(cfg))
	host := strings.TrimPrefix(f.URL, "http://")

	out, err := runCLI(t, "protocol=http\nhost="+host+"\n\n", "auth", "git-credential", "get")

	require.NoError(t, err)
	assert.Equal(t, "username=jiho\npassword="+f.ValidToken+"\n", out)
	saved, loadErr := config.Load()
	require.NoError(t, loadErr)
	assert.Equal(t, "jiho", saved.Hosts[f.URL].User, "알아낸 로그인 ID는 설정에 남겨 다음에는 묻지 않는다")
}

func TestGitCredential_StoreAndEraseDoNothing(t *testing.T) {
	isolateConfigDir(t)
	cfg := &config.Config{Hosts: map[string]config.Host{}}
	cfg.SetHostUser("https://yona.example.com", "tok-abc", "alice")
	require.NoError(t, config.Save(cfg))

	for _, op := range []string{"store", "erase"} {
		out, err := runCLI(t, "protocol=https\nhost=yona.example.com\nusername=alice\npassword=other\n\n", "auth", "git-credential", op)
		require.NoError(t, err)
		assert.Equal(t, "", out)
	}
	saved, loadErr := config.Load()
	require.NoError(t, loadErr)
	assert.Equal(t, "tok-abc", saved.Hosts["https://yona.example.com"].Token, "Git이 저장, 삭제를 알려 와도 CLI의 토큰은 그대로다")
}
