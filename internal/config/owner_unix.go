//go:build !windows

package config

import (
	"os"
	"syscall"
)

// keepOwner는 새 파일의 소유자와 그룹을 있던 파일과 같게 한다. root로 한 번 부른 뒤 원래 사용자가 설정을 읽지 못하게 되는
// 것을 막는다.
func keepOwner(path string, existing os.FileInfo) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	was, ok := existing.Sys().(*syscall.Stat_t)
	now, known := info.Sys().(*syscall.Stat_t)
	if !ok || !known || was.Uid == now.Uid && was.Gid == now.Gid {
		return nil
	}
	return os.Chown(path, int(was.Uid), int(was.Gid))
}
