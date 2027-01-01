package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 오류는 CI의 기록에 남으므로, 옵션을 틀리게 적어도 토큰을 되풀이해 보이지 않는다.
func TestErrors_DoNotEchoToken(t *testing.T) {
	isolateConfigDir(t)
	for _, c := range []struct {
		want string
		args []string
	}{
		{"쓸 수 있는 이름:", []string{"issue", "list", "-R", "a/b", "--json", "--token=SECRET"}},
		{"쓸 수 있는 이름:", []string{"issue", "view", "--json", "--token=SECRET", "3", "-R", "a/b"}},
		{"쓸 수 있는 이름:", []string{"team", "list", "--json", "--token=SECRET", "acme"}},
		{"--with-token", []string{"auth", "login", "--server", "http://h", "--with-token", "SECRET"}},
		{"--with-token", []string{"auth", "login", "--server", "http://h", "--with-token=SECRET"}},
		{"Key: Value", []string{"api", "/x", "-H", "Authorization token SECRET", "--server", "http://h", "--token", "t"}},
		{"Key: Value", []string{"api", "/x", "-H", "Yona-Token=SECRET", "--server", "http://h", "--token", "t"}},
		{"key=value", []string{"api", "/x", "-f", "SECRET", "--server", "http://h", "--token", "t"}},
	} {
		_, err := runCLI(t, "", c.args...)
		require.Error(t, err, c.args)
		assert.Contains(t, err.Error(), c.want, c.args)
		assert.NotContains(t, err.Error(), "SECRET", c.args)
	}
}
