package cmd

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yona-projects/yona-cli/internal/api"
	"github.com/yona-projects/yona-cli/internal/config"
)

// newAdminCmd는 관리자 운영 명령을 묶는다: 사이트 백업(`/admin/export`, `/admin/import`, 사이트
// 관리자 전용), 프로젝트 웹훅(`$P/hooks`), 프로젝트 구성원(`$P/members`).
func newAdminCmd(ctx *cmdContext) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "admin",
		Short: "관리자 운영 명령 (backup/webhook/permission)",
	}
	cmd.AddCommand(newAdminBackupCmd(ctx))
	cmd.AddCommand(newAdminWebhookCmd(ctx))
	cmd.AddCommand(newAdminPermissionCmd(ctx))
	return cmd
}

func newAdminBackupCmd(ctx *cmdContext) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "backup",
		Short: "사이트 전체 데이터 백업 다운로드/복원 (사이트 매니저 전용)",
	}
	cmd.AddCommand(newAdminBackupExportCmd(ctx))
	cmd.AddCommand(newAdminBackupImportCmd(ctx))
	return cmd
}

func newAdminBackupExportCmd(ctx *cmdContext) *cobra.Command {
	var output string
	cmd := &cobra.Command{
		Use:   "export",
		Short: "GET /admin/export로 전체 데이터 백업 JSON을 내려받는다",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			if output != "" && output != "-" {
				if err := config.CheckTarget(output); err != nil {
					return fmt.Errorf("백업 파일을 쓸 수 없습니다(%s): %w", output, err)
				}
			}
			data, err := client.ExportBackup(cmd.Context())
			if err != nil {
				return err
			}
			if output == "" || output == "-" {
				return writeRaw(cmd, data)
			}
			if err := config.ReplaceFile(output, data, backupMode); err != nil {
				return fmt.Errorf("백업 파일을 쓸 수 없습니다(%s): %w", output, err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "백업을 %s에 저장했습니다 (%d bytes).\n", output, len(data))
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "저장할 파일 경로 (생략 시 표준출력)")
	return cmd
}

// backupMode는 있던 백업 파일 위에 쓸 때의 권한이다. 그룹이 함께 고치는 파일이면 그룹의 권한을 남기고, 아니면 주인만 읽는다.
func backupMode(existing os.FileMode) os.FileMode {
	if existing&0o020 != 0 {
		return existing &^ 0o007
	}
	return 0o600
}

func newAdminBackupImportCmd(ctx *cmdContext) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:         "import <file>",
		Annotations: map[string]string{pathArgsAnnotation: "true"},
		Short:       "POST /admin/import로 백업 파일을 업로드해 전체 데이터를 복원한다",
		Long: "사이트 관리자이면서 토큰에 site_admin 범위가 있어야 한다. 기본 로그인은 이 범위를 요청하지 않는다(README의 yona admin). " +
			"주의: 서버의 모든 테이블을 업로드한 백업으로 완전히 교체한다(부분 복원이 아님).",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !yes {
				server, err := config.ResolveServer(*ctx.server)
				if err != nil {
					return err
				}
				return fmt.Errorf("%s의 모든 데이터를 백업으로 바꿉니다. 되돌릴 수 없습니다. 정말 복원하려면 --yes를 지정하세요", server)
			}
			file, err := os.Open(args[0])
			if err != nil {
				return fmt.Errorf("백업 파일을 열 수 없습니다(%s): %w", args[0], err)
			}
			defer file.Close()

			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			result, err := client.ImportBackup(cmd.Context(), "backup.json", file)
			if err != nil {
				var apiErr *api.APIError
				if errors.As(err, &apiErr) && apiErr.StatusCode < 500 {
					return err // 아무것도 바꾸기 전에 거절했다
				}
				var unsent *api.UnsentError
				var redirect *api.RedirectError
				if errors.As(err, &unsent) || errors.As(err, &redirect) {
					return err // 서버에 보내지 못했거나 다른 주소로 넘겨졌다
				}
				return fmt.Errorf("%w. 데이터가 일부만 바뀌었을 수 있으니 사이트를 확인하고 다시 복원하세요", err)
			}
			// 서버는 테이블마다 비운 것을 확정한 뒤 채운다. 채우다 되돌린 테이블은 비어 있고, 비우지 못한 테이블은 옛 데이터가
			// 남아 있다. 응답은 둘을 가리지 않는다.
			var problems []string
			if result.Aborted {
				problems = append(problems, "백업 파일이 깨져 끝까지 읽지 못했습니다")
			}
			if len(result.Failed) > 0 {
				problems = append(problems, "다음 테이블은 가져오지 못해 비어 있거나 옛 데이터가 남아 있습니다: "+strings.Join(result.Failed, ", "))
			}
			if result.Aborted {
				problems = append(problems, "가져온 테이블에도 여기에도 없는 테이블은 옛 데이터 그대로입니다")
			}
			if len(problems) > 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "가져온 테이블: %s\n", strings.Join(result.Imported, ", "))
				return fmt.Errorf("%s. 올바른 백업으로 다시 복원하세요", strings.Join(problems, ". "))
			}
			if len(result.Imported) == 0 {
				return fmt.Errorf("가져온 테이블이 없습니다. Yona의 백업 파일인지 확인하세요")
			}
			fmt.Fprintf(cmd.OutOrStdout(), "백업을 복원했습니다 (테이블 %d개).\n", len(result.Imported))
			return nil
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "확인 없이 복원을 진행한다 (필수)")
	return cmd
}

