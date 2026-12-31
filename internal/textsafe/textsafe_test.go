package textsafe

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTextsafe(t *testing.T) {
	for _, c := range []struct{ name, in, printable, line, visible string }{
		{"평범한 글", "가\n나\t다", "가\n나\t다", "가 나 다", "가\n나\t다"},
		{"제어 문자", "a\x1b[2Kb\rc\u009b", "a[2Kbc", "a [2Kb c", "a<U+001B>[2Kb<U+000D>c<U+009B>"},
		{"CRLF", "a\r\nb", "a\nb", "a b", "a\r\nb"},
		{"방향과 폭 없는 문자", "x\u202ey\u2066z\u200b\u00ad\u180e", "xyz", "xyz", "x<U+202E>y<U+2066>z<U+200B><U+00AD><U+180E>"},
		{"꼬리표 문자", "x\U000e0041\U000e007f", "x", "x", "x<U+E0041><U+E007F>"},
		{"마지막 줄의 CR", "a\r\nb\r", "a\nb", "a b", "a\r\nb\r"},
		{"빈 글자와 줄 나눔", "a\u3164b\u115f\u2028c", "abc", "ab c", "a<U+3164>b<U+115F><U+2028>c"},
		{"낱말 속의 이음과 모양 문자", "a\u200db\ufe0fc\U000e0100", "a\u200db\ufe0fc", "a\u200db\ufe0fc", "a<U+200D>b<U+FE0F>c<U+E0100>"},
		{"그림 문자의 모양", "✔\ufe0f❤\ufe0f\u200d🔥", "✔\ufe0f❤\ufe0f\u200d🔥", "✔\ufe0f❤\ufe0f\u200d🔥", "✔\ufe0f❤\ufe0f\u200d🔥"},
		{"그림 문자", "👨\u200d👩", "👨\u200d👩", "👨\u200d👩", "👨\u200d👩"},
	} {
		assert.Equal(t, []string{c.printable, c.line, c.visible}, []string{Printable(c.in), OneLine(c.in), Visible(c.in)}, c.name)
	}
}
