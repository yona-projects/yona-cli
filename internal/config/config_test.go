package config

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func withTempConfigDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv(ConfigDirEnvVar, dir)
	unsetenv(t, ServerEnvVar)
	unsetenv(t, TokenEnvVar)
	return dir
}

func TestLoad_ReturnsEmptyConfigWhenFileMissing(t *testing.T) {
	withTempConfigDir(t)

	cfg, err := Load()

	require.NoError(t, err)
	assert.Empty(t, cfg.CurrentHost)
	assert.NotNil(t, cfg.Hosts)
	assert.Empty(t, cfg.Hosts)
}

func TestSaveAndLoad_RoundTrips(t *testing.T) {
	dir := withTempConfigDir(t)

	cfg := &Config{Hosts: map[string]Host{}}
	cfg.SetHost("https://yona.example.com", "secret-token")

	require.NoError(t, Save(cfg))

	path := filepath.Join(dir, "config.yml")
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	loaded, err := Load()
	require.NoError(t, err)
	assert.Equal(t, "https://yona.example.com", loaded.CurrentHost)
	assert.Equal(t, "secret-token", loaded.Hosts["https://yona.example.com"].Token)
}

func TestRemoveHost_ClearsCurrentHostWhenMatching(t *testing.T) {
	withTempConfigDir(t)

	cfg := &Config{Hosts: map[string]Host{}}
	cfg.SetHost("https://a.example.com", "token-a")

	cfg.RemoveHost("https://a.example.com")

	assert.Empty(t, cfg.CurrentHost)
	_, ok := cfg.Hosts["https://a.example.com"]
	assert.False(t, ok)
}

func TestRemoveHost_KeepsCurrentHostWhenNotMatching(t *testing.T) {
	withTempConfigDir(t)

	cfg := &Config{Hosts: map[string]Host{}}
	cfg.SetHost("https://a.example.com", "token-a")
	cfg.Hosts["https://b.example.com"] = Host{Token: "token-b"}

	cfg.RemoveHost("https://b.example.com")

	assert.Equal(t, "https://a.example.com", cfg.CurrentHost)
}

func TestResolveServer_PrefersFlagOverEnvOverConfig(t *testing.T) {
	withTempConfigDir(t)
	cfg := &Config{Hosts: map[string]Host{}}
	cfg.SetHost("https://config.example.com", "tok")
	require.NoError(t, Save(cfg))
	t.Setenv(ServerEnvVar, "https://env.example.com")

	server, err := ResolveServer("https://flag.example.com")

	require.NoError(t, err)
	assert.Equal(t, "https://flag.example.com", server)
}

func TestResolveServer_FallsBackToEnvThenConfig(t *testing.T) {
	withTempConfigDir(t)
	cfg := &Config{Hosts: map[string]Host{}}
	cfg.SetHost("https://config.example.com", "tok")
	require.NoError(t, Save(cfg))

	server, err := ResolveServer("")
	require.NoError(t, err)
	assert.Equal(t, "https://config.example.com", server)

	t.Setenv(ServerEnvVar, "https://env.example.com")
	server, err = ResolveServer("")
	require.NoError(t, err)
	assert.Equal(t, "https://env.example.com", server)
}

func TestResolveServer_ErrorsWhenNothingConfigured(t *testing.T) {
	withTempConfigDir(t)

	_, err := ResolveServer("")

	assert.ErrorIs(t, err, ErrNoHost)
}

func TestResolveToken_PrefersFlagThenEnvThenConfig(t *testing.T) {
	withTempConfigDir(t)
	cfg := &Config{Hosts: map[string]Host{}}
	cfg.SetHost("https://yona.example.com", "config-token")
	require.NoError(t, Save(cfg))

	server, token, err := ResolveToken("https://yona.example.com", "flag-token")
	require.NoError(t, err)
	assert.Equal(t, "https://yona.example.com", server)
	assert.Equal(t, "flag-token", token)

	t.Setenv(TokenEnvVar, "env-token")
	server, token, err = ResolveToken("https://yona.example.com", "")
	require.NoError(t, err)
	assert.Equal(t, "https://yona.example.com", server)
	assert.Equal(t, "env-token", token)

	unsetenv(t, TokenEnvVar)
	server, token, err = ResolveToken("https://yona.example.com", "")
	require.NoError(t, err)
	assert.Equal(t, "https://yona.example.com", server)
	assert.Equal(t, "config-token", token)
}

