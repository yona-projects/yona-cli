package cmd

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// blankable은 빈 값에 뜻이 있는 옵션이다. 글은 비울 수 있고, 커밋 메시지는 비우면 서버가 정한다. --field와
// --header는 값의 모양을 스스로 확인한다. --token, --server, --repo는 넣지 않는다. 비우면 저장된 전권
// 토큰이나 다른 서버, 현재 디렉터리의 프로젝트를 쓰게 되어 좁은 토큰을 주려던 스크립트가 뜻과 다르게 돈다.
var blankable = map[string]bool{
	"body": true, "description": true, "overview": true, "content": true, "message": true, "commit-title": true, "commit-message": true, "field": true, "header": true,
}

// commaSeparated는 값 하나에 여러 개를 쉼표로 적을 수 있는 옵션이다.
var commaSeparated = map[string]bool{"add-reviewer": true, "remove-reviewer": true}

// filterAnnotation은 비우면 거르지 않는다는 뜻인 옵션의 표시다.
const filterAnnotation = "yona_filter"

// markFilters는 목록을 거르는 옵션에 표시를 붙인다. 빈 값을 거절하지 않는다.
func markFilters(cmd *cobra.Command, names ...string) {
	for _, name := range names {
		if err := cmd.Flags().SetAnnotation(name, filterAnnotation, []string{"true"}); err != nil {
			panic(err)
		}
	}
}

// guard는 명령 전체에 같은 확인을 붙인다. 셸 변수가 비었거나 이름을 잘못 적은 스크립트가 아무것도 하지
// 않고 성공으로 끝나거나, 서버를 바꾼 뒤에 실패하지 않게 한다.
func guard(root *cobra.Command) {
	// Cobra는 completion을 실행할 때 붙이므로 미리 붙여 함께 확인한다.
	root.InitDefaultCompletionCmd()
	root.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		for _, arg := range args {
			if strings.TrimSpace(arg) == "" {
				return fmt.Errorf("인자가 비어 있습니다 (사용법: %s)", cmd.UseLine())
			}
		}
		return rejectBlankFlags(cmd)
	}
	for _, child := range root.Commands() {
		guardGroups(child)
	}
}

// guardGroups는 하위 명령을 가진 명령이 모르는 이름을 받으면 오류로 끝나게 한다. Cobra는 루트에서만
// 확인하고 그 아래에서는 도움말을 보인 뒤 성공으로 끝낸다. 하위 명령이 없고 인자를 받는다고 하지 않은
// 명령은 남는 인자를 거절한다.
func guardGroups(cmd *cobra.Command) {
	if len(cmd.Commands()) == 0 {
		if cmd.Args == nil {
			cmd.Args = cobra.NoArgs
		}
		return
	}
	if !cmd.Runnable() {
		cmd.Args = cobra.ArbitraryArgs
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

// rejectBlankFlags는 지정했지만 비어 있는 옵션을 거절한다.
func rejectBlankFlags(cmd *cobra.Command) error {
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
		if blankable[f.Name] || f.Annotations[filterAnnotation] != nil {
			return
		}
		values := []string{f.Value.String()}
		if list, ok := f.Value.(pflag.SliceValue); ok {
			values = list.GetSlice()
		} else if f.Value.Type() != "string" {
			return
		}
		for _, value := range values {
			if strings.TrimSpace(value) == "" || (commaSeparated[f.Name] && len(splitList([]string{value})) == 0) {
				found = fmt.Errorf("--%s 값이 비어 있습니다", f.Name)
			}
		}
	})
	return found
}

var errNoJSONFields = errors.New(`--json 플래그는 콤마로 구분한 필드 목록이 필요합니다 (예: --json number,title,state)`)

// oneLine은 줄바꿈과 탭을 공백 하나로 바꾼다. 한 줄에 한 건씩 탭으로 나눠 출력하는 목록에서 쓴다.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
