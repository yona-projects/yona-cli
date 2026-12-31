package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOption_MissingValueBeforeCommand(t *testing.T) {
	isolateConfigDir(t)
	for option, args := range map[string][]string{"-R": {"-R"}, "--repo": {"issue", "--repo"}, "--page": {"issue", "--page"}} {
		_, err := runCLI(t, "", args...)
		assert.EqualError(t, err, "옵션에 값이 없습니다: "+option)
	}
	_, err := runCLI(t, "", "-R", "a/b")
	assert.ErrorContains(t, err, "yona 뒤에 하위 명령을 적으세요(적은 옵션: -R)")
}

func TestAlias_TypedJSONReplacesStored(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"items":[{"number":7,"title":"x"}]}`)
	_, err := runCLI(t, "", "alias", "set", "wj", "issue list -R a/b --json number")
	require.NoError(t, err)
	for _, args := range [][]string{{"wj", "--json", "title"}, {"--json", "title", "wj"}, {"wj", "--json=title"}} {
		out, err := runCLI(t, "", append(args, "--server", url, "--token", "t")...)
		require.NoError(t, err, args)
		assert.JSONEq(t, `[{"title":"x"}]`, out, args)
	}
	out, err := runCLI(t, "", "wj", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.JSONEq(t, `[{"number":7}]`, out)
}