func TestResolveToken_ErrorsWhenServerHasNoStoredToken(t *testing.T) {
	withTempConfigDir(t)

	_, _, err := ResolveToken("https://unknown.example.com", "")

	assert.ErrorIs(t, err, ErrNoHost)
}

func TestUseHost_SwitchesCurrentHostWhenRegistered(t *testing.T) {
	withTempConfigDir(t)
	cfg := &Config{Hosts: map[string]Host{}}
	cfg.SetHost("https://a.example.com", "token-a")
	cfg.Hosts["https://b.example.com"] = Host{Token: "token-b"}

	err := cfg.UseHost("https://b.example.com")

	require.NoError(t, err)
	assert.Equal(t, "https://b.example.com", cfg.CurrentHost)
	assert.Equal(t, "token-a", cfg.Hosts["https://a.example.com"].Token)
}

func TestUseHost_ErrorsWhenHostNotRegistered(t *testing.T) {
	withTempConfigDir(t)
	cfg := &Config{Hosts: map[string]Host{}}

	err := cfg.UseHost("https://unknown.example.com")

	assert.ErrorIs(t, err, ErrHostNotRegistered)
}

func TestSetSettingAndGetSetting_RoundTrips(t *testing.T) {
	dir := withTempConfigDir(t)

	cfg := &Config{Hosts: map[string]Host{}}
	cfg.SetSetting("browser", "chromium")
	require.NoError(t, Save(cfg))

	path := filepath.Join(dir, "config.yml")
	_, err := os.Stat(path)
	require.NoError(t, err)

	loaded, err := Load()
	require.NoError(t, err)
	value, ok := loaded.GetSetting("browser")
	assert.True(t, ok)
	assert.Equal(t, "chromium", value)
}

func TestGetSetting_MissingKeyReturnsFalse(t *testing.T) {
	withTempConfigDir(t)
	cfg := &Config{Hosts: map[string]Host{}}

	_, ok := cfg.GetSetting("browser")

	assert.False(t, ok)
}

func TestSetAliasAndRemoveAlias_RoundTrips(t *testing.T) {
	withTempConfigDir(t)
	cfg := &Config{Hosts: map[string]Host{}}

	cfg.SetAlias("pv", "pr view")
	require.NoError(t, Save(cfg))

	loaded, err := Load()
	require.NoError(t, err)
	assert.Equal(t, "pr view", loaded.Aliases["pv"])

	removed := loaded.RemoveAlias("pv")
	assert.True(t, removed)
	_, ok := loaded.Aliases["pv"]
	assert.False(t, ok)
}

func TestRemoveAlias_ReturnsFalseWhenNotRegistered(t *testing.T) {
	withTempConfigDir(t)
	cfg := &Config{Hosts: map[string]Host{}}

	assert.False(t, cfg.RemoveAlias("unknown"))
}

func TestSetHostUser_StoresLoginIDNextToTheToken(t *testing.T) {
	withTempConfigDir(t)
	cfg := &Config{Hosts: map[string]Host{}}

	cfg.SetHostUser("https://yona.example.com", "secret-token", "jiho")
	require.NoError(t, Save(cfg))

	loaded, err := Load()
	require.NoError(t, err)
	assert.Equal(t, "jiho", loaded.Hosts["https://yona.example.com"].User)
	assert.Equal(t, "secret-token", loaded.Hosts["https://yona.example.com"].Token)
	assert.Equal(t, "https://yona.example.com", loaded.CurrentHost)
}

