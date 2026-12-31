package cmd

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yona-projects/yona-cli/internal/api"
	"github.com/yona-projects/yona-cli/internal/config"
	"github.com/yona-projects/yona-cli/internal/weburl"
)

func newProjectCmd(ctx *cmdContext) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "project",
		Short: "프로젝트(저장소) 조회/생성/수정/삭제/fork",
	}
	cmd.AddCommand(newProjectListCmd(ctx))
	cmd.AddCommand(newProjectViewCmd(ctx))
	cmd.AddCommand(newProjectCreateCmd(ctx))
	cmd.AddCommand(newProjectForkCmd(ctx))
	cmd.AddCommand(newProjectEditCmd(ctx))
	cmd.AddCommand(newProjectDeleteCmd(ctx))
	return cmd
}

func newProjectListCmd(ctx *cmdContext) *cobra.Command {
	var jsonFields string
	var limit int
	cmd := &cobra.Command{
		Use:   "list <owner>",
		Short: "owner 아래의 프로젝트 목록을 조회한다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner := args[0]
			if err := checkOrganization(owner); err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			projects, err := client.ListProjects(cmd.Context(), owner)
			if err != nil {
				return err
			}
			if len(projects) == 0 && client.OwnerMissing(cmd.Context(), owner) {
				return fmt.Errorf("%q(이)라는 조직이나 사용자를 찾을 수 없습니다", owner)
			}
			hidden := warnAboutScope(cmd, client)
			// 서버 GET /owners/{owner}/projects는 쪽 나누기가 없어(전체 반환)
			// -L/--limit은 클라이언트 사이드 슬라이싱으로 처리한다.
			if limit > 0 && limit < len(projects) {
				fmt.Fprintf(cmd.ErrOrStderr(), "모두 %d개 가운데 %d개입니다. --limit을 늘리면 더 봅니다.\n", len(projects), limit)
				projects = projects[:limit]
			}
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, projects, jsonFields)
			}
			if len(projects) == 0 && hidden {
				fmt.Fprintln(cmd.OutOrStdout(), "토큰의 범위로 볼 수 있는 프로젝트가 없습니다.")
				return nil
			}
			if len(projects) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "프로젝트가 없습니다.")
				return nil
			}
			for _, p := range projects {
				fmt.Fprintf(cmd.OutOrStdout(), "%s/%s\t%s\n", p.Owner, p.Name, p.Scope)
			}
			return nil
		},
	}
	cmd.Flags().IntVarP(&limit, "limit", "L", 0, "가져올 최대 개수 (클라이언트 사이드 슬라이싱, 생략 시 전체)")
	jsonFlag(cmd, &jsonFields, "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json owner,name,scope)")
	jsonNames(cmd, api.Project{})
	return cmd
}

// 서버 API(GET /owners/{owner}/projects/{projectName})는 소유자와 프로젝트 이름이 모두
// 필요하다. gh CLI의 "-R owner/repo" 관례를 따라 <owner/project> 형식의 단일 인자로 받는다.
func newProjectViewCmd(ctx *cmdContext) *cobra.Command {
	var jsonFields string
	var web bool
	cmd := &cobra.Command{
		Use:   "view <owner/project>",
		Short: "프로젝트 하나를 조회한다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := parseRepo(args[0])
			if err != nil {
				return err
			}
			if web {
				if err := rejectWithWeb(cmd); err != nil {
					return err
				}
				server, err := config.ResolveServer(*ctx.server)
				if err != nil {
					return err
				}
				return openWeb(cmd, weburl.Project(server, owner, project))
			}

			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			p, err := client.GetProject(cmd.Context(), owner, project)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, p, jsonFields)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s/%s (id=%d)\nVCS: %s\n범위: %s\n\n%s\n", p.Owner, p.Name, p.ID, p.VCS, p.Scope, bodyText(cmd, p.Overview))
			return nil
		},
	}
	jsonFlag(cmd, &jsonFields, "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json owner,name,scope)")
	jsonNames(cmd, api.Project{})
	cmd.Flags().BoolVar(&web, "web", false, "API 호출 대신 프로젝트 홈 웹 페이지를 브라우저로 연다")
	return cmd
}

