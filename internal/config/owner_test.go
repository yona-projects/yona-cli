//go:build !windows

package config

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ownedBy는 소유자와 그룹만 바꿔 보이는 파일 정보이다. 다른 사용자의 파일은 root가 아니면 만들 수 없다.
type ownedBy struct {
	os.FileInfo
	stat syscall.Stat_t
}

func (o ownedBy) Sys() any { return &o.stat }

// 넣을 수 없는 그룹이면 그룹이 같지 않다고 알린다. 부르는 쪽이 그 그룹의 권한을 다른 그룹에 주지 않는다.
func TestKeepOwner_TellsWhenGroupIsLost(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root는 어느 그룹이든 줄 수 있다")
	}
	file := filepath.Join(t.TempDir(), "c.yml")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	info, err := os.Stat(file)
	require.NoError(t, err)
	now := info.Sys().(*syscall.Stat_t)
	for gid, want := range map[uint32]bool{now.Gid: true, 0: false} {
		group, err := keepOwner(file, ownedBy{info, syscall.Stat_t{Uid: 0, Gid: gid}})
		require.NoError(t, err)
		assert.Equal(t, want, group, gid)
	}
}
