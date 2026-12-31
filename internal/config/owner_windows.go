package config

import "os"

// keepOwner는 Windows에서 할 일이 없다. 새 파일은 디렉터리의 권한을 물려받는다.
func keepOwner(string, os.FileInfo) (group bool, err error) { return true, nil }