// newProjectCreateCmd는 "gh repo create" 대응이다. 소유자가 로그인한 본인이면
// `POST /user/projects`, 아니면 조직으로 보고 `POST /orgs/{org}/projects`를 부른다(조직 관리자만
// 가능). 본인 여부는 `GET /user`의 로그인 ID와 비교해 정한다. 공개 범위와 저장소 종류는 생략하면
// 서버가 사이트 설정의 기본값을 쓰므로 플래그 기본값을 두지 않는다.
func newProjectCreateCmd(ctx *cmdContext) *cobra.Command {
	var overview, scope, vcs string
	cmd := &cobra.Command{
		Use:   "create <owner/name>",
		Short: "새 프로젝트를 만든다 (owner가 본인이면 내 계정에, 아니면 그 조직에)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, name, err := parseRepo(args[0])
			if err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			me, err := client.GetCurrentUser(cmd.Context())
			if err != nil {
				return err
			}
			req := api.CreateProjectRequest{Name: name, Description: overview, Scope: scope, VCS: vcs}
			var p *api.Project
			if strings.EqualFold(owner, me.LoginID) { // 서버는 소유자의 대소문자를 가리지 않는다
				p, err = client.CreateUserProject(cmd.Context(), req)
			} else {
				p, err = client.CreateOrgProject(cmd.Context(), owner, req)
			}
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "프로젝트 %s/%s 생성됨 (id=%d)\n", p.Owner, p.Name, p.ID)
			return nil
		},
	}
	cmd.Flags().StringVar(&overview, "overview", "", "프로젝트 설명")
	cmd.Flags().StringVar(&scope, "scope", "", "공개 범위 (PUBLIC, PROTECTED, PRIVATE, 생략 시 사이트 설정의 기본값)")
	cmd.Flags().StringVar(&vcs, "vcs", "", "버전관리시스템 (GIT, Subversion, Mercurial, 생략 시 GIT)")
	return cmd
}

// newProjectForkCmd는 "gh repo fork" 대응이며 `POST $P/forks`를 감싼다. gh의 --org처럼
// --to-owner로 조직을 지정할 수 있고, 서버가 본인이 관리하는 조직인지 검사한다(아니면 403).
func newProjectForkCmd(ctx *cmdContext) *cobra.Command {
	var toOwner, toName string
	cmd := &cobra.Command{
		Use:   "fork <owner/project>",
		Short: "프로젝트를 자신의 계정(또는 --to-owner로 지정한 조직) 아래로 fork한다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := parseRepo(args[0])
			if err != nil {
				return err
			}
			if toOwner != "" {
				if err := checkOrganization(toOwner); err != nil {
					return err
				}
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			forked, err := client.ForkProject(cmd.Context(), owner, project, api.ForkProjectRequest{
				Owner: toOwner,
				Name:  toName,
			})
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s/%s을(를) %s/%s(으)로 fork했습니다.\n", owner, project, forked.Owner, forked.Name)
			return nil
		},
	}
	cmd.Flags().StringVar(&toOwner, "to-owner", "", "fork 목적지 계정/조직 이름 (기본값: 본인 계정, 본인이 관리하는 조직만 지정 가능)")
	cmd.Flags().StringVar(&toName, "to-name", "", "fork된 프로젝트 이름 (기본값: 소유자에게 비어 있는 이름)")
	return cmd
}

// newProjectEditCmd는 "gh repo edit" 대응이며 `PATCH $P`를 감싼다. 서버가 보낸 항목만 바꾸므로
// 플래그로 지정한 항목만 보낸다(읽고-고쳐-쓰기가 필요 없다). 프로젝트 관리자, 조직 관리자,
// 사이트 관리자만 할 수 있다.
func newProjectEditCmd(ctx *cmdContext) *cobra.Command {
	var name, overview, scope, defaultBranch string
	cmd := &cobra.Command{
		Use:   "edit <owner/project>",
		Short: "프로젝트 설정을 수정한다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := parseRepo(args[0])
			if err != nil {
				return err
			}
			req := api.UpdateProjectRequest{}
			if cmd.Flags().Changed("name") {
				req.Name = &name
			}
			if cmd.Flags().Changed("overview") {
				req.Description = &overview
			}
			if cmd.Flags().Changed("scope") {
				req.Scope = &scope
			}
			if cmd.Flags().Changed("default-branch") {
				req.DefaultBranch = &defaultBranch
			}
			if req.Name == nil && req.Description == nil && req.Scope == nil && req.DefaultBranch == nil {
				return fmt.Errorf("--name, --overview, --scope, --default-branch 중 하나는 지정해야 합니다")
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			updated, err := client.UpdateProject(cmd.Context(), owner, project, req)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s/%s 설정을 수정했습니다.\n", updated.Owner, updated.Name)
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "새 프로젝트 이름(개명)")
	cmd.Flags().StringVar(&overview, "overview", "", "새 설명 (빈 값을 주면 설명을 비운다)")
	cmd.Flags().StringVar(&scope, "scope", "", "새 공개 범위 (PUBLIC, PROTECTED, PRIVATE)")
	cmd.Flags().StringVar(&defaultBranch, "default-branch", "", "새 기본 브랜치")
	return cmd
}

// newProjectDeleteCmd는 "gh repo delete" 대응이며 `DELETE $P`를 감싼다. 저장소와 이슈 등
// 속한 것을 모두 지우는 되돌릴 수 없는 작업이라 --yes로 명시적 확인을 요구한다.
func newProjectDeleteCmd(ctx *cmdContext) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "delete <owner/project>",
		Short: "프로젝트를 삭제한다 (되돌릴 수 없음)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := parseRepo(args[0])
			if err != nil {
				return err
			}
			if !yes {
				return fmt.Errorf("되돌릴 수 없는 작업입니다 — 정말 삭제하려면 --yes를 지정하세요")
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			if err := client.DeleteProject(cmd.Context(), owner, project); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s/%s을(를) 삭제했습니다.\n", owner, project)
			return nil
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "확인 없이 삭제를 진행한다 (필수)")
	return cmd
}
