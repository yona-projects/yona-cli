package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yona-projects/yona-cli/internal/config"
)

// 값을 받는 옵션은 gh처럼 명령 앞에도 쓸 수 있다. 뒤에 온 별칭도 풀린다.
func TestOption_BeforeCommandStillWorks(t *testing.T) {
	isolateConfigDir(t)
	cfg, err := config.Load()
	require.NoError(t, err)
	cfg.SetAlias("il", "issue list")
	require.NoError(t, config.Save(cfg))
	url, _ := answering(t, `{"items":[{"number":7,"title":"x"}]}`)
	for _, args := range [][]string{
		{"-R", "a/b", "issue", "list", "--json", "number"}, {"--repo", "a/b", "issue", "list", "--json", "number"}, {"--repo=a/b", "issue", "list", "--json", "number"}, {"-Ra/b", "issue", "list", "--json", "number"},
		{"--json", "number", "-L", "5", "issue", "list", "-R", "a/b"}, {"-R", "a/b", "il", "--json", "number"},
	} {
		out, err := runCLI(t, "", append(args, "--server", url, "--token", "t")...)
		if assert.NoError(t, err, args) {
			assert.JSONEq(t, `[{"number":7}]`, out, args)
		}
	}
}

func TestBrowse_NamesWrongTarget(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "browse", "foo", "bar", "-R", "a/b", "--server", "http://h")
	assert.ErrorContains(t, err, "알 수 없는 대상")
}

func TestAuthStatus_TokenOptionIgnoresBlankEnvironment(t *testing.T) {
	isolateConfigDir(t)
	t.Setenv(config.TokenEnvVar, "")
	_, err := runCLI(t, "", "auth", "status", "--token", "x", "--server", "http://h")
	assert.NoError(t, err)
}
