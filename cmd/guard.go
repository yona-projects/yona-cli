package cmd

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/yona-projects/yona-cli/internal/config"
	"github.com/yona-projects/yona-cli/internal/textsafe"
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
	// pathArgsAnnotation은 인자가 이 컴퓨터의 파일 경로인 명령의 표시다. 경로는 서버에 보내지 않는다.
	pathArgsAnnotation = "yona_path_args"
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
		if err := rejectOtherEncodings(cmd, args); err != nil {
			return err
		}
		return rejectBlankFlags(cmd)
	}
	// 묶음이 모르는 옵션을 만났을 때 앞에 이름이 있으면 그 이름이 틀린 것이다(`team delte acme/ux --yes`).
	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		if names := cmd.Flags().Args(); len(cmd.Commands()) > 0 && len(names) > 0 && names[0] != "help" {
			return unknownCommand(cmd, names[0])
		}
		if found := unknownOption.FindStringSubmatch(err.Error()); found != nil && len(cmd.Commands()) > 0 && !strings.HasPrefix(found[1], "-_") {
			return wrongPlace(root, found[1])
		}
		if names := cmd.Flags().Lookup("json"); names != nil && err.Error() == "flag needs an argument: --json" {
			return noJSONNames(names.Annotations[jsonNamesAnnotation])
		}
		return inKorean(err)
	})
	root.InitDefaultVersionFlag() // Cobra는 실행할 때 더하지만 명령행을 그보다 먼저 읽는다
	guardGroups(root)
	root.SetHelpCommand(&cobra.Command{
		Use:   "help [명령]",
		Short: "명령의 도움말을 보인다",
		Args:  cobra.ArbitraryArgs,
		RunE:  func(cmd *cobra.Command, args []string) error { return helpFor(cmd.Root(), args) },
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			var names []string
			if parent, rest := descend(cmd.Root(), args); len(rest) == 0 {
				for _, child := range parent.Commands() {
					if child.IsAvailableCommand() && strings.HasPrefix(child.Name(), toComplete) {
						names = append(names, child.Name()+"\t"+child.Short)
					}
				}
			}
			return names, cobra.ShellCompDirectiveNoFileComp
		},
	})
	// `yona team delte --help`는 Cobra가 묶음의 도움말을 보이고 성공으로 끝낸다. 틀린 이름을 적어 두었다가 [run]이 알린다.
	show := root.HelpFunc()
	root.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		// `yona team --help create`처럼 옵션이 앞에 오면 이름이 인자로 남는다.
		target, rest := descend(cmd, cmd.Flags().Args())
		if target != cmd {
			target.InitDefaultHelpFlag()
		}
		show(target, args)
		if len(target.Commands()) > 0 && len(rest) > 0 && rest[0] != "help" {
			setMistyped(root, unknownCommand(target, rest[0]).Error())
		}
	})
}

const mistypedAnnotation = "yona_mistyped"

func setMistyped(root *cobra.Command, message string) {
	if root.Annotations == nil {
		root.Annotations = map[string]string{}
	}
	root.Annotations[mistypedAnnotation] = message
}

// run은 args를 읽어 명령을 실행한다. 도움말을 보였지만 이름이 틀렸으면 오류로 끝낸다.
func run(root *cobra.Command, args []string) error {
	root.SetArgs(args)
	if err := root.Execute(); err != nil {
		return maskTokens(inKorean(err), args)
	}
	if message := root.Annotations[mistypedAnnotation]; message != "" {
		return maskTokens(errors.New(message), args)
	}
	return nil
}

// tokenShape는 Yona가 만든 개인용 토큰, OAuth 액세스 토큰, 갱신 토큰의 모양이다.
var tokenShape = regexp.MustCompile(`yona_(?:pat|oat|ort)_[\w-]+`)

