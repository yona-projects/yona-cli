package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 입력 오류는 적은 값을 되풀이하지 않는다. 자리를 틀린 토큰이 CI의 기록에 남지 않게, 가리지 않고 처음부터 보이지 않는다.
func TestInputErrors_DoNotRepeatInput(t *testing.T) {
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		text, err := os.ReadFile(file)
		require.NoError(t, err)
		assert.NotContains(t, string(text), "입력값: %q", file)
		assert.NotContains(t, string(text), "입력값: $", file)
	}
}
