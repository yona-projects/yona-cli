package cmd

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yona-projects/yona-cli/internal/api"
)

var (
	teamPermissions = []string{"read", "write", "admin"}
	teamRoles       = []string{"member", "maintainer"}
)

// newTeamCmd는 조직의 팀을 다루는 명령이며 서버의 `/orgs/{org}/teams` 아래를 감싼다. 팀은 멘션과 같이
// `조직/팀`으로 가리킨다.
func newTeamCmd(ctx *cmdContext) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "team",
		Short: "조직의 팀 목록/조회/생성/수정/삭제, 구성원과 프로젝트 권한",
	}
	cmd.AddCommand(newTeamListCmd(ctx), newTeamViewCmd(ctx), newTeamCreateCmd(ctx), newTeamEditCmd(ctx), newTeamDeleteCmd(ctx), newTeamMemberCmd(ctx), newTeamProjectCmd(ctx))
	return cmd
}

// parseTeam은 `조직/팀`을 마지막 `/`에서 나눈다. 서브 조직의 팀은 `조직/서브조직/팀`이기 때문이다.
func parseTeam(path string) (org, team string, err error) {
	i := strings.LastIndex(path, "/")
	if i < 0 || hasBlankPart(path) {
		return "", "", fmt.Errorf("팀은 <조직>/<팀> 형식으로 적어야 합니다 (입력값: %q)", path)
	}
	return path[:i], path[i+1:], nil
}

// oneOf는 value가 allowed에 없으면 고를 수 있는 값을 알려 주는 오류이다.
func oneOf(flag, value string, allowed []string) error {
	if slices.Contains(allowed, value) {
		return nil
	}
	return fmt.Errorf("%s 값은 %s 중 하나여야 합니다 (입력값: %q)", flag, strings.Join(allowed, ", "), value)
}

func newTeamListCmd(ctx *cmdContext) *cobra.Command {
	var jsonFields string
	cmd := &cobra.Command{
		Use:   "list <조직>",
		Short: "조직의 팀 목록을 조회한다 (조직에 속한 사람과 사이트 관리자만)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkOrganization(args[0]); err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			teams, err := client.ListTeams(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if len(teams) > 0 && showsAny(cmd, jsonFields, "projectCount") {
				warnAboutScope(cmd, client)
			}
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, teams, jsonFields)
			}
			if len(teams) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "팀이 없습니다.")
				return nil
			}
			for _, t := range teams {
				fmt.Fprintf(cmd.OutOrStdout(), "%s\t구성원 %d\t프로젝트 %d\t%s\t%s\n", t.Path, t.MemberCount, t.ProjectCount, allProjects(t), oneLine(text(t.Description)))
			}
			return nil
		},
	}
	jsonFlag(cmd, &jsonFields, "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json path,memberCount,allProjectsPermission)")
	jsonNames(cmd, api.Team{})
	return cmd
}

// allProjects는 조직의 모든 프로젝트에 가진 권한이고 없으면 `-`이다.
func allProjects(t api.Team) string {
	if t.AllProjectsPermission == nil {
		return "-"
	}
	return *t.AllProjectsPermission
}