func newAdminWebhookCmd(ctx *cmdContext) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "webhook",
		Short: "프로젝트 웹훅 생성/삭제/조회",
	}
	cmd.AddCommand(newAdminWebhookCreateCmd(ctx))
	cmd.AddCommand(newAdminWebhookDeleteCmd(ctx))
	cmd.AddCommand(newAdminWebhookListCmd(ctx))
	return cmd
}

func newAdminWebhookCreateCmd(ctx *cmdContext) *cobra.Command {
	var repo, payloadURL, secret, webhookType string
	var gitPush bool
	cmd := &cobra.Command{
		Use:   "create",
		Short: "웹훅을 생성한다",
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := parseRepo(repo)
			if err != nil {
				return err
			}
			if payloadURL == "" {
				return fmt.Errorf("--url은 필수입니다")
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			req := api.CreateWebhookRequest{PayloadURL: payloadURL, Secret: secret, WebhookType: webhookType}
			// --git-push를 주지 않으면 보내지 않아 서버 기본값(JSON 형식만 푸시 이벤트를 켠다)을 따른다.
			if cmd.Flags().Changed("git-push") {
				req.GitPush = &gitPush
			}
			hook, err := client.CreateWebhook(cmd.Context(), owner, project, req)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "웹훅 #%d을(를) 생성했습니다.\n", hook.ID)
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (필수)`)
	cmd.Flags().StringVar(&payloadURL, "url", "", "Payload URL (필수)")
	cmd.Flags().StringVar(&secret, "secret", "", "비밀 값(secret, 250자까지)")
	cmd.Flags().BoolVar(&gitPush, "git-push", false, "git push 이벤트에도 발송할지 여부")
	cmd.Flags().StringVar(&webhookType, "type", "SIMPLE", "웹훅 형식 (SIMPLE, DETAIL_SLACK, DETAIL_HANGOUT_CHAT, JSON)")
	_ = cmd.MarkFlagRequired("repo")
	_ = cmd.MarkFlagRequired("url")
	return cmd
}

func newAdminWebhookDeleteCmd(ctx *cmdContext) *cobra.Command {
	var repo string
	cmd := &cobra.Command{
		Use:   "delete <id>",
		Short: "웹훅을 삭제한다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := parseRepo(repo)
			if err != nil {
				return err
			}
			id, err := parseNumberArg(args[0])
			if err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			if err := client.DeleteWebhook(cmd.Context(), owner, project, id); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "웹훅을 삭제했습니다.")
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (필수)`)
	_ = cmd.MarkFlagRequired("repo")
	return cmd
}