func TestLookupCredential_MatchesSchemeHostAndPort(t *testing.T) {
	cfg := &Config{Hosts: map[string]Host{}}
	cfg.SetHostUser("https://yona.example.com", "tok-a", "alice")
	cfg.SetHostUser("http://localhost:9000", "tok-b", "bob")

	host, _ := cfg.LookupCredential("https", "yona.example.com", "")
	assert.NotEmpty(t, host.Token)
	assert.Equal(t, "https://yona.example.com", host.Server)
	assert.Equal(t, "alice", host.User)
	assert.Equal(t, "tok-a", host.Token)

	host, _ = cfg.LookupCredential("http", "localhost:9000", "")
	assert.NotEmpty(t, host.Token)
	assert.Equal(t, "bob", host.User)

	host, _ = cfg.LookupCredential("http", "yona.example.com", "")
	assert.Empty(t, host.Token, "스킴이 다르면 다른 서버다")
	host, _ = cfg.LookupCredential("https", "other.example.com", "")
	assert.Empty(t, host.Token)
	host, _ = cfg.LookupCredential("https", "YONA.example.com", "")
	assert.NotEmpty(t, host.Token, "호스트 이름은 대소문자를 가리지 않는다")
}

func TestLookupCredential_ServerWithTrailingSlashAndContextPath(t *testing.T) {
	cfg := &Config{Hosts: map[string]Host{}}
	cfg.SetHostUser("https://example.com/yona/", "tok", "alice")

	host, _ := cfg.LookupCredential("https", "example.com", "")
	assert.NotEmpty(t, host.Token)
	assert.Equal(t, "tok", host.Token)
}

// 한 호스트의 서버들은 하위 경로로 가린다. 경로를 모르면 다른 서버의 토큰을 보낼 수 있으므로 답하지 않는다.
func TestLookupCredential_ChoosesServerBySubPath(t *testing.T) {
	cfg := &Config{Hosts: map[string]Host{}}
	for server, token := range map[string]string{"https://y.example.com": "root", "https://y.example.com/yona": "one", "https://y.example.com/yona2/": "two", "https://z.example.com/yona": "z"} {
		cfg.SetHostUser(server, token, "u")
	}
	for range 5 {
		for _, c := range []struct{ host, path, want string }{
			{"y.example.com", "yona2/acme/web.git", "two"}, {"y.example.com", "yona/acme/web.git", "one"}, {"y.example.com", "acme/web.git", "root"}, {"y.example.com:443", "yona/acme/web", "one"},
			{"y.example.com", "yona/proj", "root"}, {"y.example.com", "yona/proj.git/info/lfs", "root"}, {"y.example.com", "yona/acme/web.git/info/lfs", "one"},
			{"y.example.com", "yona/info/web.git", "one"}, {"y.example.com", "yona/info/lfs-server", "one"}, {"y.example.com", "yona/acme/info/lfs.git", "one"}, {"y.example.com", "yona/acme/info/lfs", "one"}, {"y.example.com", "yona/acme/info/info/lfs", "one"}, {"y.example.com", "yona/acme/info.git/info/lfs/locks", "one"},
			{"y.example.com", "", ""}, {"z.example.com", "", "z"}, {"z.example.com", "other/acme/web.git", ""},
		} {
			found, _ := cfg.LookupCredential("https", c.host, c.path)
			assert.Equal(t, c.want, found.Token, c.host+" "+c.path)
		}
	}
}

// 쓰다가 실패해도 있던 설정이 남도록 다른 파일에 쓴 뒤 바꾼다. 심볼릭 링크는 링크로 남긴다.
func TestSave_ReplacesFileAtOnceAndKeepsLink(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(ConfigDirEnvVar, dir)
	target := filepath.Join(t.TempDir(), "real.yml")
	require.NoError(t, os.WriteFile(target, []byte("current_host: a\n"), 0o600))
	require.NoError(t, os.Symlink(target, filepath.Join(dir, "config.yml")))
	before, err := os.Stat(target)
	require.NoError(t, err)
	require.NoError(t, Save(&Config{CurrentHost: "b"}))
	after, err := os.Stat(target)
	require.NoError(t, err)
	assert.False(t, os.SameFile(before, after), "있던 파일을 비우고 쓰지 않는다")
	assert.Equal(t, os.FileMode(0o600), after.Mode().Perm())
	link, err := os.Lstat(filepath.Join(dir, "config.yml"))
	require.NoError(t, err)
	assert.NotZero(t, link.Mode()&os.ModeSymlink)
	left, err := os.ReadDir(filepath.Dir(target))
	require.NoError(t, err)
	assert.Len(t, left, 1, "임시 파일을 남기지 않는다")
}

