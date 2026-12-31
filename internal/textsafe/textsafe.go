// Package textsafe는 다른 사람이 쓴 글을 단말기에 안전하게 보이도록 다듬는다.
package textsafe

import (
	"strings"
	"unicode"
)

// Printable은 줄바꿈과 탭을 뺀 제어 문자와, 글의 방향을 바꾸거나 보이지 않는 문자를 지운다. 제목이나 본문에
// 든 그런 문자가 읽는 사람의 단말기를 움직이거나 앞의 출력을 지우거나 글을 다르게 보이게 하지 못한다. 그림
// 문자를 잇는 문자(U+200C, U+200D)는 남긴다.
func Printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || misleading(r)) {
			return -1
		}
		return r
	}, s)
}

// OneLine은 줄바꿈과 탭, 제어 문자를 공백 하나로 바꾼 한 줄이다. 한 줄에 한 건씩 탭으로 나눠 출력하는 목록에서 쓴다.
func OneLine(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r):
			return ' '
		case misleading(r):
			return -1
		}
		return r
	}, s)), " ")
}

// misleading은 글의 방향을 바꾸는 문자와 폭이 없는 문자다.
func misleading(r rune) bool {
	switch {
	case r == 0x061C, r == 0x200B, r == 0x200E, r == 0x200F, r == 0xFEFF, r >= 0x202A && r <= 0x202E, r >= 0x2060 && r <= 0x206F:
		return true
	}
	return false
}