// text는 없는 글을 빈 문자열로 바꾼다.
func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func newTeamViewCmd(ctx *cmdContext) *cobra.Command {
	var jsonFields string
	cmd := &cobra.Command{
		Use:   "view <조직>/<팀>",
		Short: "팀과 구성원, 프로젝트 권한을 조회한다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			org, name, err := parseTeam(args[0])
			if err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			team, err := client.GetTeam(cmd.Context(), org, name)
			if err != nil {
				return err
			}
			members, err := client.ListTeamMembers(cmd.Context(), org, name)
			if err != nil {
				return err
			}
			projects, err := client.ListTeamProjects(cmd.Context(), org, name)
			if err != nil {
				return err
			}
			hidden := showsAny(cmd, jsonFields, "projectCount", "projects") && warnAboutScope(cmd, client)

			if cmd.Flags().Changed("json") {
				return printJSON(cmd, teamDetail{*team, members, projects}, jsonFields)
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "%s\n%s\n\n조직의 모든 프로젝트: %s\n멘션 알림: %s\n", team.Path, bodyText(cmd, text(team.Description)), allProjects(*team), map[bool]string{true: "켬", false: "끔"}[team.NotificationsEnabled])
			if role := team.Role; role != "" {
				fmt.Fprintf(out, "내 역할: %s\n", role)
			}
			fmt.Fprintln(out, "\n구성원:")
			if len(members) == 0 {
				fmt.Fprintln(out, "  (없음)")
			}
			for _, m := range members {
				fmt.Fprintf(out, "  %s\t%s\t%s\n", m.LoginID, m.Role, oneLine(text(m.Name)))
			}
			fmt.Fprintln(out, "\n프로젝트:")
			if len(projects) == 0 {
				fmt.Fprintln(out, noProjects(hidden))
			}
			for _, p := range projects {
				fmt.Fprintf(out, "  %s/%s\t%s\n", p.Owner, p.Name, p.Permission)
			}
			return nil
		},
	}
	jsonFlag(cmd, &jsonFields, "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json path,members,projects)")
	jsonNames(cmd, teamDetail{})
	return cmd
}

func newTeamCreateCmd(ctx *cmdContext) *cobra.Command {
	var description, jsonFields string
	cmd := &cobra.Command{
		Use:   "create <조직>/<팀>",
		Short: "새 팀을 만든다 (조직에 속한 사람이 만들면 담당자가 된다)",
		Long: `새 팀을 만든다. 조직에 속한 사람이 만들면 그 팀의 담당자가 된다.
조직 구성원이면 누구나 만들 수 있지만, 조직 설정에서 조직 관리자만 만들도록 막을 수 있다.

만든 것만으로는 프로젝트 권한이 생기지 않는다. 권한은 yona team project add로 준다.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			org, name, err := parseTeam(args[0])
			if err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			team, err := client.CreateTeam(cmd.Context(), org, api.CreateTeamRequest{Name: name, Description: description})
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, team, jsonFields)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "팀 %s 생성됨\n", team.Path)
			return nil
		},
	}
	cmd.Flags().StringVar(&description, "description", "", "팀 설명")
	jsonFlag(cmd, &jsonFields, "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json path,role)")
	jsonNames(cmd, api.Team{})
	return cmd
}

func newTeamEditCmd(ctx *cmdContext) *cobra.Command {
	var name, description, everywhere, jsonFields string
	var notifications bool
	cmd := &cobra.Command{
		Use:   "edit <조직>/<팀>",
		Short: "팀의 이름, 설명, 멘션 알림, 모든 프로젝트 권한을 수정한다",
		Long: `팀을 수정한다. 지정한 항목만 바뀌며 팀 담당자와 조직 관리자가 할 수 있다.

--all-projects는 비공개 프로젝트와 앞으로 만드는 프로젝트까지 조직의 모든 프로젝트를 팀에
열어 준다. 조직 관리자만 할 수 있고 none이면 거둔다.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			org, team, err := parseTeam(args[0])
			if err != nil {
				return err
			}
			fields := map[string]interface{}{}
			if cmd.Flags().Changed("name") {
				fields["name"] = name
			}
			if cmd.Flags().Changed("description") {
				fields["description"] = description
			}
			if cmd.Flags().Changed("notifications") {
				fields["notificationsEnabled"] = notifications
			}
			if cmd.Flags().Changed("all-projects") {
				if err := oneOf("--all-projects", everywhere, append(slices.Clone(teamPermissions), "none")); err != nil {
					return err
				}
				fields["allProjectsPermission"] = everywhere
				if everywhere == "none" {
					fields["allProjectsPermission"] = nil
				}
			}
			if len(fields) == 0 {
				return fmt.Errorf("--name, --description, --notifications, --all-projects 중 하나는 지정해야 합니다")
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			updated, err := client.UpdateTeam(cmd.Context(), org, team, fields)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("json") {
				if slices.Contains(splitFields(jsonFields), "projectCount") {
					warnAboutScope(cmd, client)
				}
				return printJSON(cmd, updated, jsonFields)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "팀 %s 설정을 수정했습니다.\n", updated.Path)
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "새 팀 이름")
	cmd.Flags().StringVar(&description, "description", "", "새 설명 (빈 값을 주면 설명을 비운다)")
	cmd.Flags().BoolVar(&notifications, "notifications", false, "팀을 멘션하면 구성원에게 알릴지 (끄려면 --notifications=false)")
	cmd.Flags().StringVar(&everywhere, "all-projects", "", "조직의 모든 프로젝트에 가질 권한: read, write, admin, none")
	jsonFlag(cmd, &jsonFields, "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json path,allProjectsPermission)")
	jsonNames(cmd, api.Team{})
	return cmd
}

func newTeamDeleteCmd(ctx *cmdContext) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "delete <조직>/<팀>",
		Short: "팀을 삭제한다 (되돌릴 수 없음, 조직 관리자만)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			org, team, err := parseTeam(args[0])
			if err != nil {
				return err
			}
			if !yes {
				return fmt.Errorf("되돌릴 수 없는 작업입니다. 구성원이 이 팀으로 얻은 프로젝트 권한이 없어집니다. 정말 삭제하려면 --yes를 지정하세요")
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			if err := client.DeleteTeam(cmd.Context(), org, team); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "팀 %s/%s을(를) 삭제했습니다.\n", org, team)
			return nil
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "확인 없이 삭제를 진행한다 (필수)")
	return cmd
}

