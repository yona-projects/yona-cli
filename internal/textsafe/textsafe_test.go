package textsafe

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTextsafe(t *testing.T) {
	for _, c := range []struct{ name, in, printable, line, visible string }{
		{"평범한 글", "가\n나\t다", "가\n나\t다", "가 나 다", "가\n나\t다"},
		{"제어 문자", "a\x1b[2Kb\rc\u009b", "a[2Kb\nc", "a [2Kb c", "a<U+001B>[2Kb<U+000D>c<U+009B>"},
		{"CRLF", "a\r\nb", "a\nb", "a b", "a\r\nb"},
		{"방향과 폭 없는 문자", "x\u202ey\u2066z\u200b\u00ad\u180e", "xyz", "xyz", "x<U+202E>y<U+2066>z<U+200B><U+00AD><U+180E>"},
		{"꼬리표 문자", "x\U000e0041\U000e007f", "x", "x", "x<U+E0041><U+E007F>"},
		{"마지막 줄의 CR", "a\r\nb\r", "a\nb\n", "a b", "a\r\nb\r"},
		{"빈 글자와 줄 나눔", "a\u3164b\u115f\u2028c", "ab\nc", "ab c", "a<U+3164>b<U+115F><U+2028>c"},
		{"낱말 속의 이음과 모양 문자", "a\u200db\ufe0fc\U000e0100", "a\u200db\ufe0fc", "a\u200db\ufe0fc", "a<U+200D>b<U+FE0F>c<U+E0100>"},
		{"그림 문자의 모양", "✔\ufe0f❤\ufe0f\u200d🔥", "✔\ufe0f❤\ufe0f\u200d🔥", "✔\ufe0f❤\ufe0f\u200d🔥", "✔\ufe0f❤\ufe0f\u200d🔥"},
		{"숫자와 기호 뒤", "x1\u200d`\u200d^\u200c2\ufe0f\ufe0f", "x1\u200d`\u200d^\u200c2\ufe0f\ufe0f", "x1\u200d`\u200d^\u200c2\ufe0f\ufe0f", "x1<U+200D>`<U+200D>^<U+200C>2\ufe0f<U+FE0F>"},
		{"이어 붙인 선택자", "1\ufe00\ufe01✔\ufe00", "1\ufe00\ufe01✔\ufe00", "1\ufe00\ufe01✔\ufe00", "1<U+FE00><U+FE01>✔<U+FE00>"},
		{"그림 뒤에 글자가 오는 이음", "👨\u200da", "👨\u200da", "👨\u200da", "👨<U+200D>a"},
		{"피부색과 숫자 키", "👍🏽\u200d🔥 1\ufe0f\u20e3 ↔\ufe0f", "👍🏽\u200d🔥 1\ufe0f\u20e3 ↔\ufe0f", "👍🏽\u200d🔥 1\ufe0f\u20e3 ↔\ufe0f", "👍🏽\u200d🔥 1\ufe0f\u20e3 ↔\ufe0f"},
		{"연산자 뒤", "a|\ufe0fb=\ufe0e×\ufe0f", "a|\ufe0fb=\ufe0e×\ufe0f", "a|\ufe0fb=\ufe0e×\ufe0f", "a|<U+FE0F>b=<U+FE0E>×<U+FE0F>"},
		{"화살표를 잇는 그림과 글자 모양", "🙂\u200d↔\ufe0f ↩\ufe0e a\ufe0e", "🙂\u200d↔\ufe0f ↩\ufe0e a\ufe0e", "🙂\u200d↔\ufe0f ↩\ufe0e a\ufe0e", "🙂\u200d↔\ufe0f ↩\ufe0e a<U+FE0E>"},
		{"그 밖의 보이지 않는 문자", "a\u034fb\u17b4\u180b\u180f\u2800\ufff9\U0001d173\U000e0080", "ab ", "ab", "a<U+034F>b<U+17B4><U+180B><U+180F><U+2800><U+FFF9><U+1D173><U+E0080>"},
		{"낱말을 가르는 문자", "a\u2028b\u2029c\rd\u2800e", "a\nb\nc\nd e", "a b c d e", "a<U+2028>b<U+2029>c<U+000D>d<U+2800>e"},
		{"그 밖의 줄 나눔", "a\vb\fc\u0085d", "a\nb\nc\nd", "a b c d", "a<U+000B>b<U+000C>c<U+0085>d"},
		{"노래 기호", "〽\ufe0f", "〽\ufe0f", "〽\ufe0f", "〽\ufe0f"},
		{"그림 문자", "👨\u200d👩", "👨\u200d👩", "👨\u200d👩", "👨\u200d👩"},
	} {
		assert.Equal(t, []string{c.printable, c.line, c.visible}, []string{Printable(c.in), OneLine(c.in), Visible(c.in)}, c.name)
	}
}
