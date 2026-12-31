package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/yona-projects/yona-cli/internal/api"
	"github.com/yona-projects/yona-cli/internal/config"
	"github.com/yona-projects/yona-cli/internal/gitutil"
)

func newAuthCmd(ctx *cmdContext) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "auth",
		Short: "yona 서버 인증 관리 (login/logout/status/token/setup-git)",
	}
	cmd.AddCommand(newAuthLoginCmd(ctx))
	cmd.AddCommand(newAuthLogoutCmd(ctx))
	cmd.AddCommand(newAuthStatusCmd(ctx))
	cmd.AddCommand(newAuthTokenCmd(ctx))
	cmd.AddCommand(newAuthSetupGitCmd(ctx))
	cmd.AddCommand(newAuthGitCredentialCmd())
	return cmd
}

// 로그인은 GitHub CLI(gh auth login)와 같은 기기 인증(Device Flow, RFC 8628)이 기본이다. 서버에서 일회용
// 코드를 받아 보여 주면 사용자가 웹 브라우저에서 로그인해 코드를 승인하고, CLI는 그동안 기다렸다가 서버가
// 만든 개인용 API 토큰을 받아 저장한다. 비밀번호가 CLI를 거치지 않으며 토큰은 사용자 설정의 토큰 목록에서
// 언제든 폐기할 수 있다. 이미 발급받은 토큰이 있으면 --token(값을 직접) 또는 --with-token(표준입력)으로
// 같은 서버에 저장할 수 있다. 어느 쪽이든 토큰 주인의 로그인 ID를 서버에서 확인해 함께 저장한다 — Git HTTP
// 인증이 사용자 이름을 토큰 주인의 로그인 ID와 대조하기 때문이다.

// pollSleep은 기기 인증의 대기를 바꿔 끼우는 자리다(시험에서 건너뛴다).
var pollSleep = time.Sleep

// defaultOpenBrowser는 승인 주소를 기본 브라우저로 연다.
var defaultOpenBrowser = gitutil.OpenInBrowser

// openBrowser는 브라우저 열기를 바꿔 끼우는 자리다(시험에서 열지 않는다).
var openBrowser = defaultOpenBrowser

