package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 별칭에 적은 토큰은 오류에도, 등록한 뒤의 안내와 목록에도 보이지 않는다. 별칭은 적은 그대로 저장한다.
func TestAlias_DoesNotShowToken(t *testing.T) {
	isolateConfigDir(t)
	for _, expansion := range []string{"isue list --token legacytok999", "yona issue list --token=legacytok999", `isue list --token "legacytok999"`} {
		_, err := runCLI(t, "", "alias", "set", "mine", expansion)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "legacytok", expansion)
	}
	for _, expansion := range []string{"issue list --token legacytok999 -R a/b", "issue list --token=legacytok999", `issue list --token "abc" -R a/b`} {
		out, err := runCLI(t, "", "alias", "set", "mine", expansion)
		require.NoError(t, err)
		list, err := runCLI(t, "", "alias", "list")
		require.NoError(t, err)
		for _, shown := range []string{out, list} {
			assert.Contains(t, shown, "mine: issue list --token")
			assert.NotContains(t, shown, "legacytok")
			assert.NotContains(t, shown, "abc")
		}
		args, err := expandAlias([]string{"mine"}, NewRootCmd())
		require.NoError(t, err)
		assert.Condition(t, func() bool {
			for _, arg := range args {
				if arg == "legacytok999" || arg == "--token=legacytok999" || arg == "abc" {
					return true
				}
			}
			return false
		}, args)
	}
}

func TestSwitch_TextIsExplained(t *testing.T) {
	isolateConfigDir(t)
	for want, args := range map[string][]string{
		"--comment은(는) 값을 받지 않습니다. 글은 --body": {"pr", "review", "3", "-R", "a/b", "--comment", "LGTM"},
		"--remove-assignee은(는) 값을 받지 않습니다":    {"issue", "edit", "3", "-R", "a/b", "--remove-assignee", "kim"},
	} {
		_, err := runCLI(t, "", args...)
		assert.ErrorContains(t, err, want, args)
	}
}
