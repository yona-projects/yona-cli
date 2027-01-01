package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// 로그인하지 않았으면 -R을 주라고 하기 전에 로그인부터 알린다.
func TestNotLoggedIn_IsToldFirst(t *testing.T) {
	isolateConfigDir(t)
	t.Chdir(t.TempDir())
	_, err := runCLI(t, "", "issue", "list")
	assert.ErrorContains(t, err, "로그인")
	assert.NotContains(t, err.Error(), "--repo")
}