func newTeamMemberCmd(ctx *cmdContext) *cobra.Command {
	cmd := &cobra.Command{Use: "member", Short: "팀 구성원을 넣고 뺀다"}

	var role string
	add := &cobra.Command{
		Use:   "add <조직>/<팀> <로그인ID>",
		Short: "조직 구성원을 팀에 넣거나 팀 안의 역할을 바꾼다",
		Long: `조직 구성원을 팀에 넣는다. --role을 주면 이미 있는 사람의 역할도 바꾼다.

조직 구성원이 아닌 사람은 서버가 거절한다(409). 먼저 조직에 넣어야 한다. 잠긴 계정처럼 활성 계정이 아니어도 거절한다(409).`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			org, team, err := parseTeam(args[0])
			if err != nil {
				return err
			}
			if err := requireLoginID(args[1]); err != nil {
				return err
			}
			if role != "" {
				if err := oneOf("--role", role, teamRoles); err != nil {
					return err
				}
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			member, err := client.SetTeamMember(cmd.Context(), org, team, args[1], role)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s 팀의 %s: %s\n", args[0], member.LoginID, member.Role)
			return nil
		},
	}
	add.Flags().StringVar(&role, "role", "", "팀 안의 역할: member, maintainer (생략하면 새 사람은 member)")

	remove := &cobra.Command{
		Use:   "remove <조직>/<팀> <로그인ID>",
		Short: "팀에서 뺀다 (본인이면 스스로 나간다, 조직에는 그대로 남는다)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			org, team, err := parseTeam(args[0])
			if err != nil {
				return err
			}
			if err := requireLoginID(args[1]); err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			if err := client.RemoveTeamMember(cmd.Context(), org, team, args[1]); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s 팀에서 %s을(를) 뺐습니다.\n", args[0], args[1])
			return nil
		},
	}
	cmd.AddCommand(add, remove)
	return cmd
}

func newTeamProjectCmd(ctx *cmdContext) *cobra.Command {
	cmd := &cobra.Command{Use: "project", Short: "팀의 프로젝트 권한을 주고 거둔다"}

	var permission string
	add := &cobra.Command{
		Use:   "add <조직>/<팀> <프로젝트>",
		Short: "팀에 프로젝트 권한을 주거나 단계를 바꾼다 (그 프로젝트의 관리자와 조직 관리자)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			org, team, project, err := parseTeamProject(args)
			if err != nil {
				return err
			}
			if err := oneOf("--permission", permission, teamPermissions); err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			granted, err := client.SetTeamProject(cmd.Context(), org, team, project, permission)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s 팀의 %s/%s 권한: %s\n", args[0], granted.Owner, granted.Name, granted.Permission)
			return nil
		},
	}
	add.Flags().StringVar(&permission, "permission", "", "권한: read, write, admin (필수)")
	_ = add.MarkFlagRequired("permission")

	remove := &cobra.Command{
		Use:   "remove <조직>/<팀> <프로젝트>",
		Short: "팀에 직접 준 프로젝트 권한을 거둔다 (모든 프로젝트 권한은 남는다)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			org, team, project, err := parseTeamProject(args)
			if err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			if err := client.RemoveTeamProject(cmd.Context(), org, team, project); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s 팀의 %s/%s 권한을 거뒀습니다.\n", args[0], org, project)
			return nil
		},
	}
	cmd.AddCommand(add, remove)
	return cmd
}

