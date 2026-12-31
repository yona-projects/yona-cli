package cmd

import (
	"bufio"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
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
			for _, server := range servers {
				if err := setupGitCredential(server); err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "✓ %s 에 Git 자격 증명 도우미를 설정했습니다.\n", server)
			}
			return nil
		},
	}
}

// credentialKey는 서버 URL에서 Git 설정 키의 URL 부분(스킴://호스트[:포트])만 뽑는다. Git이 자격 증명 도우미를
// 고를 때 이 URL과 요청 주소를 대조하므로 경로(컨텍스트 경로)는 뺀다.
func credentialKey(server string) (string, error) {
	u, err := url.Parse(server)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("서버 URL을 해석할 수 없습니다: %s", server)
	}
	return u.Scheme + "://" + u.Host, nil
}

// ownHelper는 이 CLI의 도우미인 값을 찾는 정규식이다.
const ownHelper = " auth git-credential$"

// needsSharedHelper는 주소로 거는 설정을 쓸 수 없는 서버이면 참이다. git은 호스트 이름의 밑줄을 %5F로 바꾸어 견주므로
// 맞지 않는다. 그런 서버에는 모든 주소에 쓰는 도우미를 더한다. 도우미는 로그인한 서버가 아니면 답하지 않는다.
func needsSharedHelper(server string) bool {
	u, err := url.Parse(server)
	return err == nil && strings.Contains(u.Host, "_")
}

// unsetGit은 전역 설정의 값을 지운다. 없으면 아무 일도 하지 않는다.
func unsetGit(args ...string) error {
	if err := runGit(append([]string{"config", "--global", "--unset-all"}, args...)...); err != nil && !isGitExit(err, 5) {
		return err
	}
	return nil
}

// setupGitCredential은 Git 전역 설정에 "credential.<서버>.helper"를 둔다. 첫 줄은 빈 값으로 이미 걸린 다른
// 도우미(운영체제 키체인 등)를 끊고, 둘째 줄이 이 CLI의 도우미다. 여러 번 실행해도 두 줄만 남는다.
// 한 호스트의 서버들을 하위 경로로 가리도록 Git이 저장소의 경로도 알려 주게 한다(useHttpPath).
func setupGitCredential(server string) error {
	key, err := credentialKey(server)
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		exe = "yona"
	}
	helper := "!" + shellQuote(exe) + " auth git-credential"
	if needsSharedHelper(server) {
		if err := unsetGit("credential.helper", ownHelper); err != nil {
			return err
		}
		return runGit("config", "--global", "--add", "credential.helper", helper)
	}
	name := "credential." + key + ".helper"
	if err := unsetGit(name); err != nil {
		return err
	}
	if err := runGit("config", "--global", "--add", name, ""); err != nil {
		return err
	}
	if err := runGit("config", "--global", "--add", name, helper); err != nil {
		return err
	}
	return runGit("config", "--global", "credential."+key+".useHttpPath", "true")
}

// removeGitCredential은 로그아웃한 서버에 [setupGitCredential]이 둔 설정을 거둔다. 남겨 두면 빈 도우미 줄이 다른 도우미를
// 끊어, git이 부를 때마다 비밀번호를 묻는다. 같은 호스트의 다른 서버가 cfg에 있거나 도우미가 이 CLI의 것이 아니면 둔다.
func removeGitCredential(server string, cfg *config.Config) error {
	key, err := credentialKey(server)
	if err != nil {
		return err
	}
	if needsSharedHelper(server) {
		for other := range cfg.Hosts {
			if needsSharedHelper(other) {
				return nil
			}
		}
		return unsetGit("credential.helper", ownHelper)
	}
	for other := range cfg.Hosts {
		if same, err := credentialKey(other); err == nil && strings.EqualFold(same, key) {
			return nil
		}
	}
	name := "credential." + key + ".helper"
	helpers, err := exec.Command("git", "config", "--global", "--get-all", name).Output()
	if err != nil || !strings.Contains(string(helpers), " auth git-credential") {
		return nil // git이 없거나 설정하지 않았다
	}
	for _, setting := range []string{name, "credential." + key + ".useHttpPath"} {
		if err := unsetGit(setting); err != nil {
			return err
		}
	}
	return nil
}

// shellQuote는 경로를 작은따옴표로 감싼다(Git은 "!" 도우미를 셸로 실행한다).
func shellQuote(path string) string {
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}

func runGit(args ...string) error {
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