// newAdminWebhookListCmd는 `GET $P/hooks`를 호출한다. 비밀 값은 응답에 없고 hasSecret만 있다.
func newAdminWebhookListCmd(ctx *cmdContext) *cobra.Command {
	var repo, jsonFields string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "프로젝트 웹훅 목록을 조회한다",
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := parseRepo(repo)
			if err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			webhooks, err := client.ListWebhooks(cmd.Context(), owner, project)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, webhooks, jsonFields)
			}
			if len(webhooks) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "웹훅이 없습니다.")
				return nil
			}
			for _, wh := range webhooks {
				fmt.Fprintf(cmd.OutOrStdout(), "#%d\t%s\t%s\n", wh.ID, oneLine(wh.PayloadURL), wh.WebhookType)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (필수)`)
	jsonFlag(cmd, &jsonFields, "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json id,payloadUrl)")
	jsonNames(cmd, api.Webhook{})
	_ = cmd.MarkFlagRequired("repo")
	return cmd
}

func newAdminPermissionCmd(ctx *cmdContext) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "permission",
		Short: "프로젝트 구성원 추가/역할 변경/제거/조회",
	}
	cmd.AddCommand(newAdminPermissionAddCmd(ctx))
	cmd.AddCommand(newAdminPermissionUpdateRoleCmd(ctx))
	cmd.AddCommand(newAdminPermissionRemoveCmd(ctx))
	cmd.AddCommand(newAdminPermissionListCmd(ctx))
	return cmd
}

// validMemberRole은 서버가 받는 프로젝트 구성원 역할(`manager`, `member`)인지 확인한다.
func validMemberRole(role string) error {
	if role != api.RoleManager && role != api.RoleMember {
		return fmt.Errorf("역할은 %s 또는 %s여야 합니다 (입력값: %q)", api.RoleManager, api.RoleMember, role)
	}
	return nil
}

// newAdminPermissionAddCmd는 `POST $P/members`로 구성원을 더한다. 사용자는 숫자 번호가 아니라
// 로그인 ID로 가리키며 역할을 생략하면 서버 기본값인 member이다. 이미 구성원이면 409이다.
func newAdminPermissionAddCmd(ctx *cmdContext) *cobra.Command {
	var repo, role string
	cmd := &cobra.Command{
		Use:   "add <loginId>",
		Short: "프로젝트 구성원을 추가한다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := parseRepo(repo)
			if err != nil {
				return err
			}
			if role != "" {
				if err := validMemberRole(role); err != nil {
					return err
				}
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			member, err := client.AddProjectMember(cmd.Context(), owner, project, args[0], role)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s님을 추가했습니다(역할: %s).\n", member.LoginID, member.Role)
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (필수)`)
	cmd.Flags().StringVar(&role, "role", "", "역할 (manager 또는 member, 생략 시 member)")
	_ = cmd.MarkFlagRequired("repo")
	return cmd
}

// newAdminPermissionUpdateRoleCmd는 `PATCH $P/members/{loginId}`로 구성원의 역할을 manager와
// member 사이에서 바꾼다.
func newAdminPermissionUpdateRoleCmd(ctx *cmdContext) *cobra.Command {
	var repo string
	cmd := &cobra.Command{
		Use:   "update-role <loginId> <manager|member>",
		Short: "프로젝트 구성원의 역할을 변경한다",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := parseRepo(repo)
			if err != nil {
				return err
			}
			if err := validMemberRole(args[1]); err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			if _, err := client.UpdateProjectMemberRole(cmd.Context(), owner, project, args[0], args[1]); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "역할을 변경했습니다.")
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (필수)`)
	_ = cmd.MarkFlagRequired("repo")
	return cmd
}

// newAdminPermissionRemoveCmd는 `DELETE $P/members/{loginId}`로 구성원을 뺀다. 소유자는 내보낼 수
// 없다(403).
func newAdminPermissionRemoveCmd(ctx *cmdContext) *cobra.Command {
	var repo string
	cmd := &cobra.Command{
		Use:   "remove <loginId>",
		Short: "프로젝트 구성원을 제거한다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := parseRepo(repo)
			if err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			if err := client.RemoveProjectMember(cmd.Context(), owner, project, args[0]); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "멤버를 제거했습니다.")
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (필수)`)
	_ = cmd.MarkFlagRequired("repo")
	return cmd
}

// newAdminPermissionListCmd는 `GET $P/members`로 구성원과 역할을 보여 준다.
func newAdminPermissionListCmd(ctx *cmdContext) *cobra.Command {
	var repo, jsonFields string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "프로젝트 구성원과 역할을 조회한다",
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := parseRepo(repo)
			if err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			members, err := client.ListProjectMembers(cmd.Context(), owner, project)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, members, jsonFields)
			}
			if len(members) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "멤버가 없습니다.")
				return nil
			}
			for _, m := range members {
				fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\t%s\n", m.LoginID, oneLine(m.Name), m.Role)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (필수)`)
	jsonFlag(cmd, &jsonFields, "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json loginId,role)")
	jsonNames(cmd, api.ProjectMember{})
	_ = cmd.MarkFlagRequired("repo")
	return cmd
}
