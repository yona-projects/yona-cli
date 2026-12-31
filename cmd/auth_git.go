package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yona-projects/yona-cli/internal/api"
	"github.com/yona-projects/yona-cli/internal/config"
)

// newAuthTokenCmd는 "gh auth token" 대응 — 저장된 토큰(--server, YONA_HOST, current host 순으로 고른 서버)을
// 표준출력에 그대로 쓴다. 다른 도구에 토큰을 넘길 때 쓴다.
func newAuthTokenCmd(ctx *cmdContext) *cobra.Command {
	return &cobra.Command{
		Use:   "token",
		Short: "저장된 토큰을 출력한다",
		RunE: func(cmd *cobra.Command, args []string) error {
			_, token, err := config.ResolveToken(*ctx.server, *ctx.token)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), token)
			return nil
		},
	}
}

// newAuthSetupGitCmd는 "gh auth setup-git" 대응 — 로그인된 서버(--server를 주면 그 서버만)를 Git 전역 설정에
// 자격 증명 도우미로 연결한다. 로그인할 때 이미 설정되므로, 로그인에서 생략했거나 설정이 지워졌을 때 쓴다.
func newAuthSetupGitCmd(ctx *cmdContext) *cobra.Command {
	return &cobra.Command{
		Use:   "setup-git",
		Short: "git clone/push가 저장된 토큰을 쓰도록 Git 자격 증명 도우미를 설정한다",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			servers := []string{}
			if *ctx.server != "" {
				server := config.CleanAddress(*ctx.server)
				if _, ok := cfg.Hosts[server]; !ok {
					return config.ErrHostNotRegistered
				}
				servers = append(servers, server)
			} else {
				for server := range cfg.Hosts {
					servers = append(servers, server)
				}
				sort.Strings(servers)
			}
			if len(servers) == 0 {
				return config.ErrNoHost
			}
			var failed []error // 하나가 안 되어도 나머지는 설정한다
			for _, server := range servers {
				if err := setupGitCredential(server); err != nil {
					failed = append(failed, err)
					continue
				}
				fmt.Fprintf(cmd.OutOrStdout(), "✓ %s 에 Git 자격 증명 도우미를 설정했습니다.\n", server)
			}
			return errors.Join(failed...)
		},
	}
}

// credentialKeys는 서버에 거는 Git 설정 키의 URL 부분(스킴://호스트[:포트][/하위 경로])이다. 하위 경로를 넣어야 같은 호스트의
// 다른 서비스가 쓰는 도우미를 끊지 않는다. 국제화 이름이면 두 표기에 모두 건다.
func credentialKeys(server string) ([]string, error) {
	u, err := url.Parse(server)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("서버 URL을 해석할 수 없습니다: %s", server)
	}
	if strings.Contains(u.Host, "_") {
		// 모든 주소에 거는 설정으로 대신하지 않는다. 다른 도우미가 토큰을 저장하고 로그아웃해도 남는다
		return nil, fmt.Errorf("git은 호스트 이름에 밑줄이 있는 서버(%s)에 자격 증명을 따로 걸지 못합니다. 밑줄이 없는 이름이나 IP 주소로 다시 로그인하세요", u.Host)
	}
	path := strings.Trim(u.Path, "/")
	if path != "" {
		path = "/" + path
	}
	var keys []string
	for _, host := range api.HostForms(u.Hostname()) {
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		if u.Port() != "" {
			host += ":" + u.Port()
		}
		keys = append(keys, u.Scheme+"://"+host+path)
	}
	return keys, nil
}

