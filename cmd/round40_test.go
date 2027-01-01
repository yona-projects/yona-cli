package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yona-projects/yona-cli/internal/config"
	"github.com/yona-projects/yona-cli/internal/gitutil"
)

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
	assert.Contains(t, err.Error(), "=false")
}

func TestLogout_TellsEnvironmentToken(t *testing.T) {
	isolateConfigDir(t)
	cfg, err := config.Load()
	require.NoError(t, err)
	cfg.SetHost("http://h", "saved", "")
	require.NoError(t, config.Save(cfg))
	t.Setenv(config.TokenEnvVar, "other")
	_, errOut, err := runCLISplit(t, "auth", "logout", "--server", "http://h")
	require.NoError(t, err)
	assert.Contains(t, errOut, config.TokenEnvVar)
}
