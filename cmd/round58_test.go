package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAliasList_SaysWhenEmpty(t *testing.T) {
	isolateConfigDir(t)
	out, err := runCLI(t, "", "alias", "list")
	require.NoError(t, err)
	assert.Equal(t, "등록된 별칭이 없습니다.\n", out)
}

func TestTeamMemberAddHelp_NamesInactiveAccount(t *testing.T) {
	out, err := runCLI(t, "", "team", "member", "add", "--help")
	require.NoError(t, err)
	assert.Contains(t, out, "활성 계정이 아니")
}
