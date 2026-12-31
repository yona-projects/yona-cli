package cmd

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// blankable은 어느 명령에서나 비울 수 있는 글과, 값의 모양을 스스로 확인하는 --field와 --header다. 그 밖의
// 옵션은 [allowBlank]로 표시한 명령에서만 비울 수 있다. --token, --server, --repo는 비우면 저장된 전권
// 토큰이나 다른 서버, 현재 디렉터리의 프로젝트를 쓰게 되어 좁은 토큰을 주려던 스크립트가 뜻과 다르게
// 돌고, 태그의 --message는 비우면 다른 종류의 태그가 된다.
var blankable = map[string]bool{
	"body": true, "description": true, "overview": true, "content": true, "commit-title": true, "commit-message": true, "field": true, "header": true,
}

// commaSeparated는 값 하나에 여러 개를 쉼표로 적을 수 있는 옵션이다.
var commaSeparated = map[string]bool{"add-reviewer": true, "remove-reviewer": true}

const (
	// blankAnnotation은 비우면 생략한 것과 같은 옵션의 표시다.
	blankAnnotation = "yona_blank"
	// blankArgsAnnotation은 빈 인자에 뜻이 있는 명령의 표시다.
	blankArgsAnnotation = "yona_blank_args"
)

// allowBlank는 비우면 생략한 것과 같은 옵션에 표시를 붙인다. 목록을 거르는 조건과 서버가 정해 주는 커밋
// 메시지가 그렇다. 공백뿐인 값도 비운 것으로 본다.
func allowBlank(cmd *cobra.Command, names ...string) {
	for _, name := range names {
		if err := cmd.Flags().SetAnnotation(name, blankAnnotation, []string{"true"}); err != nil {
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
		// 셸의 자동 완성은 커서 자리를 빈 인자로 넘긴다.
		if cmd.Name() == cobra.ShellCompRequestCmd || cmd.Name() == cobra.ShellCompNoDescRequestCmd {
			return nil
		}
		for _, arg := range args {
			if strings.TrimSpace(arg) == "" && cmd.Annotations[blankArgsAnnotation] == "" {
				return fmt.Errorf("인자가 비어 있습니다 (사용법: %s)", cmd.UseLine())
			}
		}
		return rejectBlankFlags(cmd)
	}
	guardGroups(root)
}

// guardGroups는 하위 명령을 가진 명령이 모르는 이름을 받으면 오류로 끝나게 한다. Cobra는 루트에서만
// 확인하고 그 아래에서는 도움말을 보인 뒤 성공으로 끝낸다. 하위 명령이 없고 인자를 받는다고 하지 않은
// 명령은 남는 인자를 거절한다.
func guardGroups(cmd *cobra.Command) {
	if len(cmd.Commands()) == 0 {
		if cmd.Args == nil {
			cmd.Args = noArguments
		}
		return
	}
	if !cmd.Runnable() {
		// 루트의 Args는 비워 둔다. 채우면 Cobra가 비슷한 이름을 알려 주지 않는다.
		if cmd.HasParent() {
			cmd.Args = cobra.ArbitraryArgs
		}
		// 하위 명령에만 있는 옵션이 뒤따라도 옵션이 아니라 명령이 틀렸다고 알린다.
		cmd.FParseErrWhitelist.UnknownFlags = true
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

// noArguments는 인자를 받지 않는 명령의 확인이다. cobra.NoArgs는 남는 인자를 모르는 명령이라고 알린다.
func noArguments(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("%s은(는) 인자를 받지 않습니다 (입력값: %q, 사용법: %s)", cmd.CommandPath(), args[0], cmd.UseLine())
	}
	return nil
}

// rejectBlankFlags는 지정했지만 비어 있는 옵션을 거절한다. 비울 수 있다고 표시한 옵션이 공백뿐이면 빈
// 값으로 바꾼다.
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
		if blankable[f.Name] {
			return
		}
		if f.Annotations[blankAnnotation] != nil {
			if f.Value.Type() == "string" && strings.TrimSpace(f.Value.String()) == "" {
				found = f.Value.Set("")
			}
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

// oneLine은 줄바꿈과 탭, 제어 문자를 공백 하나로 바꾼다. 한 줄에 한 건씩 탭으로 나눠 출력하는 목록에서 쓴다.
func oneLine(s string) string { return strings.Join(strings.Fields(printable(s)), " ") }

// printable은 줄바꿈과 탭을 뺀 제어 문자를 지운다. 다른 사람이 쓴 제목이나 본문에 든 제어 문자가 읽는
// 사람의 단말기를 움직이거나 앞의 출력을 지우지 못하게 한다.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
}
