package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yona-projects/yona-cli/internal/config"
)

// 웹에 보이는 복제 주소는 `https://아이디@서버/...`이다. 앞을 베껴 주소로 주어도 같은 서버이다.
func TestServerAddress_DropsUser(t *testing.T) {
	isolateConfigDir(t)
	for _, given := range []string{"https://jiho@yona.example.com", "https://jiho:pw@yona.example.com/"} {
		server, err := config.ResolveServer(given)
		require.NoError(t, err)
		assert.Equal(t, "https://yona.example.com", server)
	}
}
