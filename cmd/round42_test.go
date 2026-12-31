package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestJSON_KeepsAngleBracketsReadable(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"result":{"number":3,"body":"a && b <br>"}}`)
	out, err := runCLI(t, "", "issue", "view", "3", "-R", "a/b", "--json", "body", "--server", url, "--token", "t")
	require.NoError(t, err)
	assert.Equal(t, "{\n  \"body\": \"a && b <br>\"\n}\n", out)
}

func TestIssueStatus_FilterKeepsHeading(t *testing.T) {
	isolateConfigDir(t)
	url, _ := answering(t, `{"issues":[],"items":[],"result":[]}`)
	for filter, heading := range map[string]string{"assigned": "담당 중인 이슈", "all": "전체 이슈(댓글단 이슈와 공유받은 이슈 제외)"} {
		out, err := runCLI(t, "", "issue", "status", "--filter", filter, "--server", url, "--token", "t")
		require.NoError(t, err)
		assert.Contains(t, out, heading, filter)
	}
}

func TestTeamProjectAdd_NamesMissingPermission(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "team", "project", "add", "acme/ux", "web", "--server", "http://h", "--token", "t")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "필수 옵션이 없습니다: --permission")
}
