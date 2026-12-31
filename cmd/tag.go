package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
	"github.com/yona-projects/yona-cli/internal/api"
)

// newTagCmd는 "git tag"/GitHub 저장소의 태그 관리에 대응하며 서버의 `$P/tags`를 감싼다.
// gh CLI에는 독립된 최상위 "gh tag"가 없지만 yona는 릴리즈 개념이 없어 이 명령이 곧 태그 관리의
// 유일한 CLI 경로다.
func newTagCmd(ctx *cmdContext) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "tag",
		Short: "저장소의 태그 조회/생성/삭제",
	}
	cmd.AddCommand(newTagListCmd(ctx))
	cmd.AddCommand(newTagCreateCmd(ctx))
	cmd.AddCommand(newTagDeleteCmd(ctx))
	return cmd
}

func newTagListCmd(ctx *cmdContext) *cobra.Command {
	var repo, jsonFields string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "태그 목록을 조회한다",
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := resolveRepo(cmd, repo)
			if err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			tags, err := client.ListTags(cmd.Context(), owner, project)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, tags, jsonFields)
			}
			if len(tags) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "태그가 없습니다.")
				return nil
			}
			for _, t := range tags {
				kind := "lightweight"
				if t.Annotated {
					kind = "annotated"
				}
				commit := "-"
				if t.Commit != nil {
					commit = t.Commit.ID
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\t%s\n", nameText(t.Name), kind, commit)
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().StringVar(&jsonFields, "json", "", "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json name,annotated,commit)")
	jsonNames(cmd, api.Tag{})
	return cmd
}

func newTagCreateCmd(ctx *cmdContext) *cobra.Command {
	var repo, target, message string
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "새 태그를 만든다(--message를 주면 annotated 태그, 생략하면 lightweight 태그)",
		Long: "새 태그를 만든다. Git 프로젝트에서 --message를 주면 annotated 태그, 생략하면 lightweight 태그이다. " +
			"Mercurial 프로젝트에서는 태그를 만들거나 지울 때마다 기본 브랜치에 커밋이 하나 늘고, --message는 그 커밋의 글이다.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := resolveRepo(cmd, repo)
			if err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			tag, err := client.CreateTag(cmd.Context(), owner, project, api.CreateTagRequest{
				Name:    args[0],
				Target:  target,
				Message: message,
			})
			if err != nil {
				return err
			}
			commit := "-"
			if tag.Commit != nil {
				commit = tag.Commit.ID
			}
			fmt.Fprintf(cmd.OutOrStdout(), "태그 %s 생성됨 (대상 커밋: %s)\n", tag.Name, commit)
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().StringVar(&target, "target", "", "태그를 붙일 커밋/브랜치 (생략하면 기본 브랜치의 HEAD)")
	cmd.Flags().StringVar(&message, "message", "", "annotated 태그 메시지 (생략하면 lightweight 태그가 만들어진다)")
	return cmd
}

func newTagDeleteCmd(ctx *cmdContext) *cobra.Command {
	var repo string
	cmd := &cobra.Command{
		Use:   "delete <name>",
		Short: "태그를 삭제한다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := resolveRepo(cmd, repo)
			if err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			if err := client.DeleteTag(cmd.Context(), owner, project, args[0]); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "태그 %s을(를) 삭제했습니다.\n", args[0])
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	return cmd
}
