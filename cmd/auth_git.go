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
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yona-projects/yona-cli/internal/api"
	"github.com/yona-projects/yona-cli/internal/config"
)

// newAuthTokenCmd는 "gh auth token" 대응 — 명령이 실제로 쓸 토큰(--server, YONA_HOST, current host 순으로 고른 서버)을
// 표준출력에 그대로 쓴다. 다른 도구에 토큰을 넘길 때 쓴다.
func newAuthTokenCmd(ctx *cmdContext) *cobra.Command {
	return &cobra.Command{
		Use:   "token",
		Short: "명령이 실제로 쓸 토큰(--token, YONA_TOKEN, 저장된 것의 순서)을 출력한다",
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
			var done []string
			var failed []error // 하나가 안 되어도 나머지는 설정한다
			gitErr, err := updateGit(func(cfg *config.Config) error {
				servers := slices.Sorted(maps.Keys(cfg.Hosts))
				if *ctx.server != "" {
					server, err := config.RequireAddress(*ctx.server)
					if err != nil {
						return err
					}
					servers = []string{server}
					if _, ok := cfg.Hosts[server]; !ok {
						return cfg.NotRegistered()
					}
				}
				if len(servers) == 0 {
					return config.ErrNoHost
				}
				for _, server := range servers {
					if err := enableGit(cfg, server); err != nil {
						failed = append(failed, err)
						continue
					}
					done = append(done, server)
				}
				return nil
			})
			if err := errors.Join(err, gitErr); err != nil {
				return errors.Join(append(failed, err)...)
			}
			for _, server := range done {
				fmt.Fprintf(cmd.OutOrStdout(), "✓ %s 에 Git 자격 증명 도우미를 설정했습니다.\n", server)
			}
			return errors.Join(failed...)
		},
	}
}

// 이 CLI의 git 설정은 설정 폴더의 파일 하나(gitFile)에 모두 있고, 사용자의 전역 설정에는 그 파일을 가리키는 include.path 한 줄만
// 둔다. 파일은 로그인한 서버로 통째로 다시 만든다. 전역 설정에 줄을 넣고 빼면 다른 프로그램의 줄과 섞여, 지우지 말 것을 지우거나
// 남기지 말 것을 남긴다.

// credentialKeys는 서버에 거는 Git 설정 키의 URL 부분(스킴://호스트[:포트][/하위 경로])이다. 하위 경로를 넣어야 같은 호스트의
// 다른 서비스가 쓰는 도우미를 끊지 않는다. git은 적은 그대로 견주므로 국제화 이름이면 두 표기에 모두 건다. 다만 한글처럼
// ASCII가 아닌 호스트에는 하위 경로가 있는 설정을 맞추지 못하므로, 하위 경로가 있으면 `xn--` 표기에만 건다.
func credentialKeys(server string) ([]string, error) {
	u, err := url.Parse(server)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("서버 URL을 해석할 수 없습니다: %s", server)
	}
	if strings.Contains(u.Host, "_") {
		// 모든 주소에 거는 설정으로 대신하지 않는다. 다른 도우미가 토큰을 저장하고 로그아웃해도 남는다
		return nil, fmt.Errorf("git은 호스트 이름에 밑줄이 있는 서버(%s)에 자격 증명을 따로 걸지 못합니다. 밑줄이 없는 이름이나 IP 주소로 다시 로그인하세요", u.Host)
	}
	path := strings.TrimRight(u.Path, "/")
	forms := api.HostForms(u.Hostname())
	if path != "" {
		forms = forms[:1]
	}
	var keys []string
	for _, host := range forms {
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

func gitFile() (string, error) {
	dir, err := config.Dir()
	if err != nil {
		return "", err
	}
	// git은 상대 경로를 그 줄이 든 설정 파일의 폴더에서 찾는다
	return filepath.Abs(filepath.Join(dir, "gitconfig"))
}

// gitLine은 전역 설정의 한 줄이다.
type gitLine struct{ name, value string }

// globalLines는 전역 설정에서 자격 증명과 다른 파일을 가리키는 줄을 적힌 순서대로 읽는다. git이나 전역 설정이 없으면 비어 있다.
func globalLines() ([]gitLine, error) {
	out, err := exec.Command("git", "config", "--global", "--null", "--get-regexp", `^(credential|include|includeif)\.`).Output()
	if errors.Is(err, exec.ErrNotFound) || isGitExit(err, 1) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("git의 전역 설정을 읽을 수 없습니다: %w", err)
	}
	var lines []gitLine
	for _, entry := range strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		name, value, _ := strings.Cut(entry, "\n")
		lines = append(lines, gitLine{name, value})
	}
	return lines, nil
}