// unsetenv는 시험 동안 환경 변수를 지우고 끝나면 되돌린다. 빈 값은 오류이므로 비우는 것으로는 안 된다.
func unsetenv(t *testing.T, name string) {
	t.Helper()
	t.Setenv(name, "")
	require.NoError(t, os.Unsetenv(name))
}

// 아직 없는 파일을 가리키는 링크도 링크로 남기고, 쓸 수 있는지 보는 동안 설정 파일을 만들거나 지우지 않는다.
func TestCheckWritableAndSave_KeepDanglingLink(t *testing.T) {
	dir, dotfiles := t.TempDir(), t.TempDir()
	t.Setenv(ConfigDirEnvVar, dir)
	link, target := filepath.Join(dir, "config.yml"), filepath.Join(dotfiles, "yona.yml")
	require.NoError(t, os.Symlink(target, link))
	require.NoError(t, CheckWritable())
	left, err := os.ReadDir(dotfiles)
	require.NoError(t, err)
	assert.Empty(t, left)
	info, err := os.Lstat(link)
	if assert.NoError(t, err) {
		assert.NotZero(t, info.Mode()&os.ModeSymlink)
	}
	require.NoError(t, Save(&Config{CurrentHost: "b"}))
	assert.FileExists(t, target)
	info, err = os.Lstat(link)
	require.NoError(t, err)
	assert.NotZero(t, info.Mode()&os.ModeSymlink)
}

// 설정 디렉터리도 링크이면 상대 링크는 실제 디렉터리에서 푼다. 읽는 파일과 쓰는 파일이 같아야 한다.
func TestSave_ResolvesRelativeLinkFromRealDirectory(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"dotfiles/yona", "dotfiles/secrets", "home/secrets"} {
		require.NoError(t, os.MkdirAll(filepath.Join(root, dir), 0o700))
	}
	require.NoError(t, os.Symlink(filepath.Join(root, "dotfiles/yona"), filepath.Join(root, "home/yona")))
	require.NoError(t, os.Symlink("../secrets/yona.yml", filepath.Join(root, "dotfiles/yona/config.yml")))
	t.Setenv(ConfigDirEnvVar, filepath.Join(root, "home/yona"))
	for _, current := range []string{"first", "second"} { // 가리키는 파일이 없을 때와 있을 때
		require.NoError(t, CheckWritable())
		require.NoError(t, Save(&Config{CurrentHost: current}))
		loaded, err := Load()
		require.NoError(t, err)
		assert.Equal(t, current, loaded.CurrentHost)
		assert.NoFileExists(t, filepath.Join(root, "home/secrets/yona.yml"))
	}
}

// 새 파일로 바꿔도 소유자와 그룹이 그대로이다. root로 한 번 부른 뒤 원래 사용자가 읽지 못하게 되지 않는다.
func TestSave_KeepsOwner(t *testing.T) {
	groups, err := os.Getgroups()
	require.NoError(t, err)
	other := slices.IndexFunc(groups, func(g int) bool { return g != os.Getegid() })
	if runtime.GOOS == "windows" || other < 0 {
		t.Skip("바꿀 수 있는 다른 그룹이 없다")
	}
	t.Setenv(ConfigDirEnvVar, t.TempDir())
	require.NoError(t, Save(&Config{CurrentHost: "a"}))
	path, err := Path()
	require.NoError(t, err)
	require.NoError(t, os.Chown(path, -1, groups[other]))
	require.NoError(t, os.Chmod(path, 0o640))
	before, err := os.Stat(path)
	require.NoError(t, err)
	require.NoError(t, Save(&Config{CurrentHost: "b"}))
	after, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o640), after.Mode().Perm(), "그룹이 읽게 한 것도 그대로이다")
	require.NoError(t, os.Chmod(path, 0o644))
	require.NoError(t, Save(&Config{CurrentHost: "c"}))
	open, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o640), open.Mode().Perm(), "다른 모든 사용자가 읽는 것은 막는다")
	assert.Equal(t, reflect.ValueOf(before.Sys()).Elem().FieldByName("Gid").Uint(), reflect.ValueOf(after.Sys()).Elem().FieldByName("Gid").Uint())
}

