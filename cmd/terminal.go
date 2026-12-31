package cmd

import (
	"os"

	"github.com/mattn/go-isatty"
)

// isTerminal은 출력이 단말기인지 답한다. Windows의 Git Bash처럼 파이프로 잇는 단말기도 알아본다. 시험에서 바꿔 끼운다.
var isTerminal = func(out any) bool {
	file, ok := out.(*os.File)
	return ok && (isatty.IsTerminal(file.Fd()) || isatty.IsCygwinTerminal(file.Fd()))
}