// oldKey는 전의 판이 건 키이다. 하위 경로 없이 적은 그대로의 호스트에 걸었다. 지금 거는 키와 같으면 빈 문자열이다.
func oldKey(server string) string {
	u, err := url.Parse(server)
	keys, keysErr := credentialKeys(server)
	if err != nil || keysErr != nil || slices.Contains(keys, u.Scheme+"://"+u.Host) {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// yonaHelper는 이 CLI가 다른 자리에 설치되어 있을 때 쓴 도우미이다. gh와 glab도 같은 이름의 명령을 도우미로 쓰므로 프로그램의
// 이름까지 본다.
var yonaHelper = regexp.MustCompile(`(?i)[/\\!']yona(\.exe)?'? auth git-credential$`)

// ownHelper는 이 CLI의 도우미이다.
func ownHelper() string {
	exe, err := os.Executable()
	if err != nil {
		exe = "yona"
	}
	return "!" + shellQuote(exe) + " auth git-credential"
}

// removeOwn은 key에 건 설정에서 이 CLI가 쓴 줄만 지우고, 지웠으면 참이다. 도우미와, 다른 도우미를 끊으려고 바로 앞에 둔 빈
// 줄이다. 도중에 실패해도 다른 프로그램의 줄이 남도록 우리 줄만 골라 지운다.
func removeOwn(key string) (bool, error) {
	name := "credential." + key + ".helper"
	out, err := exec.Command("git", "config", "--global", "--null", "--get-all", name).Output()
	if err != nil {
		return false, nil // git이 없거나 설정하지 않았다
	}
	values := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	current := ownHelper()
	isOwn := func(value string) bool { return value == current || yonaHelper.MatchString(value) }
	var own, kept []string
	for i, value := range values {
		switch {
		case isOwn(value):
			own = append(own, value)
		case value != "" || i+1 >= len(values) || !isOwn(values[i+1]):
			kept = append(kept, value)
		}
	}
	if len(own) == 0 {
		return false, nil
	}
	// 빈 줄은 값으로 골라 지울 수 없어 모두 지운 뒤 사용자가 둔 것이 있으면 되돌린다. 우리 줄을 나중에 지워야 도중에 실패해도
	// 다음에 다시 지운다
	if err := unsetGit(name, "^$"); err != nil {
		return false, err
	}
	if slices.Contains(kept, "") {
		// 사용자의 빈 줄은 그 앞의 도우미를 끊는다. 차례가 바뀌지 않게 통째로 다시 쓴다
		if err := unsetGit(name); err != nil {
			return false, err
		}
		for _, value := range kept {
			if err := runGit("config", "--global", "--add", name, value); err != nil {
				return false, fmt.Errorf("%w. 다음 도우미를 직접 다시 거세요: %s", err, strings.Join(kept, ", "))
			}
		}
	} else {
		for _, value := range own {
			if err := unsetGit(name, "^"+regexp.QuoteMeta(value)+"$"); err != nil {
				return false, err
			}
		}
	}
	return true, unsetGit("credential." + key + ".useHttpPath")
}

// unsetGit은 전역 설정의 값을 지운다. 정규식을 함께 주면 맞는 값만 지운다. 없으면 아무 일도 하지 않는다.
func unsetGit(nameAndPattern ...string) error {
	if err := runGit(append([]string{"config", "--global", "--unset-all"}, nameAndPattern...)...); err != nil && !isGitExit(err, 5) {
		return err
	}
	return nil
}

// setupGitCredential은 Git 전역 설정에 "credential.<서버>.helper"를 두 줄 둔다. 첫 줄은 빈 값으로 이미 걸린 다른
// 도우미(운영체제 키체인 등)를 끊고, 둘째 줄이 이 CLI의 도우미다. 다른 도우미의 줄은 지우지 않으며 여러 번 실행해도 두
// 줄만 남는다. 한 호스트의 서버들을 하위 경로로 가리도록 Git이 저장소의 경로도 알려 주게 한다(useHttpPath).
func setupGitCredential(server string) error {
	keys, err := credentialKeys(server)
	if err != nil {
		return err
	}
	for _, key := range keys {
		if _, err := removeOwn(key); err != nil {
			return err
		}
		name := "credential." + key + ".helper"
		if err := runGit("config", "--global", "--add", name, ""); err != nil {
			return err
		}
		if err := runGit("config", "--global", "--add", name, ownHelper()); err != nil {
			return err
		}
		if err := runGit("config", "--global", "credential."+key+".useHttpPath", "true"); err != nil {
			return err
		}
	}
	return removeOld(server)
}

// removeOld는 전의 판이 호스트 전체에 건 설정을 거둔다. 그 설정에 기대던 로그인한 다른 서버에는 따로 건다. 호스트 전체가 로그인한
// 서버의 것이면 그대로 둔다.
func removeOld(server string) error {
	key := oldKey(server)
	if key == "" || loggedInAt(key) {
		return nil
	}
	removed, err := removeOwn(key)
	if err != nil || !removed {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	for _, other := range slices.Sorted(maps.Keys(cfg.Hosts)) {
		if other != server && oldKey(other) == key {
			if err := setupGitCredential(other); err != nil {
				return err
			}
		}
	}
	return nil
}

// loggedInAt은 key에 거는 서버에 로그인해 있으면 참이다.
func loggedInAt(key string) bool {
	cfg, err := config.Load()
	return err == nil && slices.ContainsFunc(slices.Collect(maps.Keys(cfg.Hosts)), func(server string) bool {
		keys, err := credentialKeys(server)
		return err == nil && slices.Contains(keys, key)
	})
}

// removeGitCredential은 로그아웃한 서버에 [setupGitCredential]이 둔 설정을 거둔다. 남겨 두면 빈 도우미 줄이 다른 도우미를
// 끊어, git이 부를 때마다 비밀번호를 묻는다. 로그인한 다른 서버가 같은 설정을 쓰면 둔다. 로그아웃한 것을 저장한 뒤에 부른다.
func removeGitCredential(server string) error {
	keys, err := credentialKeys(server)
	if err != nil {
		return nil // 걸 수 없는 서버이면 거둘 것도 없다
	}
	for _, key := range keys {
		if loggedInAt(key) {
			continue
		}
		if _, err := removeOwn(key); err != nil {
			return err
		}
	}
	return removeOld(server)
}

// shellQuote는 경로를 작은따옴표로 감싼다(Git은 "!" 도우미를 셸로 실행한다).
func shellQuote(path string) string {
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

// runGit은 git을 부른다. 시험에서 바꿔 끼운다.
var runGit = func(args ...string) error {
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// isGitExit는 git이 정해진 종료 코드로 끝났는지 본다(config --unset-all은 키가 없으면 5다).
func isGitExit(err error, code int) bool {
	for e := err; e != nil; {
		if exit, ok := e.(*exec.ExitError); ok {
			return exit.ExitCode() == code
		}
		unwrapper, ok := e.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		e = unwrapper.Unwrap()
	}
	return false
}

// newAuthGitCredentialCmd는 Git 자격 증명 도우미 프로토콜(git help credentials)을 구현한다. Git이
// "yona auth git-credential get|store|erase"를 실행하고 표준입력에 key=value 줄(protocol, host, path...)을 준다.
// get에서 저장된 서버면 username과 password(토큰)를 답한다. store, erase는 CLI가 토큰을 직접 관리하므로
// 아무것도 하지 않는다(Git이 틀린 값으로 덮어쓰거나 지우게 두지 않는다).
func newAuthGitCredentialCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "git-credential <get|store|erase>",
		Short:  "Git 자격 증명 도우미 (git이 호출한다)",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			attrs := readCredentialAttrs(cmd.InOrStdin())
			if args[0] != "get" {
				return nil
			}
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			cred, ambiguous := cfg.LookupCredential(attrs["protocol"], attrs["host"], attrs["path"])
			if len(ambiguous) > 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), "yona: %s 가운데 어느 서버의 저장소인지 알 수 없습니다. 'yona auth setup-git'을 한 번 실행하세요\n", strings.Join(ambiguous, ", "))
			}
			if cred.Server == "" {
				return nil
			}
			if cred.User == "" {
				user, err := api.NewClient(cred.Server, cred.Token).GetCurrentUser(cmd.Context())
				if err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "yona: 토큰 주인을 확인할 수 없습니다: %v\n", err)
					return nil
				}
				cred.User = user.LoginID
				// 그사이 바뀐 설정을 되돌리지 않도록 다시 읽고, 지금 서버는 그대로 둔다. 저장하지 못해도 git에는 답한다.
				if cfg, err = config.Load(); err == nil && cfg.Hosts[cred.Server].Token == cred.Token {
					cfg.Hosts[cred.Server] = config.Host{Token: cred.Token, User: user.LoginID}
					err = config.Save(cfg)
				}
				if err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "yona: 로그인 ID를 저장하지 못했습니다: %v\n", err)
				}
			}
			fmt.Fprintf(cmd.OutOrStdout(), "username=%s\npassword=%s\n", cred.User, cred.Token)
			return nil
		},
	}
}

// readCredentialAttrs는 빈 줄이나 입력 끝까지 key=value 줄을 읽는다.
func readCredentialAttrs(in io.Reader) map[string]string {
	attrs := map[string]string{}
	scanner := bufio.NewScanner(in)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if line == "" {
			break
		}
		if key, value, found := strings.Cut(line, "="); found {
			attrs[key] = value
		}
	}
	return attrs
}
