package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 오류 문구는 main.go가 한 번만 출력한다. 명령 트리는 오류를 돌려주기만 하고 스스로 출력하지 않는다.
func TestRoot_ReturnsErrorsWithoutPrinting(t *testing.T) {
	for name, args := range map[string][]string{
		"실행 오류":   {"org", "list"},
		"없는 명령":   {"nope"},
		"없는 플래그":  {"org", "list", "--nope"},
		"인자 수 오류": {"org", "view"},
	} {
		t.Run(name, func(t *testing.T) {
			isolateConfigDir(t)

			out, err := runCLI(t, "", args...)

			require.Error(t, err)
			assert.Empty(t, out)
		})
	}
}
