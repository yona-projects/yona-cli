package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 모양이 없는 옛 토큰도 환경 변수의 줄바꿈이나 --token으로 준 것과 상관없이 가린다.
func TestErrors_MaskOldTokenFromEnvironmentAndOption(t *testing.T) {
	isolateConfigDir(t)
	t.Setenv("YONA_TOKEN", "legacytok123\n")
	for _, args := range [][]string{{"issue", "legacytok123"}, {"--token", "legacytok999", "issue", "legacytok999"}, {"issue", "view", "legacytok999", "-R", "a/b", "--token= legacytok999 "}} {
		_, err := runCLI(t, "", args...)
		require.Error(t, err, args)
		assert.NotContains(t, err.Error(), "legacytok", args)
	}
}

func TestErrors_ParticlesFitAnyName(t *testing.T) {
	isolateConfigDir(t)
	for want, args := range map[string][]string{
		"--limit은(는) 1 이상": {"issue", "list", "-R", "a/b", "--limit", "0"}, "--limit은(는) 100 이하": {"issue", "list", "-R", "a/b", "-L101"},
		`"issue"은(는) 이미`: {"alias", "set", "issue", "pr list"},
	} {
		_, err := runCLI(t, "", args...)
		assert.ErrorContains(t, err, want, args)
	}
}
