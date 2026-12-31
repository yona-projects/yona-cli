package cmd

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/yona-projects/yona-cli/internal/api"
	"github.com/yona-projects/yona-cli/internal/config"
	"github.com/yona-projects/yona-cli/internal/gitutil"
	"github.com/yona-projects/yona-cli/internal/textsafe"
)

// parseNumberArg는 이슈/PR 번호 인자를 파싱한다.
func parseNumberArg(arg string) (int64, error) {
	n, err := strconv.ParseInt(strings.TrimPrefix(arg, "#"), 10, 64) // 목록은 #12로 보인다
	if err != nil {
		return 0, fmt.Errorf("번호는 숫자여야 합니다 (입력값: %q)", arg)
	}
	return n, nil
}

// parseRepo는 gh CLI의 "-R owner/repo" 관례를 그대로 따른 "owner/project" 표기를 나눈다.
func parseRepo(repo string) (owner string, project string, err error) {
	i := strings.LastIndex(repo, "/") // 서브 조직의 프로젝트는 `조직/서브조직/프로젝트`이다
	if i < 0 || hasBlankPart(repo) {
		return "", "", fmt.Errorf(`프로젝트는 "owner/project" 형식으로 적어야 합니다 (입력값: %q)`, repo)
	}
	return repo[:i], repo[i+1:], nil
}

// checkOrganization은 조직이나 계정의 이름에 빈 조각이 있으면 오류다.
func checkOrganization(name string) error {
	if hasBlankPart(name) {
		return fmt.Errorf("조직이나 계정의 이름에 빈 부분이 있습니다 (입력값: %q)", name)
	}
	return nil
}

// hasBlankPart는 `/`로 나눈 조각 가운데 빈 것이 있으면 참이다. 셸 변수가 빈 `$ORG/backend/web`을 다른 프로젝트로 읽지 않는다.
func hasBlankPart(path string) bool {
	return slices.ContainsFunc(strings.Split(path, "/"), func(part string) bool { return strings.TrimSpace(part) == "" })
}

// resolveRepo는 --repo/-R 플래그 값이 주어지면 그것을 파싱하고, 비어 있으면 현재 디렉터리의 git
// origin remote로부터 owner/project를 자동감지한다(gh CLI가 "github.com/owner/repo"를 파싱하는
// 것과 동일한 관례 — yona clone URL 형식은 TemplateHelper.getCloneUrl() 참고). git이 없거나
// 저장소 밖이거나 origin이 없으면 "--repo 필수" 오류로 폴백한다.
func resolveRepo(cmd *cobra.Command, repo string) (owner string, project string, err error) {
	if repo != "" {
		return parseRepo(repo)
	}
	// 로그인한 서버의 하위 경로를 떼려고 주소를 함께 준다. 서버를 모르면 마지막 두 조각만 본다.
	option := ""
	if flag := cmd.Flag("server"); flag != nil {
		option = flag.Value.String()
	}
	server, _ := config.ResolveServer(option)
	explicit := option != "" || os.Getenv(config.ServerEnvVar) != "" // 어느 서버인지 직접 정했다
	var loggedIn []string
	if cfg, err := config.Load(); err == nil {
		loggedIn = slices.Sorted(maps.Keys(cfg.Hosts))
	}
	owner, project, err = gitutil.DetectRepo(cmd.Context(), server, loggedIn, explicit)
	if err != nil {
		return "", "", fmt.Errorf("--repo(-R) 값이 필요합니다 — 현재 디렉터리에서 대상 프로젝트를 자동감지할 수 없습니다"+
			": %w", err)
	}
	return owner, project, nil
}

// printJSON은 --json <fields> 플래그로 지정한 필드만(콤마 구분) 뽑아 JSON으로 출력한다(gh CLI의
// "--json number,title,state" 관례 — cmd/output.go의 예전 불리언 스위치를 대체). v가 배열/슬라이스면
// 각 원소마다 같은 필드를 뽑고, 단일 객체면 그 객체에서만 뽑는다. 이름은 요청을 보내기 전에 확인하므로([jsonNames])
// 결과에 키가 없는 것은 서버가 그 값을 주지 않았을 때뿐이다.
func printJSON(cmd *cobra.Command, v interface{}, fields string) error {
	fieldList := splitFields(fields)
	if len(fieldList) == 0 {
		return noJSONNames(nil)
	}

	generic, err := api.Answer(v)
	if err != nil {
		return fmt.Errorf("JSON으로 변환할 수 없습니다: %w", err)
	}
	filtered := pickFields(generic, fieldList)

	var encoded strings.Builder
	encoder := json.NewEncoder(&encoded)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false) // 본문과 패치의 <, >, &를 읽을 수 있게 그대로 둔다
	if err := encoder.Encode(filtered); err != nil {
		return fmt.Errorf("JSON으로 변환할 수 없습니다: %w", err)
	}
	fmt.Fprint(cmd.OutOrStdout(), escapeInvisible(encoded.String()))
	return nil
}

