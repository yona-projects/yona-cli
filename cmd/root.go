// Package cmd는 yona CLI의 Cobra 명령 트리를 구성한다.
package cmd

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/yona-projects/yona-cli/internal/api"
	"github.com/yona-projects/yona-cli/internal/config"
	"github.com/yona-projects/yona-cli/internal/textsafe"
)

// Version은 "yona --version"이 출력하는 값이다. 릴리즈 빌드에서는 goreleaser 등이
// `-ldflags "-X github.com/yona-projects/yona-cli/cmd.Version=..."`로 주입할 수 있도록 변수로
// 남겨둔다(Step 11 배포 작업 범위, 이번 라운드는 하드코딩 기본값만 둔다).
var Version = "0.2.0-dev"

// cmdContext는 루트 커맨드의 전역 플래그(--server/--token)를 하위 명령들과 공유한다.
// 패키지 전역 변수 대신 클로저로 캡처된 지역 변수를 쓰는 이유는 NewRootCmd()를 호출할 때마다
// 완전히 독립된 플래그 상태를 갖게 해 테스트 간 상태 누수를 막기 위함이다.
type cmdContext struct {
	server *string
	token  *string
}

// newClient는 --server/--token 플래그, 환경변수(YONA_HOST/YONA_TOKEN), 설정 파일의 순서로
// 접속 정보를 확정해 api.Client를 만든다(internal/config.ResolveToken 참고).
func (c *cmdContext) newClient() (*api.Client, error) {
	server, token, err := config.ResolveToken(*c.server, *c.token)
	if err != nil {
		return nil, err
	}
	return api.NewClient(server, token), nil
}

// NewRootCmd는 yona CLI의 전체 명령 트리를 만든다. main.go와 테스트 코드 양쪽에서 쓴다.
func NewRootCmd() *cobra.Command {
	ctx := &cmdContext{server: new(string), token: new(string)}

	root := &cobra.Command{
		Use:          "yona",
		Short:        "yona 서버(REST API)를 감싸는 커맨드라인 도구",
		Version:      Version,
		SilenceUsage: true,
		// 오류는 main.go가 "오류:"로 한 번 출력하므로 Cobra의 "Error:" 출력은 끈다.
		SilenceErrors: true,
	}
	root.PersistentFlags().StringVar(ctx.server, "server", "", "yona 서버 URL (기본값: YONA_HOST 환경변수, 없으면 설정 파일의 현재 서버)")
	root.PersistentFlags().StringVar(ctx.token, "token", "", "이 호출에만 쓸 API 토큰 (기본값: YONA_TOKEN 환경변수, 없으면 설정 파일에 저장된 토큰) — 범위를 좁힌 토큰을 쓰고 싶을 때 지정한다")

	root.AddCommand(newAuthCmd(ctx))
	root.AddCommand(newIssueCmd(ctx))
	root.AddCommand(newPRCmd(ctx))
	root.AddCommand(newProjectCmd(ctx))
	root.AddCommand(newLabelCmd(ctx))
	root.AddCommand(newTagCmd(ctx))
	root.AddCommand(newWikiCmd(ctx))
	root.AddCommand(newSearchCmd(ctx))
	root.AddCommand(newOrgCmd(ctx))
	root.AddCommand(newTeamCmd(ctx))
	root.AddCommand(newServerCmd(ctx))
	root.AddCommand(newBrowseCmd(ctx))
	root.AddCommand(newAdminCmd(ctx))
	root.AddCommand(newAPICmd(ctx))
	root.AddCommand(newStatusCmd(ctx))
	root.AddCommand(newConfigCmd(ctx))
	root.AddCommand(newAliasCmd(ctx))

	// guard가 Cobra의 "completion" 명령도 함께 등록한다.
	guard(root)
	return root
}

// Execute는 main.go의 진입점이다.
func Execute() error {
	root := NewRootCmd()
	args, err := expandAlias(os.Args[1:], root)
	if err != nil {
		return maskTokens(err)
	}
	root.SetArgs(args)
	return run(root)
}

