package config

import (
	"os"
	"path/filepath"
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

	host, ok := cfg.LookupCredential("https", "yona.example.com")
	assert.True(t, ok)
	assert.Equal(t, "https://yona.example.com", host.Server)
	assert.Equal(t, "alice", host.User)
	assert.Equal(t, "tok-a", host.Token)

	host, ok = cfg.LookupCredential("http", "localhost:9000")
	assert.True(t, ok)
	assert.Equal(t, "bob", host.User)

	_, ok = cfg.LookupCredential("http", "yona.example.com")
	assert.False(t, ok, "스킴이 다르면 다른 서버다")
	_, ok = cfg.LookupCredential("https", "other.example.com")
	assert.False(t, ok)
	_, ok = cfg.LookupCredential("https", "YONA.example.com")
	assert.True(t, ok, "호스트 이름은 대소문자를 가리지 않는다")
}

func TestLookupCredential_ServerWithTrailingSlashAndContextPath(t *testing.T) {
	cfg := &Config{Hosts: map[string]Host{}}
	cfg.SetHostUser("https://example.com/yona/", "tok", "alice")

	host, ok := cfg.LookupCredential("https", "example.com")
	assert.True(t, ok)
	assert.Equal(t, "tok", host.Token)
}

// unsetenv는 시험 동안 환경 변수를 지우고 끝나면 되돌린다. 빈 값은 오류이므로 비우는 것으로는 안 된다.
func unsetenv(t *testing.T, name string) {
	t.Helper()
	t.Setenv(name, "")
	require.NoError(t, os.Unsetenv(name))
}
