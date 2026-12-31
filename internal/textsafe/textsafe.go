// Package textsafe는 다른 사람이 쓴 글을 단말기에 안전하게 보이도록 다듬는다.
package textsafe

import (
	"fmt"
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

// Visible은 [Printable]이 지우는 문자를 지우지 않고 `<U+202E>`처럼 눈에 보이게 바꾼다. 코드의 변경을 검토하는 사람이
// 숨은 문자를 모르고 지나치지 않게 한다. 줄 끝의 CRLF는 그대로 둔다.
func Visible(s string) string {
	var b strings.Builder
	runes := []rune(s)
	for i, r := range runes {
		crlf := r == '\r' && i+1 < len(runes) && runes[i+1] == '\n'
		if r != '\n' && r != '\t' && !crlf && (unicode.IsControl(r) || misleading(r)) {
			fmt.Fprintf(&b, "<U+%04X>", r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// misleading은 글의 방향을 바꾸는 문자와 보이지 않는 문자다. 꼬리표 문자(U+E0000~U+E007F)는 사람에게는 보이지 않고
// 출력을 읽는 프로그램에게만 전해지는 글을 숨길 수 있다.
func misleading(r rune) bool {
	switch {
	case r == 0x00AD, r == 0x061C, r == 0x180E, r == 0x200B, r == 0x200E, r == 0x200F, r == 0xFEFF, r >= 0x202A && r <= 0x202E, r >= 0x2060 && r <= 0x206F, r >= 0xE0000 && r <= 0xE007F:
		return true
	}
	return false
}