// unsetGit은 전역 설정에서 값이 value인 줄을 지운다. 없으면 아무 일도 하지 않는다.
func unsetGit(name, value string) error {
	if err := runGit("config", "--global", "--unset-all", name, "^"+regexp.QuoteMeta(value)+"$"); err != nil && !isGitExit(err, 5) {
		return err
	}
	return nil
}

// writeGitFile은 cfg에서 git을 켠 서버로 gitFile을 다시 만든다. 켠 서버가 없으면 지우고 거짓을 돌려준다.
func writeGitFile(cfg *config.Config, file string) (enabled bool, err error) {
	exe, err := os.Executable()
	if err != nil {
		exe = "yona"
	}
	helper := shellQuote(exe) + " auth git-credential"
	if dir := os.Getenv(config.ConfigDirEnvVar); dir != "" { // 이 변수가 없는 곳(편집기 등)에서 부른 git도 같은 폴더를 읽게 한다
		if dir, err = filepath.Abs(dir); err != nil {
			return false, err
		}
		helper = config.ConfigDirEnvVar + "=" + shellQuote(dir) + " " + helper
	}
	var b strings.Builder
	b.WriteString("# yona-cli가 만드는 파일이다. 로그인하고 로그아웃할 때마다 다시 쓴다.\n")
	for _, server := range slices.Sorted(maps.Keys(cfg.Hosts)) {
		keys, err := credentialKeys(server)
		if err != nil || !cfg.Hosts[server].Git {
			continue
		}
		enabled = true
		for _, key := range keys {
			// 빈 값은 앞에 걸린 다른 도우미(운영체제 키체인 등)를 이 서버에서만 끊는다. useHttpPath는 한 호스트의 서버들을 가리도록
			// 저장소의 경로도 알려 주게 한다
			fmt.Fprintf(&b, "[credential %s]\n\thelper = \n\thelper = %s\n\tuseHttpPath = true\n", gitQuote(key), gitQuote("!"+helper))
		}
	}
	if enabled {
		return true, config.ReplaceFile(file, []byte(b.String()), func(mode os.FileMode) os.FileMode { return mode })
	}
	if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
		return false, err
	}
	return false, nil
}

// syncGit은 gitFile을 다시 만들고 전역 설정의 맨 끝이 그것을 가리키게 한다. 무엇이 바뀌었는지 묻지 않으므로 몇 번을 불러도
// 결과가 같다.
func syncGit(cfg *config.Config) error {
	file, err := gitFile()
	if err != nil {
		return err
	}
	enabled, err := writeGitFile(cfg, file)
	if err != nil {
		return err
	}
	lines, err := globalLines()
	if err != nil {
		return err
	}
	ours := gitLine{"include.path", file}
	if enabled && slices.Index(lines, ours) == len(lines)-1 && len(lines) > 0 {
		return nil
	}
	if slices.Contains(lines, ours) {
		if err := unsetGit(ours.name, ours.value); err != nil {
			return err
		}
	}
	if !enabled {
		return nil
	}
	// 우리 줄 뒤에 다른 도우미가 있으면 git이 토큰을 그 도우미에도 저장해 로그아웃해도 남는다. `--add include.path`는 이미 있는
	// include 구역에 넣으므로, 새 이름으로 맨 끝에 구역을 만든 뒤 이름을 바꾼다
	const section = "yona-cli-include"
	if err := runGit("config", "--global", "--add", section+".path", file); err != nil {
		return err
	}
	return runGit("config", "--global", "--rename-section", section, "include")
}