// escapeInvisible은 JSON이 그대로 두는 제어 문자(U+007F~)와 보이지 않는 문자를 `\\u202e`처럼 적는다. 글자가 문자열 안에만
// 있으므로 읽는 쪽의 값은 같다.
func escapeInvisible(encoded string) string {
	var b strings.Builder
	for _, r := range encoded {
		if r >= 0x7f && textsafe.Printable(string(r)) != string(r) {
			for _, unit := range utf16.Encode([]rune{r}) {
				fmt.Fprintf(&b, `\u%04x`, unit)
			}
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// joinedNames는 되풀이해서 준 값을 콤마로 잇는 문자열 옵션이다.
type joinedNames struct{ names *string }

func (j joinedNames) String() string {
	if j.names == nil {
		return ""
	}
	return *j.names
}

func (j joinedNames) Set(value string) error {
	if *j.names != "" {
		value = *j.names + "," + value
	}
	*j.names = value
	return nil
}

func (joinedNames) Type() string { return "string" }

// jsonFlag는 `--json`을 더한다. gh처럼 `--json number --json title`로 나누어 적을 수 있다.
func jsonFlag(cmd *cobra.Command, names *string, usage string) {
	cmd.Flags().Var(joinedNames{names}, "json", usage)
}

// jsonNamesAnnotation은 `--json`이 받는 항목의 이름을 적어 두는 표시이다.
const jsonNamesAnnotation = "yona_json_names"

// jsonHiddenAnnotation은 받기는 하지만 권하지 않는 이름을 적어 두는 표시이다. 명령이 따로 확인한다.
const jsonHiddenAnnotation = "yona_json_hidden"

// jsonNames는 `--json`이 받는 이름을 item의 항목으로 정한다. 다른 이름은 요청을 보내기 전에 거절한다([rejectBlankFlags]).
// without은 item에 있지만 서버가 이 명령의 답에는 채우지 않는 항목이다.
func jsonNames(cmd *cobra.Command, item interface{}, without ...string) {
	setJSONNames(cmd, slices.DeleteFunc(api.FieldNames(reflect.TypeOf(item)), func(name string) bool { return slices.Contains(without, name) })...)
}

// setJSONNames는 `--json`이 받는 이름을 그대로 정한다.
func setJSONNames(cmd *cobra.Command, names ...string) {
	_ = cmd.Flags().SetAnnotation("json", jsonNamesAnnotation, names)
}

// checkJSONNames는 `--json`에 모르는 이름이 있으면 쓸 수 있는 이름과 함께 오류를 돌려준다.
func checkJSONNames(names, known []string) error {
	for _, name := range names {
		if len(known) > 0 && !slices.Contains(known, name) {
			return fmt.Errorf("--json에 쓸 수 없는 이름입니다: %q. 쓸 수 있는 이름: %s", name, strings.Join(known, ", "))
		}
	}
	return nil
}

// morePages는 뒤에 쪽이 더 있으면 표준 오류로 알린다. 첫 쪽을 전체로 알지 않게 한다. total을 모르면 0이다.
func morePages(cmd *cobra.Command, page, totalPages int, total int64) {
	if page = max(page, 1); pastEnd(page, totalPages) {
		fmt.Fprintf(cmd.ErrOrStderr(), "%d쪽까지만 있습니다(지정한 쪽: %d).\n", totalPages, page)
		return
	}
	if page >= totalPages {
		return
	}
	count := ""
	if total > 0 {
		count = fmt.Sprintf(" 모두 %d건입니다.", total)
	}
	fmt.Fprintf(cmd.ErrOrStderr(), "%d쪽 가운데 %d쪽입니다.%s 다음 쪽은 --page %d로 봅니다.\n", totalPages, page, count, page+1)
}

// pastEnd는 목록이 있는데 그보다 뒤의 쪽을 보면 참이다.
func pastEnd(page, totalPages int) bool { return totalPages > 0 && page > totalPages }

// blank은 옵션의 값이 비었거나 공백뿐이면 참이다.
func blank(f *pflag.Flag) bool {
	if list, ok := f.Value.(pflag.SliceValue); ok {
		return len(nonBlank(list.GetSlice())) == 0
	}
	return strings.TrimSpace(f.Value.String()) == ""
}

// rejectWithWeb은 --web과 함께 준 조건과 --json을 거절한다. 말없이 버리고 화면을 열면 걸러지거나 출력된 것으로 안다.
func rejectWithWeb(cmd *cobra.Command) error {
	var found error
	cmd.Flags().Visit(func(f *pflag.Flag) {
		if found == nil && cmd.LocalNonPersistentFlags().Lookup(f.Name) != nil && f.Name != "web" && f.Name != "repo" && !(f.Annotations[blankAnnotation] != nil && blank(f)) {
			found = fmt.Errorf("--web은 --%s와(과) 함께 쓸 수 없습니다", f.Name)
		}
	})
	return found
}

func splitFields(fields string) []string {
	var out []string
	for _, f := range strings.Split(fields, ",") {
		f = strings.TrimSpace(f)
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

func pickFields(v interface{}, fields []string) interface{} {
	switch t := v.(type) {
	case map[string]interface{}:
		out := map[string]interface{}{}
		for _, f := range fields {
			if val, ok := t[f]; ok {
				out[f] = val
			}
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(t))
		for i, item := range t {
			out[i] = pickFields(item, fields)
		}
		return out
	default:
		return v
	}
}

// openWeb은 주소를 보인 뒤 브라우저로 연다. 브라우저가 시작된 뒤에 열지 못하면 알 수 없으므로 주소는 언제나 보인다.
func openWeb(cmd *cobra.Command, address string) error {
	fmt.Fprintln(cmd.OutOrStdout(), address)
	return gitutil.OpenInBrowser(address)
}