// requireLoginID는 로그인 ID에 쓸 수 없는 `/`가 있으면 오류다.
func requireLoginID(id string) error {
	if strings.Contains(id, "/") {
		return fmt.Errorf("로그인 ID에는 /를 쓸 수 없습니다 (입력값: %q)", id)
	}
	return nil
}

// parseTeamProject는 팀과 프로젝트 인자를 읽는다. 팀은 자기 조직의 프로젝트에만 권한을 가지므로 프로젝트는
// 이름만 적어도 되고, `조직/프로젝트`로 적으면 조직이 같은지 본다.
func parseTeamProject(args []string) (org, team, project string, err error) {
	if org, team, err = parseTeam(args[0]); err != nil {
		return "", "", "", err
	}
	project = args[1]
	if i := strings.LastIndex(project, "/"); i >= 0 {
		if !strings.EqualFold(project[:i], org) {
			return "", "", "", fmt.Errorf("팀은 자기 조직(%s)의 프로젝트에만 권한을 가집니다 (입력값: %q)", org, project)
		}
		project = project[i+1:]
	}
	if strings.TrimSpace(project) == "" {
		return "", "", "", fmt.Errorf("프로젝트 이름이 비어 있습니다 (입력값: %q)", args[1])
	}
	return org, team, project, nil
}

// showsAny는 출력에 names 가운데 하나가 들어가면 참이다. --json을 주지 않으면 모두 들어간다.
func showsAny(cmd *cobra.Command, jsonFields string, names ...string) bool {
	return !cmd.Flags().Changed("json") || slices.ContainsFunc(splitFields(jsonFields), func(field string) bool { return slices.Contains(names, field) })
}

// warnAboutScope는 토큰의 범위 때문에 조직이나 팀의 프로젝트와 그 수에서 빠지는 것이 있을 수 있으면 알린다. 서버는 토큰으로 볼 수
// 없는 프로젝트를 이름도 수도 알리지 않는다. 범위를 확인하지 못하면 알리지 않고 넘어간다. hidden은 알렸는지이다.
func warnAboutScope(cmd *cobra.Command, client *api.Client) (hidden bool) {
	me, err := client.GetCurrentUser(cmd.Context())
	if err != nil || len(me.Scopes) == 0 || slices.Contains(me.Scopes, "repo") || slices.Contains(me.Scopes, "read:repo") {
		return false
	}
	if slices.Contains(me.Scopes, "public_repo") {
		fmt.Fprintln(cmd.ErrOrStderr(), "주의: 이 토큰으로는 공개가 아닌 프로젝트는 나오지 않습니다. 보려면 read:repo나 repo 범위가 필요합니다.")
	} else {
		fmt.Fprintln(cmd.ErrOrStderr(), "주의: 이 토큰으로는 프로젝트가 나오지 않습니다. 보려면 read:repo나 repo 범위가, 공개 프로젝트만 보려면 public_repo 범위가 필요합니다.")
	}
	return true
}

// noProjects는 프로젝트가 하나도 나오지 않은 자리에 적는 말이다. 토큰의 범위로 가려졌을 수 있으면 없다고 하지 않는다.
func noProjects(hidden bool) string {
	if hidden {
		return "  (토큰의 범위로는 볼 수 없음)"
	}
	return "  (없음)"
}

// teamDetail은 `team view --json`의 항목이다.
type teamDetail struct {
	api.Team
	Members  []api.TeamMember  `json:"members"`
	Projects []api.TeamProject `json:"projects"`
}