// maskTokens는 err의 글에 든 토큰을 가린다. 오류는 틀리게 적은 것을 되풀이해 보이는데, 그 자리에 토큰을 적었으면 CI의 기록에 남는다. 새 토큰은
// 모양으로, 모양이 없는 옛 토큰은 저장한 로그인, 환경 변수, args의 --token의 값으로 알아본다. 토큰이 없으면 err 그대로이다.
func maskTokens(err error, args []string) error {
	message := err.Error()
	masked := hideSecrets(message)
	tokens := []string{os.Getenv(config.TokenEnvVar)}
	if saved, loadErr := config.Load(); loadErr == nil {
		for _, host := range saved.Hosts {
			tokens = append(tokens, host.Token)
		}
	}
	for _, arg := range args {
		if words, splitErr := textsafe.SplitWords(arg); splitErr == nil && len(words) > 1 { // 별칭의 내용은 인자 하나에 명령이 모두 들어 있다
			args = append(slices.Clone(args), words...)
		}
	}
	for at, arg := range args {
		if value, joined := strings.CutPrefix(arg, "--token="); joined {
			tokens = append(tokens, value)
		} else if arg == "--token" && at+1 < len(args) {
			tokens = append(tokens, args[at+1])
		}
	}
	for _, token := range tokens {
		if token = strings.TrimSpace(token); len(token) >= 8 { // 짧은 것은 토큰이 아니라 보통 낱말일 수 있다
			masked = strings.ReplaceAll(masked, token, "***")
		}
	}
	if masked == message {
		return err
	}
	return errors.New(masked)
}

// 글에서 자리로 알아보는 비밀이다: 명령에 적은 --token의 값, 인증 머리글의 값, 주소의 `아이디:비밀번호`.
var (
	tokenOption = regexp.MustCompile(`(--token(?:=|\s+))("[^"]*"|'[^']*'|[^\s"']+)`)
	tokenHeader = regexp.MustCompile(`(?i)((?:authorization|yona-token)\s*:\s*(?:(?:token|bearer|basic)\s+)?)[^\s"'\\]+`)
	addressUser = regexp.MustCompile(`(://)[^\s"']*@`)
)

// hideSecrets는 text에서 모양이나 자리로 알아볼 수 있는 토큰과 비밀번호를 가린다. 오류와 별칭의 내용을 보일 때 쓴다.
func hideSecrets(text string) string {
	text = tokenShape.ReplaceAllString(text, "***")
	text = tokenOption.ReplaceAllString(text, "$1***")
	text = tokenHeader.ReplaceAllString(text, "$1***")
	return addressUser.ReplaceAllString(text, "$1***@")
}

// withTokenHint는 토큰을 --with-token의 값으로 적었을 때의 안내다. 적은 값은 토큰이므로 보이지 않는다.
const withTokenHint = "--with-token은 값을 받지 않고 표준입력에서 토큰을 읽습니다. 직접 주려면 --token <값>을 쓰세요"

// cobraErrors는 Cobra와 pflag가 영어로 알리는 입력 오류와 그 우리말이다.
var cobraErrors = []struct {
	pattern *regexp.Regexp
	korean  string
}{
	{regexp.MustCompile(`^unknown flag: --version$`), "--version은 yona --version처럼 혼자 씁니다"},
	{regexp.MustCompile(`^unknown flag: (.*)$`), "없는 옵션입니다: $1"},
	{regexp.MustCompile(`^unknown shorthand flag: .* in (-_-.*)$`), "경로는 앞에 /를 붙여 적으세요: /$1"},
	// `-token=...`처럼 줄표를 하나만 적었을 수 있어 뒤의 값은 보이지 않는다
	{regexp.MustCompile(`(?s)^unknown shorthand flag: '([!-~])' in .*$`), "없는 옵션입니다: -$1"},
	{regexp.MustCompile(`(?s)^unknown shorthand flag: .* in (-.).*$`), "없는 옵션입니다: $1"},
	{regexp.MustCompile(`(?s)^bad flag syntax: ([^=]*).*$`), "옵션을 잘못 적었습니다: $1"},
	{regexp.MustCompile(`^flag needs an argument: (?:'.*' in )?(.*)$`), "옵션에 값이 없습니다: $1"},
	{regexp.MustCompile(`^invalid argument .* for "--with-token" flag: .*$`), withTokenHint},
	{regexp.MustCompile(`^invalid argument (".*") for "(.*)" flag: .*$`), "옵션의 값이 틀렸습니다: $2 (입력값: $1)"},
	{regexp.MustCompile(`(?s)^unknown command (".*?") for "(.*?)"(?:\n\nDid you mean this\?\n(.*))?$`), "${1}은(는) ${2}에 없는 명령입니다. $2 --help로 쓸 수 있는 명령을 볼 수 있습니다"},
}

// unknownOption은 pflag가 모르는 옵션을 알리는 오류이다.
var unknownOption = regexp.MustCompile(`^unknown (?:shorthand )?flag: (?:'.*' in )?(-.*)$`)

var requiredFlags = regexp.MustCompile(`^required flag\(s\) (.*) not set$`)

