package cmd

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSwitch_TextIsExplained(t *testing.T) {
	isolateConfigDir(t)
	for want, args := range map[string][]string{
		"글은 --body": {"pr", "review", "3", "-R", "a/b", "--comment", "LGTM"},
		"--remove-assignee은(는) 켜고 끄는 옵션": {"issue", "edit", "3", "-R", "a/b", "--remove-assignee", "kim"},
	} {
		_, err := runCLI(t, "", args...)
		assert.ErrorContains(t, err, want, args)
	}
}
