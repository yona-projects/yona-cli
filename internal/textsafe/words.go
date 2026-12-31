package textsafe

import (
	"fmt"
	"strings"
	"unicode"
)

// SplitWords는 설정에 적은 명령을 셸처럼 낱말로 나눈다. 공백이 든 값은 따옴표로 감싸거나 공백 앞에 역슬래시를 적는다. Windows의 경로를 적을 수
// 있도록 공백, 따옴표, 역슬래시 앞이 아닌 역슬래시는 그대로 둔다.
func SplitWords(text string) ([]string, error) {
	var words []string
	var word strings.Builder
	var quote rune
	started := false
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == '\\' && quote != '\'' && i+1 < len(runes) && strings.ContainsRune(" \"'\\", runes[i+1]):
			i++
			word.WriteRune(runes[i])
			started = true
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '"' || r == '\''):
			quote, started = r, true
		case quote == 0 && unicode.IsSpace(r):
			if started {
				words = append(words, word.String())
				word.Reset()
				started = false
			}
		default:
			word.WriteRune(r)
			started = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("따옴표(%c)가 닫히지 않았습니다", quote)
	}
	if started {
		words = append(words, word.String())
	}
	return words, nil
}
