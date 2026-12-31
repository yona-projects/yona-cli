package cmd

import "os"

// isTerminal은 출력이 단말기인지 답한다. 시험에서 바꿔 끼운다.
var isTerminal = func(out any) bool {
	file, ok := out.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