// inKorean은 Cobra의 입력 오류를 우리말로 바꾼다. 다른 오류는 그대로 돌려준다.
func inKorean(err error) error {
	message := err.Error()
	if found := requiredFlags.FindStringSubmatch(message); found != nil {
		return fmt.Errorf("필수 옵션이 없습니다: --%s", strings.ReplaceAll(strings.ReplaceAll(found[1], `", "`, ", --"), `"`, ""))
	}
	for _, known := range cobraErrors {
		if found := known.pattern.FindStringSubmatch(message); found != nil {
			text := known.pattern.ReplaceAllString(message, known.korean)
			if len(found) > 3 && strings.TrimSpace(found[3]) != "" {
				text += ". 비슷한 명령: " + strings.Join(strings.Fields(found[3]), ", ")
			}
			return errors.New(text)
		}
	}
	return err
}

// helpFor는 parent 아래에서 names로 찾은 명령의 도움말을 보인다.
func helpFor(parent *cobra.Command, names []string) error {
	target, rest := descend(parent, names)
	if len(rest) > 0 {
		return unknownCommand(target, rest[0])
	}
	target.InitDefaultHelpFlag()
	target.InitDefaultVersionFlag()
	return target.Help()
}

// descend는 parent에서 names를 차례로 따라 내려간 명령과, 하위 명령이 아니어서 남은 이름이다.
func descend(parent *cobra.Command, names []string) (*cobra.Command, []string) {
	for i, name := range names {
		k := slices.IndexFunc(parent.Commands(), func(c *cobra.Command) bool { return c.Name() == name || c.HasAlias(name) })
		if k < 0 {
			return parent, names[i:]
		}
		parent = parent.Commands()[k]
	}
	return parent, nil
}

// guardGroups는 하위 명령을 가진 명령이 모르는 이름을 받으면 오류로 끝나게 한다. Cobra는 루트에서만
// 확인하고 그 아래에서는 도움말을 보인 뒤 성공으로 끝낸다. 하위 명령이 없고 인자를 받는다고 하지 않은
// 명령은 남는 인자를 거절한다.
func guardGroups(cmd *cobra.Command) {
	// Cobra는 실행할 때 --help를 붙인다. 하위 명령을 찾는 것은 그 전이라, 미리 붙이지 않으면 `yona --help team create`의
	// team을 --help의 값으로 읽는다.
	cmd.InitDefaultHelpFlag()
	if len(cmd.Commands()) == 0 {
		if cmd.Args == nil {
			cmd.Args = noArguments
			return
		}
		check := cmd.Args
		cmd.Args = func(cmd *cobra.Command, args []string) error {
			if check(cmd, args) != nil {
				if err := misreadJSON(cmd, args); err != nil {
					return err
				}
				if err := spacedSwitch(cmd, args); err != nil {
					return err
				}
				hint := ""
				if len(args) > 0 && check(cmd, args[:len(args)-1]) == nil {
					hint = switchHint(cmd)
				}
				return fmt.Errorf("인자의 수가 맞지 않습니다(준 것: %d개, 사용법: %s)%s", len(args), cmd.UseLine(), hint)
			}
			return nil
		}
		return
	}
	if !cmd.Runnable() {
		// 루트의 Args는 비워 둔다. 채우면 Cobra가 비슷한 이름을 알려 주지 않는다.
		if cmd.HasParent() {
			cmd.Args = cobra.ArbitraryArgs
		}
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 && args[0] == "help" {
				return helpFor(cmd, args[1:])
			}
			if len(args) > 0 {
				return unknownCommand(cmd, args[0])
			}
			return cmd.Help()
		}
	}
	for _, child := range cmd.Commands() {
		guardGroups(child)
	}
}

func unknownCommand(cmd *cobra.Command, name string) error {
	return fmt.Errorf("%q은(는) %s에 없는 명령입니다. %s --help로 쓸 수 있는 명령을 볼 수 있습니다", name, cmd.CommandPath(), cmd.CommandPath())
}

// misreadJSON은 `--json`에 이름을 주지 않아 뒤의 옵션을 이름으로 읽었거나, 콤마 뒤를 띄어 써서 나머지가 인자가 되었으면 그것을 알린다.
func misreadJSON(cmd *cobra.Command, args []string) error {
	names := cmd.Flags().Lookup("json")
	if names == nil || !names.Changed {
		return nil
	}
	if value := names.Value.String(); strings.HasPrefix(value, "-") {
		return noJSONNames(names.Annotations[jsonNamesAnnotation])
	} else if left := func(arg string) bool { return slices.Contains(names.Annotations[jsonNamesAnnotation], arg) }; strings.HasSuffix(value, ",") || slices.ContainsFunc(args, left) {
		return fmt.Errorf("--json의 이름은 콤마로 이어 띄지 말고 붙여 적으세요 (예: --json number,title)")
	} else {
		return checkJSONNames(splitFields(value), names.Annotations[jsonNamesAnnotation]) // 인자를 이름으로 읽었으면 모르는 이름이다
	}
}

