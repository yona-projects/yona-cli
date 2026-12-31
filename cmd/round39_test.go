package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWeb_AlwaysShowsAddress(t *testing.T) {
	isolateConfigDir(t)
	t.Setenv("BROWSER", "false") // 시작은 하지만 열지 못한다
	for want, args := range map[string][]string{
		"http://h/a/b/issues": {"issue", "list", "-R", "a/b"}, "http://h/a/b/issue/3": {"issue", "view", "3", "-R", "a/b"},
		"http://h/a/b/pullRequests": {"pr", "list", "-R", "a/b"}, "http://h/a/b/pullRequest/3": {"pr", "view", "3", "-R", "a/b"}, "http://h/a/b": {"project", "view", "a/b"},
	} {
		out, err := runCLI(t, "", append(args, "--web", "--server", "http://h")...)
		require.NoError(t, err)
		assert.Contains(t, out, want+"\n", args)
	}
}

func TestJSON_KeepsNullEverywhere(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"files":[{"path":"a","oldPath":null,"patch":null}],"items":[{"number":1,"dueDate":null}],"labels":[{"id":1,"labelName":"x","category":null}]}`)
	for want, args := range map[string][]string{
		`[{"oldPath":null,"patch":null}]`: {"pr", "diff", "1", "-R", "a/b", "--json", "oldPath,patch"}, `[{"dueDate":null}]`: {"issue", "list", "-R", "a/b", "--json", "dueDate"}, `[{"category":null}]`: {"label", "list", "-R", "a/b", "--json", "category"},
	} {
		out, err := runCLI(t, "", append(args, "--server", url, "--token", "t")...)
		require.NoError(t, err)
		assert.JSONEq(t, want, out, args)
	}
}

// 폴더에 새 파일을 만들 수 없어도 있는 파일을 쓸 수 있으면 저장한다.
func TestBackupExport_WritesFileInReadOnlyFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root는 권한과 상관없이 쓴다")
	}
	isolateConfigDir(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "b.json")
	require.NoError(t, os.WriteFile(file, []byte("old"), 0o600))
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	url, _ := answering(t, `{"a":1}`)
	_, err := runCLI(t, "", "admin", "backup", "export", "-o", file, "--server", url, "--token", "t")
	require.NoError(t, err)
	data, err := os.ReadFile(file)
	require.NoError(t, err)
	assert.JSONEq(t, `{"a":1}`, string(data))
}

func TestReadme_ExplainsLimit(t *testing.T) {
	data, err := os.ReadFile("../README.md")
	require.NoError(t, err)
	assert.Contains(t, string(data), "`issue list`와 `pr list`는 한 쪽의 개수(1에서 100)")
}