// gitQuote는 git 설정 파일에 적는 값이다.
func gitQuote(value string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value) + `"`
}

// oldHelper는 전의 판(v0.1.1까지)이 전역 설정에 직접 넣은 도우미이다. gh와 glab도 같은 이름의 명령을 도우미로 쓰므로 프로그램의
// 이름까지 본다.
var oldHelper = regexp.MustCompile(`(?i)[/\\!']yona(\.exe)?'? auth git-credential$`)

// oldKeys는 전의 판이 전역 설정에 넣은 줄의 이름(credential.<서버>.helper)과 값들이다.
func oldKeys() (map[string][]string, error) {
	lines, err := globalLines()
	keys := map[string][]string{}
	for _, line := range lines {
		if strings.HasPrefix(line.name, "credential.") && strings.HasSuffix(line.name, ".helper") {
			keys[line.name] = append(keys[line.name], line.value)
		}
	}
	maps.DeleteFunc(keys, func(_ string, values []string) bool { return !slices.ContainsFunc(values, oldHelper.MatchString) })
	return keys, err
}

// oldServer는 전의 판이 건 키가 가리키는 서버이다.
func oldServer(name string) string {
	return config.CleanAddress(strings.TrimSuffix(strings.TrimPrefix(name, "credential."), ".helper"))
}

// removeOldKeys는 전의 판이 넣은 줄을 거둔다.
func removeOldKeys(keys map[string][]string) error {
	for _, name := range slices.Sorted(maps.Keys(keys)) {
		others := slices.ContainsFunc(keys[name], func(v string) bool { return v != "" && !oldHelper.MatchString(v) })
		if !others {
			if err := unsetGit(strings.TrimSuffix(name, "helper")+"useHttpPath", "true"); err != nil {
				return err
			}
		}
		for _, value := range keys[name] {
			if value == "" || oldHelper.MatchString(value) {
				if err := unsetGit(name, value); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// updateGit은 저장된 설정을 change로 고쳐 저장하고 git에 반영한다. 전의 판의 줄이 맡던 서버는 켠 것으로 저장하고 그 줄을
// 지운다. gitErr는 저장은 되었지만 git에 반영하지 못한
// 까닭이다.
func updateGit(change func(cfg *config.Config) error) (gitErr, err error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	old, oldErr := oldKeys()
	for name := range old {
		for server, host := range cfg.Hosts {
			if key := oldServer(name); server == key || strings.HasPrefix(server, key+"/") {
				host.Git = true
				cfg.Hosts[server] = host
			}
		}
	}
	if err := change(cfg); err != nil {
		return nil, err
	}
	if err := config.Save(cfg); err != nil {
		return nil, err
	}
	if err := errors.Join(oldErr, syncGit(cfg)); err != nil {
		return err, nil
	}
	return removeOldKeys(old), nil
}

// enableGit은 server에서 git을 켠다. 걸 수 없는 서버이면 까닭을 돌려준다.
func enableGit(cfg *config.Config, server string) error {
	if _, err := credentialKeys(server); err != nil {
		return err
	}
	host := cfg.Hosts[server]
	host.Git = true
	cfg.Hosts[server] = host
	return nil
}

// shellQuote는 경로를 작은따옴표로 감싼다(Git은 "!" 도우미를 셸로 실행한다).
func shellQuote(path string) string {
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

func runGit(args ...string) error {
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return fmt.Errorf("git이 설치되어 있지 않습니다")
		}
		if said := strings.TrimSpace(string(out)); said != "" {
			return fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, said)
		}
		return fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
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
				host := cfg.Hosts[cred.Server]
				host.User = user.LoginID
				cfg.Hosts[cred.Server] = host
				if err := config.Save(cfg); err != nil { // 저장하지 못해도 git에는 답한다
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