// spacedSwitch는 켜고 끄는 옵션의 값을 띄어 써서 인자가 되었으면(그런 옵션을 준 때만) 붙여 적으라고 알린다.
func spacedSwitch(cmd *cobra.Command, args []string) error {
	given := false
	cmd.Flags().Visit(func(f *pflag.Flag) { given = given || f.Value.Type() == "bool" })
	if !given {
		return nil
	}
	for _, arg := range args {
		if arg == "true" || arg == "false" {
			return fmt.Errorf("인자 %q을(를) 쓸 수 없습니다. 켜고 끄는 옵션은 --옵션=%s처럼 붙여 적으세요 (사용법: %s)", arg, arg, cmd.UseLine())
		}
	}
	return nil
}

// switchHint는 인자가 남을 때 덧붙이는 안내다. `--comment "글"`처럼 켜고 끄는 옵션에 값을 적으면 그 값이 인자가 된다. 그런 옵션을 주지 않았으면 비어 있다.
func switchHint(cmd *cobra.Command) string {
	given := []string{}
	cmd.Flags().Visit(func(f *pflag.Flag) {
		if f.Value.Type() == "bool" {
			given = append(given, "--"+f.Name)
		}
	})
	if len(given) == 0 {
		return ""
	}
	hint := ". " + strings.Join(given, ", ") + "은(는) 값을 받지 않습니다"
	if cmd.Name() == "review" {
		hint += ". 글은 --body로 주세요"
	}
	return hint
}

// noArguments는 인자를 받지 않는 명령의 확인이다. cobra.NoArgs는 남는 인자를 모르는 명령이라고 알린다.
func noArguments(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		if reading := cmd.Flags().Lookup("with-token"); reading != nil && reading.Changed {
			return errors.New(withTokenHint)
		}
		if err := misreadJSON(cmd, args); err != nil {
			return err
		}
	}
	if err := spacedSwitch(cmd, args); err != nil {
		return err
	}
	if len(args) > 0 {
		// `--token`을 빠뜨린 토큰일 수 있어 적은 것을 보이지 않는다
		return fmt.Errorf("%s은(는) 인자를 받지 않습니다 (사용법: %s)%s", cmd.CommandPath(), cmd.UseLine(), switchHint(cmd))
	}
	return nil
}

// zeroBasedAnnotation은 쪽 번호를 0부터 세는 --page에 단다.
const zeroBasedAnnotation = "yona_zero_based"

// rangeOf는 쪽 번호와 개수를 받는 옵션이면 가장 작은 값과 가장 큰 값이다. 가장 큰 값이 0이면 한도가 없다.
func rangeOf(cmd *cobra.Command, f *pflag.Flag) (least, most int, ok bool) {
	switch f.Name {
	case "page":
		if f.Annotations[zeroBasedAnnotation] != nil {
			return 0, 0, true
		}
		return 1, 0, true
	case "limit", "page-size":
		if cmd.HasParent() && cmd.Parent().Name() == "project" {
			return 1, 0, true // 받은 뒤에 CLI가 자른다
		}
		return 1, 100, true // 서버가 한 쪽에 주는 최대 개수이다
	}
	return 0, 0, false
}

// utf8Text는 파일이나 표준입력에서 읽은 글이다. JSON으로 보내면 UTF-8이 아닌 글자는 되돌릴 수 없게 깨지므로 오류로 끝낸다. 맨 앞의 표시(BOM)는
// 뗀다.
func utf8Text(source string, data []byte) (string, error) {
	if !utf8.Valid(data) {
		return "", fmt.Errorf("%s의 글이 UTF-8이 아닙니다. UTF-8로 저장한 뒤 다시 하세요", source)
	}
	return strings.TrimPrefix(string(data), "\ufeff"), nil
}

