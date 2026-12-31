package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWikiDiff_SaysWhenEmpty(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"diff":""}`)
	for _, args := range [][]string{{"wiki", "diff", "abc", "Home"}, {"wiki", "compare", "a", "b", "Home"}} {
		out, errOut, err := runCLISplit(t, append(args, "-R", "a/b", "--server", url, "--token", "t")...)
		require.NoError(t, err)
		assert.Empty(t, out)
		assert.Contains(t, errOut, "변경된 내용이 없습니다")
	}
}

func TestConfigHelp_ListsKeys(t *testing.T) {
	for _, args := range [][]string{{"config", "--help"}, {"config", "set", "--help"}} {
		out, err := runCLI(t, "", args...)
		require.NoError(t, err)
		assert.Contains(t, out, "browser")
		assert.Contains(t, out, "비우면")
	}
	readme, err := os.ReadFile("../README.md")
	require.NoError(t, err)
	assert.Contains(t, string(readme), `yona config set browser ""`)
}

func TestAliasSet_AcceptsGroupWithOption(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"items":[{"number":7}]}`)
	_, err := runCLI(t, "", "alias", "set", "wi", "issue -R a/b")
	require.NoError(t, err)
	out, err := runCLI(t, "", "wi", "list", "--json", "number", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.JSONEq(t, `[{"number":7}]`, out)
}

// 판을 `v` 없이 적어도 릴리스의 태그로 받는다.
func TestInstallScript_VersionWithoutPrefix(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("설치 스크립트는 Linux와 macOS용이다")
	}
	dir := t.TempDir()
	asked := filepath.Join(dir, "asked")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "curl"), []byte("#!/bin/sh\necho \"$@\" >> "+asked+"\nexit 22\n"), 0o755))
	for _, version := range []string{"0.1.1", "v0.1.1"} {
		_ = os.Remove(asked)
		cmd := exec.Command("sh", "../install.sh")
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "YONA_VERSION="+version, "YONA_INSTALL_DIR="+dir)
		assert.Error(t, cmd.Run())
		data, err := os.ReadFile(asked)
		require.NoError(t, err)
		assert.Contains(t, string(data), "/releases/download/v0.1.1/yona_0.1.1_")
	}
}