// leadingOption은 명령 앞에 적힌 옵션을 어느 명령이든 받는 것에서 찾는다. `gh`처럼 `-R owner/project issue list`로 적을 수 있다. joined는
// 값이 옵션에 붙어 있는지(`--repo=a/b`, `-Ra/b`)이다. 어느 명령에도 없으면 nil이다.
func leadingOption(root *cobra.Command, arg string) (found *pflag.Flag, joined bool) {
	if len(arg) < 2 { // `-`는 표준입력을 뜻하는 값이다
		return nil, false
	}
	name, _, equals := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
	var walk func(*cobra.Command)
	walk = func(cmd *cobra.Command) {
		for _, flags := range []*pflag.FlagSet{cmd.PersistentFlags(), cmd.Flags()} {
			if found == nil && strings.HasPrefix(arg, "--") {
				found, joined = flags.Lookup(name), equals
			} else if found == nil {
				found, joined = flags.ShorthandLookup(arg[1:2]), len(arg) > 2
			}
		}
		for _, child := range cmd.Commands() {
			walk(child)
		}
	}
	walk(root)
	return found, joined
}

// wrongPlace는 받을 수 없는 자리에 적은 옵션의 오류이다. 받는 명령이 있으면 그 뒤에 적으라고 알린다.
func wrongPlace(root *cobra.Command, arg string) error {
	option, _, _ := strings.Cut(arg, "=")
	if known, _ := leadingOption(root, arg); known != nil && known.Name == "version" {
		return errors.New("--version은 yona --version처럼 혼자 씁니다")
	} else if known != nil {
		if !strings.HasPrefix(option, "--") {
			option = short(option)
		}
		return fmt.Errorf("%s 옵션은 그 옵션을 받는 명령의 뒤에 적으세요", option)
	}
	if !strings.HasPrefix(option, "--") {
		option = short(option)
	}
	return fmt.Errorf("없는 옵션입니다: %s", option)
}

// short는 줄표 하나로 적은 option의 첫 글자까지이다. `-t토큰`처럼 붙여 적은 값을 보이지 않는다.
func short(option string) string {
	return string([]rune(option)[:min(2, len([]rune(option)))])
}

// expandAlias는 "yona alias set"으로 등록한 별칭을 실제 명령행으로 치환한다("yona pv 123" ->
// "yona pr view 123"). 앞에 온 옵션은 건너뛴다. 이름이 이미 등록된 내장 명령이면 손대지 않는다 — alias set 시점에도
// 내장 명령 이름과의 충돌을 막지만, 이후 새 내장 명령이 추가돼 이름이 겹치게 될 가능성까지
// 방어하기 위해 여기서도 다시 확인한다.
func expandAlias(args []string, root *cobra.Command) ([]string, error) {
	if len(args) > 1 && (args[0] == cobra.ShellCompRequestCmd || args[0] == cobra.ShellCompNoDescRequestCmd) {
		// 마지막은 적고 있는 낱말이라 손대지 않는다. 읽을 수 없으면 Cobra에 맡긴다
		typed := len(args) - 1
		if words, err := replaceAlias(args[1:typed], root); err == nil {
			if words, err = arrange(words, root, true); err == nil {
				return slices.Concat(args[:1], words, args[typed:]), nil
			}
		}
		return args, nil
	}
	args, err := replaceAlias(args, root)
	if err != nil {
		return nil, err
	}
	if args, err = arrange(args, root, false); err != nil {
		return nil, err
	}
	return args, checkValues(args, root)
}

// optionWord는 옵션을 적은 것으로만 볼 수 있는 낱말이다. `-- 줄`이나 `-f는`처럼 글일 수 있는 것은 아니다.
var optionWord = regexp.MustCompile(`^(--[a-z][a-z-]*(=.*)?|-[A-Za-z])$`)

