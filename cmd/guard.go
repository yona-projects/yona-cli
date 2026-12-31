package cmd

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// blankable은 빈 값에 뜻이 있는 옵션이다. 글은 비울 수 있고, 접속 정보와 저장소는 비우면 설정이나 현재
// 디렉터리에서 찾으며, 커밋 메시지는 비우면 서버가 정한다. --field와 --header는 값의 모양을 스스로 확인한다.
var blankable = map[string]bool{
	"server": true, "token": true, "repo": true, "body": true, "description": true, "overview": true, "content": true,
	"message": true, "commit-title": true, "commit-message": true, "secret": true, "field": true, "header": true,
}

// guard는 명령 전체에 같은 확인을 붙인다. 셸 변수가 비었거나 이름을 잘못 적은 스크립트가 아무것도 하지
// 않고 성공으로 끝나거나, 서버를 바꾼 뒤에 실패하지 않게 한다.
func guard(root *cobra.Command) {
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error { return rejectBlankFlags(cmd) }
	for _, child := range root.Commands() {
		guardGroups(child)
	}
}

// guardGroups는 하위 명령을 가진 명령이 모르는 이름을 받으면 오류로 끝나게 한다. Cobra는 루트에서만
// 확인하고 그 아래에서는 도움말을 보인 뒤 성공으로 끝낸다.
func guardGroups(cmd *cobra.Command) {
	if len(cmd.Commands()) == 0 {
		return
	}
	if !cmd.Runnable() {
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return fmt.Errorf("%q은(는) %s에 없는 명령입니다. %s --help로 쓸 수 있는 명령을 볼 수 있습니다", args[0], cmd.CommandPath(), cmd.CommandPath())
			}
			return cmd.Help()
		}
	}
	for _, child := range cmd.Commands() {
		guardGroups(child)
	}
}

// rejectBlankFlags는 지정했지만 비어 있는 옵션을 거절한다. 목록과 검색의 거르는 조건은 비우면 거르지
// 않는다는 뜻이므로 --json만 본다.
func rejectBlankFlags(cmd *cobra.Command) error {
	filtering := cmd.Name() == "list" || (cmd.HasParent() && cmd.Parent().Name() == "search")
	var found error
	cmd.Flags().Visit(func(f *pflag.Flag) {
		if found != nil {
			return
		}
		if f.Name == "json" {
			if f.Value.Type() == "string" && len(splitFields(f.Value.String())) == 0 {
				found = errNoJSONFields
			}
			return
		}
		if blankable[f.Name] || filtering {
			return
		}
		values := []string{f.Value.String()}
		if list, ok := f.Value.(pflag.SliceValue); ok {
			values = list.GetSlice()
		} else if f.Value.Type() != "string" {
			return
		}
		for _, value := range values {
			if len(splitList([]string{value})) == 0 {
				found = fmt.Errorf("--%s 값이 비어 있습니다", f.Name)
			}
		}
	})
	return found
}

var errNoJSONFields = errors.New(`--json 플래그는 콤마로 구분한 필드 목록이 필요합니다 (예: --json number,title,state)`)

// oneLine은 줄바꿈과 탭을 공백 하나로 바꾼다. 한 줄에 한 건씩 탭으로 나눠 출력하는 목록에서 쓴다.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
