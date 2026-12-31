// Package textsafe는 다른 사람이 쓴 글을 단말기에 안전하게 보이도록 다듬는다.
package textsafe

import (
	"fmt"
	"net/url"
	"strings"
	"unicode"
)

// separators는 낱말이나 줄을 가르지만 단말기에서는 그렇게 보이지 않는 문자다. 지우면 앞뒤 낱말이 붙는다.
var separators = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n", "\v", "\n", "\f", "\n", "\u0085", "\n", "\u2800", " ")

// Printable은 줄바꿈과 탭을 뺀 제어 문자와, 글의 방향을 바꾸거나 보이지 않는 문자를 지운다. 제목이나 본문에
// 든 그런 문자가 읽는 사람의 단말기를 움직이거나 앞의 출력을 지우거나 글을 다르게 보이게 하지 못한다. 그림
// 문자를 잇는 문자(U+200C, U+200D)는 남긴다. 줄을 나누는 다른 문자는 줄바꿈으로, 빈 점자는 공백으로 바꾼다.
func Printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || misleading(r)) {
			return -1
		}
		return r
	}, separators.Replace(s))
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
	}, separators.Replace(s))), " ")
}

// Visible은 숨은 문자를 지우지 않고 `<U+202E>`처럼 눈에 보이게 바꾼다. 코드의 변경을 검토하는 사람이 숨은 문자를
// 모르고 지나치지 않게 한다. [Printable]이 지우는 것에 더해, 그림 문자를 잇거나 꾸미지 않는 이음 문자와 모양
// 선택자도 드러낸다. 줄 끝의 CR은 그대로 둔다.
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

// LinkTarget은 마크다운 링크의 주소에 든 공백과, 제어 문자와 보이지 않는 문자를 `%E2%80%AF`처럼 적는다. 바꾸거나 지우면
// 다른 파일을 가리킨다.
func LinkTarget(s string) string {
	var b strings.Builder
	runes := []rune(s)
	for i, r := range runes {
		if unicode.IsSpace(r) || r == 0x200D || hidden(runes, i) {
			b.WriteString(url.PathEscape(string(r)))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func hidden(runes []rune, i int) bool {
	at := func(k int) rune {
		if k < 0 || k >= len(runes) {
			return 0
		}
		return runes[k]
	}
	switch r := runes[i]; {
	case r == '\n', r == '\t':
		return false
	case r == '\r':
		return i+1 < len(runes) && at(i+1) != '\n'
	case r == 0xFE0F, r == 0xFE0E: // 앞 글자를 그림이나 글자 모양으로 보이게 한다
		return !pictured(at(i-1)) && !strings.ContainsRune("0123456789#*‼⁉ℹ〰〽", at(i-1))
	case r == 0x200D: // 그림 문자 둘을 하나로 잇는다
		before := at(i-1) == 0xFE0F && pictured(at(i-2)) || skinTone(at(i-1)) || unicode.Is(unicode.So, at(i-1))
		return !before || !pictured(at(i+1))
	case r == 0x200C, r >= 0xFE00 && r < 0xFE0E:
		return true
	default:
		return unicode.IsControl(r) || misleading(r)
	}
}

// pictured는 그림으로 보일 수 있는 기호다. 화살표(↔)는 수학 기호(Sm)로 분류되어 있다. 같은
// 분류의 `|`, `=`, `×` 같은 연산자는 그림으로 보이지 않으므로 뺀다.
func pictured(r rune) bool {
	return unicode.Is(unicode.So, r) || r >= 0x2190 && unicode.Is(unicode.Sm, r)
}

func skinTone(r rune) bool { return r >= 0x1F3FB && r <= 0x1F3FF }

// misleading은 글의 방향을 바꾸는 문자와 보이지 않는 문자다. 유니코드의 Default_Ignorable_Code_Point에서 이음 문자
// (U+200C, U+200D)와 모양 선택자(U+FE00~U+FE0F)를 빼고, 줄 나눔(U+2028, U+2029), 빈 점자(U+2800), 주석
// 문자(U+FFF9~U+FFFB)를 더한 것이다. 꼬리표 문자(U+E0000~)는 사람에게는 보이지 않고 출력을 읽는 프로그램에게만 전해지는
// 글을 숨길 수 있고, 한글 채움 문자는 보이지 않는 이름을 만든다.
func misleading(r rune) bool { return unicode.Is(invisible, r) }

var invisible = &unicode.RangeTable{
	R16: []unicode.Range16{
		{Lo: 0x00AD, Hi: 0x00AD, Stride: 1}, {Lo: 0x034F, Hi: 0x034F, Stride: 1}, {Lo: 0x061C, Hi: 0x061C, Stride: 1}, {Lo: 0x115F, Hi: 0x1160, Stride: 1},
		{Lo: 0x17B4, Hi: 0x17B5, Stride: 1}, {Lo: 0x180B, Hi: 0x180F, Stride: 1}, {Lo: 0x200B, Hi: 0x200B, Stride: 1}, {Lo: 0x200E, Hi: 0x200F, Stride: 1},
		{Lo: 0x2028, Hi: 0x202E, Stride: 1}, {Lo: 0x2060, Hi: 0x206F, Stride: 1}, {Lo: 0x2800, Hi: 0x2800, Stride: 1}, {Lo: 0x3164, Hi: 0x3164, Stride: 1},
		{Lo: 0xFEFF, Hi: 0xFEFF, Stride: 1}, {Lo: 0xFFA0, Hi: 0xFFA0, Stride: 1}, {Lo: 0xFFF0, Hi: 0xFFFB, Stride: 1},
	},
	R32:         []unicode.Range32{{Lo: 0x1BCA0, Hi: 0x1BCA3, Stride: 1}, {Lo: 0x1D173, Hi: 0x1D17A, Stride: 1}, {Lo: 0xE0000, Hi: 0xE0FFF, Stride: 1}},
	LatinOffset: 1,
}
