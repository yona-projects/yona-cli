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
		case unicode.IsControl(r), r == 0x2028, r == 0x2029:
			return ' '
		case misleading(r):
			return -1
		}
		return r
	}, s)), " ")
}

// Visible은 숨은 문자를 지우지 않고 `<U+202E>`처럼 눈에 보이게 바꾼다. 코드의 변경을 검토하는 사람이 숨은 문자를
// 모르고 지나치지 않게 한다. [Printable]이 지우는 것에 더해, 그림 문자에 붙지 않은 이음 문자와 모양 선택자도
// 드러낸다. 줄 끝의 CR은 그대로 둔다.
func Visible(s string) string {
	var b strings.Builder
	runes := []rune(s)
	for i, r := range runes {
		if hidden(runes, i) {
			fmt.Fprintf(&b, "<U+%04X>", r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// VisibleName은 한 줄에 적는 이름이다. [Visible]에 더해 줄바꿈과 탭도 드러낸다.
func VisibleName(s string) string {
	return strings.NewReplacer("\n", "<U+000A>", "\t", "<U+0009>", "\r", "<U+000D>").Replace(Visible(s))
}

func hidden(runes []rune, i int) bool {
	r := runes[i]
	switch {
	case r == '\n', r == '\t':
		return false
	case r == '\r':
		return i+1 < len(runes) && runes[i+1] != '\n'
	case r == 0x200C, r == 0x200D, r >= 0xFE00 && r <= 0xFE0F:
		return i == 0 || !pictured(runes[i-1])
	}
	return unicode.IsControl(r) || misleading(r)
}

// pictured는 이음 문자와 모양 선택자가 뒤따를 수 있는 그림 문자다. 피부색(So가 아닌 Sk)과 앞의 선택자, 숫자 키도 든다.
func pictured(r rune) bool {
	return unicode.In(r, unicode.So, unicode.Sk) || r >= 0xFE00 && r <= 0xFE0F || strings.ContainsRune("0123456789#*‼⁉", r)
}

// misleading은 글의 방향을 바꾸는 문자와 보이지 않는 문자다. 꼬리표 문자(U+E0000~U+E007F)와 모양 선택자
// 보충(U+E0100~U+E01EF)은 사람에게는 보이지 않고 출력을 읽는 프로그램에게만 전해지는 글을 숨길 수 있고, 한글 채움
// 문자는 이름처럼 보이지 않는 이름을 만든다.
func misleading(r rune) bool {
	switch {
	case r == 0x00AD, r == 0x061C, r == 0x115F, r == 0x1160, r == 0x180E, r == 0x200B, r == 0x200E, r == 0x200F, r == 0x3164, r == 0xFEFF, r == 0xFFA0,
		r >= 0x2028 && r <= 0x202E, r >= 0x2060 && r <= 0x206F, r >= 0xE0000 && r <= 0xE007F, r >= 0xE0100 && r <= 0xE01EF:
		return true
	}
	return false
}