// checkValues는 값을 받는 옵션 뒤에 값 대신 다른 옵션이 왔으면 값이 없다고 알린다. pflag는 뒤의 `--token=...`을 `--body`의 값으로 읽어 토큰을 댓글로
// 올린다. 그런 글을 정말 보내려면 `--body=--token`처럼 붙여 적는다. `--json`은 쓸 수 있는 이름과 함께 따로 알린다.
func checkValues(args []string, root *cobra.Command) error {
	for at := 0; at < len(args) && args[at] != "--"; at++ {
		if !strings.HasPrefix(args[at], "-") {
			continue
		}
		option, joined := leadingOption(root, args[at])
		if option == nil || joined || option.NoOptDefVal != "" {
			continue
		}
		if at++; at == len(args) || option.Name == "json" || !optionWord.MatchString(args[at]) {
			continue
		}
		if next, _ := leadingOption(root, args[at]); next != nil {
			return fmt.Errorf("옵션에 값이 없습니다: --%s. 옵션처럼 생긴 글을 값으로 주려면 --%s=<글>처럼 붙여 적으세요", option.Name, option.Name)
		}
	}
	return nil
}

// arrange는 명령의 이름보다 앞에 적은 옵션을 이름 뒤로 옮긴다. gh처럼 `-R owner/project issue list`나 `issue -R owner/project list`로
// 적을 수 있다. Cobra는 묶음의 첫 옵션에서 읽기를 그만두어, 그대로 두면 뒤의 이름이 틀렸는지도 모른다. 이름이 틀렸거나 빠졌거나, 그 자리에 쓸 수
// 없는 옵션이면 오류이다. 앞에 옵션이 없으면 그대로 돌려준다. completing은 셸이 자동 완성을 물었거나 별칭을 등록하는 것이라 이름이 빠져도 된다.
func arrange(args []string, root *cobra.Command, completing bool) ([]string, error) {
	cmd, names, options, first := root, []string{}, []string{}, ""
	for at := 0; at < len(args); at++ {
		arg := args[at]
		if arg == "--" {
			return args, nil
		}
		if len(arg) > 1 && strings.HasPrefix(arg, "-") {
			known, joined := leadingOption(root, arg)
			global := known != nil && root.PersistentFlags().Lookup(known.Name) != nil
			switch {
			case known != nil && known.Name == "version":
				return args, nil
			case known != nil && known.Name == "help":
				return slices.Concat(names, args[at:]), nil // 도움말은 이름만 본다
			case known == nil || known.NoOptDefVal != "" && !global:
				return nil, wrongPlace(root, arg)
			}
			if !global && first == "" {
				first, _, _ = strings.Cut(arg, "=")
			}
			options = append(options, arg)
			if !joined && known.NoOptDefVal == "" {
				if at++; at == len(args) {
					if completing {
						return args, nil
					}
					return nil, fmt.Errorf("옵션에 값이 없습니다: %s", arg)
				}
				options = append(options, args[at])
			}
			continue
		}
		if cmd == root && arg == "completion" {
			return args[at:], nil // 셸의 스크립트를 내는 명령은 앞의 옵션을 쓰지 않는다
		}
		next, rest := descend(cmd, []string{arg})
		switch {
		case len(rest) > 0 && first == "":
			return args, nil
		case len(rest) > 0 && arg == "help":
			return slices.Concat(names, args[at:]), nil
		case len(rest) > 0:
			return nil, unknownCommand(cmd, arg)
		}
		names = append(names, arg)
		if cmd = next; !cmd.HasSubCommands() {
			return slices.Concat(names, options, args[at+1:]), nil
		}
	}
	if completing {
		return names, nil
	}
	if first != "" {
		return nil, fmt.Errorf("%s 뒤에 하위 명령을 적으세요(적은 옵션: %s). %s --help로 쓸 수 있는 명령을 볼 수 있습니다", cmd.CommandPath(), first, cmd.CommandPath())
	}
	return args, nil
}