func newAuthLoginCmd(ctx *cmdContext) *cobra.Command {
	var tokenFlag, scopesFlag string
	var withToken, noBrowser, noGitSetup bool
	cmd := &cobra.Command{
		Use:   "login",
		Short: "yona 서버에 로그인한다 (기본: 브라우저 승인)",
		Long: "yona 서버에 로그인하고 개인용 API 토큰을 로컬 설정 파일에 저장한다. 새 파일은 본인만\n읽고(0600), 있던 파일이면 그룹에 준 권한은 그대로 둔다.\n" +
			"기본은 기기 인증이다. 화면에 나온 코드를 브라우저에서 승인하면 토큰이 발급된다.\n" +
			"이미 발급받은 토큰이 있으면 --token <값> 또는 --with-token(표준입력)으로 저장한다.\n" +
			"로그인하면 git clone/push가 저장된 토큰을 쓰도록 Git 자격 증명 도우미도 설정한다(--no-git-setup으로 생략).",
		RunE: func(cmd *cobra.Command, args []string) error {
			if tokenFlag != "" && withToken {
				return fmt.Errorf("--token과 --with-token은 함께 쓸 수 없습니다")
			}
			if cmd.Flags().Changed("scopes") && (tokenFlag != "" || withToken) {
				return fmt.Errorf("--scopes는 브라우저에서 승인할 때만 씁니다. --token이나 --with-token과 함께 쓸 수 없습니다")
			}
			server := *ctx.server
			if server == "" {
				value, err := config.Environment(config.ServerEnvVar)
				if err != nil {
					return err
				}
				server = value
			}
			// 설정 파일을 읽거나 쓸 수 없으면 토큰을 발급받아도 저장하지 못하므로 먼저 확인한다
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			if server == "" {
				server = cfg.CurrentHost // 다시 로그인하는 것이다
			}
			if server == "" {
				return fmt.Errorf("서버 URL이 필요합니다 — --server 플래그 또는 %s 환경변수를 지정하세요", config.ServerEnvVar)
			}
			server, err = config.RequireAddress(server)
			if err != nil {
				return err
			}
			if err := config.CheckWritable(); err != nil {
				return err
			}
			out := cmd.OutOrStdout()

			token := strings.TrimSpace(tokenFlag)
			if token == "" && withToken {
				line, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
				if err != nil && line == "" {
					return fmt.Errorf("표준입력에서 토큰을 읽을 수 없습니다: %w", err)
				}
				token = strings.TrimSpace(strings.TrimPrefix(line, "\ufeff")) // Windows의 편집기가 맨 앞에 표시를 넣기도 한다
				if token == "" {
					return fmt.Errorf("토큰이 비어 있습니다")
				}
			}
			issuedNow := token == ""
			if issuedNow {
				issued, err := deviceLogin(cmd, server, scopesFlag, noBrowser)
				if err != nil {
					return err
				}
				token = issued
			}

			// 넘겨지는 주소를 저장하면 읽기만 되고 바꾸는 요청은 모두 실패한다. 저장하기 전에 알린다.
			client := api.NewClient(server, token).RefusingRedirects()
			user, err := client.GetCurrentUser(cmd.Context())
			var apiErr *api.APIError
			switch {
			case err == nil:
			case errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusUnauthorized:
				return fmt.Errorf("토큰이 올바르지 않거나 만료되었습니다 (%s)", server)
			default:
				return fmt.Errorf("토큰 주인을 확인할 수 없습니다: %w", err)
			}

			cfg.SetHostUser(server, token, user.LoginID)
			if err := config.Save(cfg); err != nil {
				if issuedNow {
					return fmt.Errorf("토큰은 발급되었지만 저장하지 못했습니다. 고친 뒤 'yona auth login'을 다시 실행하세요: %w", err)
				}
				return err
			}
			fmt.Fprintf(out, "✓ %s 서버에 %s(으)로 로그인했습니다.\n", server, nameText(user.LoginID))
			tellEnvironment(cmd)

			if _, err := credentialKeys(server); err != nil && !noGitSetup {
				fmt.Fprintf(cmd.ErrOrStderr(), "! %v\n", err) // 나중에 설정해도 되지 않는 서버이다
			} else if !noGitSetup {
				gitErr, err := updateGit(func(cfg *config.Config) error { return enableGit(cfg, server) })
				if err := errors.Join(err, gitErr); err != nil {
					fmt.Fprintf(cmd.ErrOrStderr(), "! Git 자격 증명 도우미를 설정하지 못했습니다(%v). 나중에 'yona auth setup-git'으로 설정하세요.\n", err)
				} else {
					fmt.Fprintf(out, "✓ Git 자격 증명 도우미를 설정했습니다. 이제 git clone/push가 저장된 토큰을 씁니다.\n")
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&tokenFlag, "token", "", "이미 발급받은 토큰을 직접 지정한다(기기 인증을 건너뜀)")
	cmd.Flags().BoolVar(&withToken, "with-token", false, "표준입력 한 줄을 토큰으로 읽는다(기기 인증을 건너뜀)")
	cmd.Flags().StringVar(&scopesFlag, "scopes", "", "기기 인증에서 요청할 범위(쉼표나 공백으로 구분, 생략 시 서버 기본: 모든 일반 범위)")
	cmd.Flags().BoolVar(&noBrowser, "no-browser", false, "브라우저를 열지 않고 주소와 코드만 보여 준다")
	cmd.Flags().BoolVar(&noGitSetup, "no-git-setup", false, "Git 자격 증명 도우미를 설정하지 않는다")
	return cmd
}

// deviceLogin은 기기 인증을 진행해 발급된 토큰을 돌려준다.
func deviceLogin(cmd *cobra.Command, server, scopes string, noBrowser bool) (string, error) {
	out := cmd.OutOrStdout()
	scope := strings.Join(strings.FieldsFunc(scopes, func(r rune) bool { return r == ',' || r == ' ' }), " ")
	if scope == "" && cmd.Flags().Changed("scopes") {
		return "", fmt.Errorf("--scopes에 범위가 없습니다 (입력값: %q)", scopes)
	}
	code, err := api.RequestDeviceCode(cmd.Context(), server, deviceClientName(), scope)
	if err != nil {
		return "", err
	}
	fmt.Fprintf(out, "! 먼저 아래 일회용 코드를 복사하세요: %s\n", oneLine(code.UserCode))
	fmt.Fprintf(out, "  브라우저에서 아래 주소를 열어 로그인하고 코드를 승인하세요:\n  %s\n", oneLine(code.VerificationURIComplete))
	// 틀린 주소의 서버가 file: 같은 주소를 주면 브라우저가 아닌 것이 열릴 수 있다.
	address, err := url.Parse(code.VerificationURIComplete)
	if web := err == nil && (address.Scheme == "https" || address.Scheme == "http"); web && !noBrowser {
		if err := openBrowser(code.VerificationURIComplete); err != nil {
			fmt.Fprintf(out, "  (%v)\n", err)
		}
	}
	fmt.Fprintln(out, "  승인을 기다리는 중입니다...")
	token, err := api.PollDeviceToken(cmd.Context(), server, code, pollSleep)
	if err != nil {
		return "", err
	}
	if token.Scope == nil {
		return token.AccessToken, nil
	}
	granted := strings.Fields(strings.ReplaceAll(*token.Scope, ",", " "))
	missing := slices.DeleteFunc(strings.Fields(scope), func(asked string) bool { return slices.Contains(granted, asked) })
	if len(missing) > 0 { // 서버는 승인한 사람이 가질 수 없는 범위를 뺀다
		fmt.Fprintf(cmd.ErrOrStderr(), "! 요청한 범위 가운데 받지 못한 것이 있습니다: %s. 승인한 사람이 가질 수 있는 범위만 받습니다.\n", oneLine(strings.Join(missing, " ")))
	}
	return token.AccessToken, nil
}

// deviceClientName은 승인 화면과 토큰 이름에 쓰이는 기기 이름이다("yona-cli on <호스트 이름>").
func deviceClientName() string {
	if host, err := os.Hostname(); err == nil && host != "" {
		return "yona-cli on " + host
	}
	return "yona-cli"
}

func newAuthLogoutCmd(ctx *cmdContext) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "logout",
		Short: "저장된 로그인 정보를 삭제한다",
		RunE: func(cmd *cobra.Command, args []string) error {
			server, err := config.ResolveServer(*ctx.server)
			if err != nil {
				return err
			}
			gitErr, err := updateGit(func(cfg *config.Config) error {
				if _, ok := cfg.Hosts[server]; !ok {
					return fmt.Errorf("%s 서버에 로그인된 정보가 없습니다", server)
				}
				cfg.RemoveHost(server)
				return nil
			})
			if err != nil {
				return err
			}
			if gitErr != nil {
				fmt.Fprintf(cmd.ErrOrStderr(), "! Git 자격 증명 도우미의 설정을 거두지 못했습니다: %v\n", gitErr)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s 서버에서 로그아웃했습니다.\n", server)
			tellEnvironment(cmd)
			return nil
		},
	}
	return cmd
}

// newAuthStatusCmd는 저장된 로그인을 보이고, 다른 명령이 실제로 쓸 서버와 토큰([config.ResolveToken])에 `*`를 붙인다. 쓸 수 있는
// 것이 없으면 오류로 끝난다.
func newAuthStatusCmd(ctx *cmdContext) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "status",
		Short: "현재 로그인 상태를 표시한다",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			given, source := *ctx.token, "--token"
			if given == "" {
				source = config.TokenEnvVar
				if given, err = config.Environment(source); err != nil {
					return err
				}
			}
			used, token, unusable := config.ResolveToken(*ctx.server, *ctx.token)
			tellEnvironment(cmd)
			out := cmd.OutOrStdout()
			if given != "" && unusable == nil {
				fmt.Fprintf(out, "* %s (%s)\n    토큰: %s\n", used, source, maskToken(token))
			}
			for _, server := range slices.Sorted(maps.Keys(cfg.Hosts)) {
				if *ctx.server != "" && server != config.CleanAddress(*ctx.server) {
					continue
				}
				host, marker := cfg.Hosts[server], "  "
				if given == "" && unusable == nil && server == used {
					marker = "* "
				}
				fmt.Fprintf(out, "%s%s\n", marker, server)
				if host.User != "" {
					fmt.Fprintf(out, "    사용자: %s\n", nameText(host.User))
				}
				fmt.Fprintf(out, "    토큰: %s\n", maskToken(host.Token))
			}
			return unusable
		},
	}
	return cmd
}

// tellEnvironment는 저장된 로그인보다 먼저 쓰는 환경 변수가 있으면 알린다.
func tellEnvironment(cmd *cobra.Command) {
	for _, name := range []string{config.TokenEnvVar, config.ServerEnvVar} {
		option := map[string]string{config.TokenEnvVar: "token", config.ServerEnvVar: "server"}[name]
		// 전역 옵션이 환경 변수보다 먼저다. `auth login --token`은 저장할 토큰이라 여기에 들지 않는다
		// 로그인에 준 --server도 그 호출에만 듣는다. 다음 명령은 환경 변수를 먼저 쓴다
		overridden := cmd.InheritedFlags().Changed(option) && cmd.Name() != "login"
		if os.Getenv(name) != "" && !overridden {
			fmt.Fprintf(cmd.ErrOrStderr(), "! 환경 변수 %s의 값을 저장된 로그인보다 먼저 씁니다.\n", name)
		}
	}
}

func maskToken(token string) string {
	if len(token) <= 8 {
		return "********"
	}
	return token[:4] + strings.Repeat("*", len(token)-8) + token[len(token)-4:]
}
