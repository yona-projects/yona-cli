package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yona-projects/yona-cli/internal/config"
)

// 저장된 별칭의 내용을 되풀이하는 오류, 별칭의 머리글, 복제 주소의 비밀번호도 보이지 않는다.
func TestErrors_HideSecretsInAliasHeaderAndAddress(t *testing.T) {
	isolateConfigDir(t)
	cfg, err := config.Load()
	require.NoError(t, err)
	cfg.SetAlias("mk", "issue create -R a/b --token legacytok999 --title don't")
	require.NoError(t, config.Save(cfg))
	_, err = runCLI(t, "", "mk")
	require.Error(t, err)
	assert.NotContains(t, maskTokens(err, []string{"mk"}).Error(), "legacytok999")

	for _, header := range []string{"Authorization: token legacySECRET", "authorization:Bearer yona_oat_SECRET", "Yona-Token: legacySECRET"} {
		out, err := runCLI(t, "", "alias", "set", "raw", `api -H "`+header+`" /-_-api/v1/user`)
		require.NoError(t, err)
		list, err := runCLI(t, "", "alias", "list")
		require.NoError(t, err)
		assert.NotContains(t, out+list, "SECRET", header)
		assert.Contains(t, list, "/-_-api/v1/user")
		_, err = runCLI(t, "", "alias", "set", "raw", `apy -H "`+header+`" /-_-api/v1/user`)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "SECRET", header)
	}

	for _, args := range [][]string{{"issue", "list", "-R", "https://jiho:mySECRET@yona.example.com/acme/web"}, {"project", "view", "https://jiho:my/S@SECRET@yona.example.com/acme/web"}} {
		_, err := runCLI(t, "", append(args, "--server", "http://h", "--token", "t")...)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "SECRET", args)
		assert.Contains(t, err.Error(), "@yona.example.com/acme/web")
	}
}
