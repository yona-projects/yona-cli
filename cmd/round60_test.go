package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 하위 명령 앞에 옵션이 든 별칭의 도움말도 그 하위 명령의 것이다.
func TestAliasHelp_OptionBeforeSubcommand(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "alias", "set", "q", "issue -R a/b list")
	require.NoError(t, err)
	for _, args := range [][]string{{"q", "--help"}, {"q", "-h"}, {"help", "q"}, {"--help", "q"}} {
		out, err := runCLI(t, "", args...)
		require.NoError(t, err, args)
		assert.Contains(t, out, "yona issue list [flags]", args)
	}
}
