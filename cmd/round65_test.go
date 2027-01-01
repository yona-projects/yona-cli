package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yona-projects/yona-cli/internal/config"
)

// 어디에 잘못 적었든 토큰은 오류에 나오지 않는다.
func TestErrors_MaskTokenAnywhere(t *testing.T) {
	isolateConfigDir(t)
	cfg, err := config.Load()
	require.NoError(t, err)
	cfg.SetHost("http://h", "savedSECRET", "")
	require.NoError(t, config.Save(cfg))
	for _, args := range [][]string{
		{"issue", "list", "-R", "a/b", "-token=SECRET"}, {"issue", "list", "-R", "a/b", "-tSECRET"}, {"issue", "list", "-R", "a/b", "---token=SECRET"}, {"-tSECRET", "issue", "list"},
		{"auth", "login", "--server", "http://h", "SECRET"}, {"auth", "login", "—token=SECRET"}, {"issue", "list", "SECRET"},
		{"yona_pat_SECRET"}, {"issue", "yona_pat_SECRET"}, {"issue", "view", "yona_pat_SECRET", "-R", "a/b"}, {"issue", "view", "savedSECRET", "-R", "a/b"},
	} {
		_, err := runCLI(t, "", args...)
		require.Error(t, err, args)
		assert.NotContains(t, err.Error(), "SECRET", args)
	}
}

func TestMissingValue_SaysHowToSendOptionText(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "issue", "comment", "5", "-R", "a/b", "--body", "--force")
	assert.ErrorContains(t, err, "--body=")
}
