package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yona-projects/yona-cli/internal/config"
)

// 명령 앞에 모르는 옵션이 있으면 명령이 아니라 옵션이 틀렸다고 알린다.
func TestUnknownOption_BeforeCommand(t *testing.T) {
	isolateConfigDir(t)
	for option, args := range map[string][]string{"--debug": {"--debug", "issue", "list"}, "--web": {"--web", "issue", "list"}, "-x": {"-x", "issue", "list"}, "--yes": {"--yes", "team", "delete", "acme/ux"}} {
		_, err := runCLI(t, "", args...)
		assert.EqualError(t, inKorean(err), "없는 옵션입니다: "+option)
	}
	_, err := runCLI(t, "", "--server", "http://h", "isue", "list")
	assert.ErrorContains(t, inKorean(err), `"isue"은(는) yona에 없는 명령입니다`)
}

func TestAPI_RejectsEmptyNames(t *testing.T) {
	isolateConfigDir(t)
	for _, args := range [][]string{{"-f", "=v"}, {"-f", " =v"}, {"-H", ": v"}} {
		_, err := runCLI(t, "", append([]string{"api", "/x", "--server", "http://127.0.0.1:1", "--token", "t"}, args...)...)
		assert.ErrorContains(t, err, "형식이어야 합니다", args)
	}
}

func TestSavedServer_ExplainsAddress(t *testing.T) {
	isolateConfigDir(t)
	cfg, err := config.Load()
	require.NoError(t, err)
	cfg.SetHost("https://yona.example.com", "saved")
	require.NoError(t, config.Save(cfg))
	for _, args := range [][]string{{"server", "use", "yona.example.com"}, {"auth", "setup-git", "--server", "yona.example.com"}, {"auth", "status", "--server", "yona.example.com"}} {
		_, err := runCLI(t, "", args...)
		assert.ErrorContains(t, err, "http나 https로 시작", args)
	}
	for _, args := range [][]string{{"server", "use", "https://other.example.com"}, {"auth", "setup-git", "--server", "https://other.example.com"}} {
		_, err := runCLI(t, "", args...)
		assert.ErrorContains(t, err, "https://yona.example.com", args)
	}
}
