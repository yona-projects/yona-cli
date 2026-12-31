package config

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 컨테이너에 파일 하나만 연결하면 그 파일은 이름을 바꿔 덮을 수 없다. 그러면 그 파일에 직접 쓴다.
func TestReplaceFile_MountedFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "config.yml")
	require.NoError(t, os.WriteFile(file, []byte("old"), 0o600))
	t.Cleanup(func() { rename = os.Rename })
	rename = func(from, to string) error {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EBUSY}
	}
	require.NoError(t, ReplaceFile(file, []byte("new"), func(mode os.FileMode) os.FileMode { return mode }))
	data, err := os.ReadFile(file)
	require.NoError(t, err)
	assert.Equal(t, "new", string(data))
	left, _ := os.ReadDir(dir)
	assert.Len(t, left, 1)
}