// replaceAlias는 별칭 하나를 푼다([expandAlias]).
func replaceAlias(args []string, root *cobra.Command) ([]string, error) {
	at := 0
	helping := false
	for at < len(args) && (args[at] == "help" || strings.HasPrefix(args[at], "-")) {
		if args[at] == "help" || args[at] == "--help" || args[at] == "-h" {
			helping = true
			at++
			continue
		}
		if args[at] == "--" || args[at] == "-" || args[at] == "-v" || strings.HasPrefix(args[at], "--version") || strings.HasPrefix(args[at], "--help=") {
			return args, nil
		}
		// 값을 받지 않는 옵션이면 여기서 알린다. Cobra는 뒤의 명령을 그 옵션의 값으로 알아, 그다음 이름이 없는 명령이라고 한다
		known, joined := leadingOption(root, args[at])
		if known == nil || known.NoOptDefVal != "" && root.PersistentFlags().Lookup(known.Name) == nil {
			return nil, wrongPlace(root, args[at])
		}
		at++
		if !joined && known.NoOptDefVal == "" {
			at++ // 값
		}
	}
	if at >= len(args) || isBuiltinCommand(root, args[at]) {
		return args, nil
	}
	cfg, err := config.Load()
	if err != nil {
		return nil, err // 별칭을 읽지 못한 것을 없는 명령이라고 알리지 않는다
	}
	expansion, ok := cfg.Aliases[args[at]]
	if !ok {
		return args, nil
	}
	words, err := textsafe.SplitWords(expansion)
	if err != nil {
		return nil, fmt.Errorf("별칭 %s(%s)을 읽을 수 없습니다: %w. yona alias set으로 다시 등록하세요", args[at], expansion, err)
	}
	typed := args[at+1:]
	if end := slices.Index(typed, "--"); end >= 0 {
		typed = typed[:end]
	}
	helping = helping || slices.Contains(typed, "--help") || slices.Contains(typed, "-h")
	if helping { // 도움말은 명령의 이름만 본다. 별칭의 끝 옵션이 뒤의 --help를 값으로 읽지도 않게 한다
		if arranged, err := arrange(words, root, true); err == nil {
			words = arranged // `issue -R a/b list`의 옵션을 이름 뒤로 옮긴 뒤 자른다
		}
		if i := slices.IndexFunc(words, func(w string) bool { return strings.HasPrefix(w, "-") }); i >= 0 {
			words = words[:i]
		}
		_, rest := descend(root, words) // 별칭에 든 인자는 뺀다
		words = words[:len(words)-len(rest)]
	}
	if helping {
		return slices.Concat(args[:at], words, args[at+1:]), nil
	}
	// `--json`은 되풀이하면 이어지므로, 사용자가 적었으면 별칭에 든 것을 뺀다
	isJSON := func(word string) bool { return word == "--json" || strings.HasPrefix(word, "--json=") }
	if slices.ContainsFunc(slices.Concat(args[:at], typed), isJSON) {
		for i := slices.IndexFunc(words, isJSON); i >= 0; i = slices.IndexFunc(words, isJSON) {
			words = slices.Delete(words, i, min(len(words), i+map[bool]int{true: 2, false: 1}[words[i] == "--json"]))
		}
	}
	// 별칭에 든 옵션보다 사용자가 적은 옵션이 뒤에 와야 이긴다. 별칭이 정한 다른 프로젝트나 서버를 고치지 않게 한다
	end := slices.Index(words, "--")
	if end < 0 {
		if end = len(words); end > 0 && strings.HasPrefix(words[end-1], "-") {
			if last, joined := leadingOption(root, words[end-1]); last != nil && !joined && last.NoOptDefVal == "" {
				end-- // 별칭의 끝이 값을 기다리는 옵션이면 뒤에 적은 것이 그 값이다
			}
		}
	}
	return slices.Concat(words[:end], args[:at], words[end:], args[at+1:]), nil
}