// rejectOtherEncodings는 옵션과 인자의 글이 UTF-8이 아니면 오류다. 파일의 경로는 보지 않는다.
func rejectOtherEncodings(cmd *cobra.Command, args []string) error {
	found := ""
	cmd.Flags().Visit(func(f *pflag.Flag) {
		values := []string{f.Value.String()}
		if list, ok := f.Value.(pflag.SliceValue); ok {
			values = list.GetSlice()
		}
		if f.Name != "content-file" && f.Name != "input" && f.Name != "output" && slices.ContainsFunc(values, func(v string) bool { return !utf8.ValidString(v) }) {
			found = "--" + f.Name
		}
	})
	if found == "" && cmd.Annotations[pathArgsAnnotation] == "" && slices.ContainsFunc(args, func(arg string) bool { return !utf8.ValidString(arg) }) {
		found = "인자"
	}
	if found != "" {
		return fmt.Errorf("%s의 글이 UTF-8이 아닙니다. 그대로 보내면 글자가 깨집니다", found)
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
			// 이름을 빠뜨려 뒤의 `--token=...`을 이름으로 읽었을 수 있으므로 적은 것을 보이지 않는다
			if f.Value.Type() == "string" && (len(splitFields(f.Value.String())) == 0 || strings.HasPrefix(f.Value.String(), "-")) {
				found = noJSONNames(f.Annotations[jsonNamesAnnotation])
			} else if f.Value.Type() == "string" {
				names := slices.DeleteFunc(splitFields(f.Value.String()), func(name string) bool { return slices.Contains(f.Annotations[jsonHiddenAnnotation], name) })
				found = checkJSONNames(names, f.Annotations[jsonNamesAnnotation])
			}
			return
		}
		if least, most, ok := rangeOf(cmd, f); ok {
			// 서버는 범위를 벗어난 값을 말없이 고쳐 쓴다. 그러면 셈이 틀린 스크립트가 첫 쪽을 되풀이해 읽거나 일부를 전체로 본다
			if n, err := strconv.Atoi(f.Value.String()); err == nil && n < least {
				found = fmt.Errorf("--%s은(는) %d 이상이어야 합니다 (입력값: %d)", f.Name, least, n)
			} else if err == nil && most > 0 && n > most {
				found = fmt.Errorf("--%s은(는) %d 이하여야 합니다 (입력값: %d). 나머지는 --page로 읽으세요", f.Name, most, n)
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
			parts := []string{value}
			if commaSeparated[f.Name] {
				parts = strings.Split(value, ",")
			}
			if slices.ContainsFunc(parts, func(part string) bool { return strings.TrimSpace(part) == "" }) {
				found = fmt.Errorf("--%s 값이 비어 있습니다 (입력값: %q)", f.Name, value)
			}
		}
	})
	return found
}

// noJSONNames는 --json에 이름을 하나도 주지 않았을 때의 오류다.
func noJSONNames(known []string) error {
	return fmt.Errorf("--json에는 콤마로 구분한 이름을 줍니다. 쓸 수 있는 이름: %s", strings.Join(known, ", "))
}

// oneLine은 목록의 한 줄에, printable은 여러 줄인 글에 쓴다([textsafe]).
func oneLine(s string) string { return textsafe.OneLine(s) }

func printable(s string) string { return textsafe.Printable(s) }

// nameText는 그것으로 다시 찾거나 가리키는 이름이다. 공백을 줄이거나 숨은 문자를 지우면 다른 이름이 되므로 드러낸다.
func nameText(s string) string { return textsafe.VisibleName(s) }

// bodyText는 이슈의 본문처럼 읽는 글이다. 단말기에서는 다듬고, 파일이나 다른 명령으로 보낼 때는 고쳐서 되돌려 보내도 달라지지
// 않도록 원문 그대로 둔다.
func bodyText(cmd *cobra.Command, s string) string {
	if isTerminal(cmd.OutOrStdout()) {
		return printable(s)
	}
	return s
}

// verbatim은 위키 원문이나 diff처럼 그대로 옮겨야 하는 글이다. 단말기에 보일 때만 제어 문자와 보이지 않는 문자를
// `<U+202E>`처럼 드러내고, 파일이나 다른 명령으로 보낼 때는 원문 그대로 둔다. 말없이 지우면 검토한 코드와 병합되는
// 코드가 다르다.
func verbatim(cmd *cobra.Command, s string) string {
	if isTerminal(cmd.OutOrStdout()) {
		return textsafe.Visible(s)
	}
	return s
}

// writeRaw는 서버가 준 바이트를 그대로 내보낸다. 단말기에 보일 때만 숨은 문자를 드러내고 줄을 바꾼다.
func writeRaw(cmd *cobra.Command, data []byte) error {
	out := cmd.OutOrStdout()
	if len(data) == 0 {
		return nil // 본문이 없는 답이다. 빈 줄을 내지 않는다
	}
	if isTerminal(out) {
		_, err := fmt.Fprintln(out, verbatim(cmd, string(data)))
		return err
	}
	_, err := out.Write(data)
	return err
}