// 디스크가 차서 새 파일을 만들지 못하면 있던 파일을 비우지 않는다. 옆에 만들 권한만 없으면 직접 쓴다.
func TestSave_KeepsFileWhenDiskIsFull(t *testing.T) {
	t.Setenv(ConfigDirEnvVar, t.TempDir())
	require.NoError(t, Save(&Config{CurrentHost: "a"}))
	t.Cleanup(func() { createTemp = os.CreateTemp })
	for _, c := range []struct {
		cause error
		want  string
	}{{syscall.ENOSPC, "a"}, {syscall.EACCES, "b"}} {
		createTemp = func(string, string) (*os.File, error) { return nil, &os.PathError{Op: "open", Path: "x", Err: c.cause} }
		err := Save(&Config{CurrentHost: "b"})
		assert.Equal(t, c.want == "a", err != nil, c.cause)
		loaded, err := Load()
		require.NoError(t, err)
		assert.Equal(t, c.want, loaded.CurrentHost, c.cause)
	}
}

// 파이프로 이어진 /dev/stdout 같은 곳에는 직접 쓴다. 링크를 풀면 없는 경로가 된다.
func TestReplaceFile_WritesToPipe(t *testing.T) {
	if _, err := os.Stat("/dev/fd"); err != nil {
		t.Skip("/dev/fd가 없다")
	}
	read, write, err := os.Pipe()
	require.NoError(t, err)
	defer read.Close()
	require.NoError(t, ReplaceFile(fmt.Sprintf("/dev/fd/%d", write.Fd()), []byte("x"), func(m os.FileMode) os.FileMode { return m }))
	require.NoError(t, write.Close())
	data, err := io.ReadAll(read)
	require.NoError(t, err)
	assert.Equal(t, "x", string(data))
}

// 직접 쓸 때도 다른 모든 사용자의 권한은 거둔다.
func TestSave_RestrictsModeOnDirectWrite(t *testing.T) {
	t.Setenv(ConfigDirEnvVar, t.TempDir())
	path, err := Path()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte("current_host: a\n"), 0o600))
	require.NoError(t, os.Chmod(path, 0o644))
	t.Cleanup(func() { createTemp = os.CreateTemp })
	createTemp = func(string, string) (*os.File, error) { return nil, os.ErrPermission }
	require.NoError(t, Save(&Config{CurrentHost: "b"}))
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o640), info.Mode().Perm())
}

// 새 파일을 다 쓴 뒤에 직접 쓰게 되면 새 파일부터 지운다. 두 벌이 들어갈 자리가 없으면 있던 파일을 비운 채 실패한다.
func TestReplaceFile_FreesCopyBeforeWritingDirectly(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "b.json")
	require.NoError(t, os.WriteFile(path, []byte("old"), 0o600))
	t.Cleanup(func() { rename, writeDirectly = os.Rename, os.WriteFile })
	rename = func(string, string) error { return syscall.EBUSY }
	left := -1
	writeDirectly = func(name string, data []byte, mode os.FileMode) error {
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		left = len(entries)
		return os.WriteFile(name, data, mode)
	}
	require.NoError(t, ReplaceFile(path, []byte("new"), func(m os.FileMode) os.FileMode { return m }))
	assert.Equal(t, 1, left)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "new", string(data))
}
