package cmd

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/spf13/cobra"
	"github.com/yona-projects/yona-cli/internal/api"
)

// newOrgCmd는 "gh org" 대응이며 서버의 `/user/organizations`, `/orgs`, `/orgs/{org}`와
// `/owners/{org}/projects`를 감싼다.
func newOrgCmd(ctx *cmdContext) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "org",
		Short: "조직 목록/조회/생성/수정",
	}
	cmd.AddCommand(newOrgListCmd(ctx))
	cmd.AddCommand(newOrgViewCmd(ctx))
	cmd.AddCommand(newOrgCreateCmd(ctx))
	cmd.AddCommand(newOrgEditCmd(ctx))
	return cmd
}

// newOrgListCmd는 내가 속한 조직과 역할을 보여 준다. 서버에는 사이트 전체 조직 목록 REST가 없어
// 예전의 --filter, --page 플래그는 없앴다.
func newOrgListCmd(ctx *cmdContext) *cobra.Command {
	var jsonFields string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "내가 속한 조직 목록을 조회한다 (사이트 전체 조직 목록은 서버가 제공하지 않는다)",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			orgs, err := client.ListMyOrganizations(cmd.Context())
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, orgs, jsonFields)
			}
			if len(orgs) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "속한 조직이 없습니다.")
				return nil
			}
			for _, org := range orgs {
				fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\t%s\n", org.Name, org.Role, oneLine(text(org.Description)))
			}
			return nil
		},
	}
	jsonFlag(cmd, &jsonFields, "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json name,role,description)")
	jsonNames(cmd, api.Organization{})
	return cmd
}

// orgDetail은 `org view --json`의 항목이다.
type orgDetail struct {
	api.Organization
	Projects []api.Project `json:"projects"`
}

func newOrgViewCmd(ctx *cmdContext) *cobra.Command {
	var jsonFields string
	cmd := &cobra.Command{
		Use:   "view <name>",
		Short: "조직 하나를 조회한다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkOrganization(args[0]); err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			org, err := client.GetOrganization(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			// 조직 응답에는 프로젝트 목록이 없어 프로젝트 목록 REST로 채운다.
			var projects []api.Project
			hidden := false
			if showsAny(cmd, jsonFields, "projects") {
				projects, err = client.ListProjects(cmd.Context(), args[0])
				var refused *api.APIError
				if errors.As(err, &refused) && refused.StatusCode == http.StatusForbidden && !cmd.Flags().Changed("json") {
					fmt.Fprintln(cmd.ErrOrStderr(), "! 토큰의 범위로는 소속 프로젝트를 볼 수 없습니다. read:repo(공개 프로젝트만이면 public_repo)가 있어야 합니다.")
					hidden = true
				} else if err != nil {
					return err
				} else {
					hidden = warnAboutScope(cmd, client)
				}
			}
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, orgDetail{*org, projects}, jsonFields)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s\n%s\n\n소속 프로젝트:\n", org.Name, bodyText(cmd, text(org.Description)))
			if len(projects) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), noProjects(hidden))
			}
			for _, p := range projects {
				fmt.Fprintf(cmd.OutOrStdout(), "  %s/%s\n", p.Owner, p.Name)
			}
			return nil
		},
	}
	jsonFlag(cmd, &jsonFields, "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json name,description,projects)")
	jsonNames(cmd, orgDetail{})
	return cmd
}

// newOrgCreateCmd는 `POST /orgs`를 감싼다. 만든 사람이 조직 관리자가 되며 이름의 형식과 중복은
// 서버가 검사한다.
func newOrgCreateCmd(ctx *cmdContext) *cobra.Command {
	var description, jsonFields string
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "새 조직을 만든다 (만든 사람이 조직 관리자가 된다)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkOrganization(args[0]); err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			org, err := client.CreateOrganization(cmd.Context(), api.CreateOrganizationRequest{Name: args[0], Description: description})
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, org, jsonFields)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "조직 %s 생성됨\n", org.Name)
			return nil
		},
	}
	cmd.Flags().StringVar(&description, "description", "", "조직 설명")
	jsonFlag(cmd, &jsonFields, "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json name,role)")
	jsonNames(cmd, api.Organization{})
	return cmd
}

// newOrgEditCmd는 `PATCH /orgs/{org}`를 감싼다. 서버가 보낸 항목만 바꾸므로 플래그로 지정한 항목만
// 보낸다. 조직 관리자만 할 수 있다.
func newOrgEditCmd(ctx *cmdContext) *cobra.Command {
	var name, description, jsonFields string
	cmd := &cobra.Command{
		Use:   "edit <name>",
		Short: "조직의 이름이나 설명을 수정한다 (조직 관리자만)",
		Long: `조직의 이름이나 설명을 수정한다. 지정한 항목만 바뀌며 조직 관리자만 할 수 있다.

--name으로 이름을 바꾸면 조직에 속한 모든 프로젝트의 주소와 저장소 주소가 함께 바뀐다.
이미 복제한 저장소는 git remote set-url로 원격 주소를 고쳐야 한다.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			req := api.UpdateOrganizationRequest{}
			if cmd.Flags().Changed("name") {
				if err := checkOrganization(name); err != nil {
					return err
				}
				req.Name = &name
			}
			if cmd.Flags().Changed("description") {
				req.Description = &description
			}
			if req.Name == nil && req.Description == nil {
				return fmt.Errorf("--name, --description 중 하나는 지정해야 합니다")
			}
			if err := checkOrganization(args[0]); err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			org, err := client.UpdateOrganization(cmd.Context(), args[0], req)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, org, jsonFields)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "조직 %s 설정을 수정했습니다.\n", org.Name)
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "새 조직 이름 (소속 프로젝트와 저장소의 주소도 바뀐다)")
	cmd.Flags().StringVar(&description, "description", "", "새 설명 (빈 값을 주면 설명을 비운다)")
	jsonFlag(cmd, &jsonFields, "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json name,description)")
	jsonNames(cmd, api.Organization{})
	return cmd
}
