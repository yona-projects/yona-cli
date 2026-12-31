package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
	"github.com/yona-projects/yona-cli/internal/api"
)

// newSearchCmd는 "gh search issues/prs/repos" 대응이다. 이슈와 프로젝트는 사이트 전체 검색
// `GET /search?searchType=issue|project&keyword=`를, 풀 리퀘스트는 전용 경로
// `GET /search/pullrequests?keyword=`를 감싼다(웹 통합 검색에는 풀 리퀘스트 종류가 없다).
// 서버의 쪽 번호는 1부터이고 한 쪽은 20개로 고정이라 예전의 --size 플래그는 없앴다.
func newSearchCmd(ctx *cmdContext) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "search",
		Short: "이슈/풀 리퀘스트/프로젝트 통합검색",
	}
	cmd.AddCommand(newSearchIssuesCmd(ctx))
	cmd.AddCommand(newSearchProjectsCmd(ctx))
	cmd.AddCommand(newSearchPullRequestsCmd(ctx))
	return cmd
}

func newSearchIssuesCmd(ctx *cmdContext) *cobra.Command {
	var page int
	var jsonFields string
	cmd := &cobra.Command{
		Use:   "issues <keyword>",
		Short: "이슈를 검색한다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			result, err := client.SearchIssues(cmd.Context(), args[0], page)
			if err != nil {
				return err
			}
			morePages(cmd, result.Page, result.TotalPages, 0)
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, result.Items, jsonFields)
			}
			if len(result.Items) == 0 {
				if !pastEnd(result.Page, result.TotalPages) { // 있으면 [morePages]가 마지막 쪽을 알렸다
					fmt.Fprintln(cmd.OutOrStdout(), "검색 결과가 없습니다.")
				}
				return nil
			}
			for _, item := range result.Items {
				number := "-"
				if item.Number != nil {
					number = fmt.Sprintf("%d", *item.Number)
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%s#%s\t%s\n", item.Project, number, oneLine(item.Title))
			}
			return nil
		},
	}
	cmd.Flags().IntVar(&page, "page", 0, "쪽 번호 (1부터, 생략 시 1, 한 쪽은 20개)")
	cmd.Flags().StringVar(&jsonFields, "json", "", "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json number,title,project)")
	setJSONNames(cmd, "number", "title", "url", "snippets", "project", "author", "createdAt")
	return cmd
}

func newSearchProjectsCmd(ctx *cmdContext) *cobra.Command {
	var page int
	var jsonFields string
	cmd := &cobra.Command{
		Use:   "projects <keyword>",
		Short: "프로젝트를 검색한다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			result, err := client.SearchProjects(cmd.Context(), args[0], page)
			if err != nil {
				return err
			}
			morePages(cmd, result.Page, result.TotalPages, 0)
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, result.Items, jsonFields)
			}
			if len(result.Items) == 0 {
				if !pastEnd(result.Page, result.TotalPages) { // 있으면 [morePages]가 마지막 쪽을 알렸다
					fmt.Fprintln(cmd.OutOrStdout(), "검색 결과가 없습니다.")
				}
				return nil
			}
			for _, project := range result.Items {
				fmt.Fprintf(cmd.OutOrStdout(), "%s/%s\n", project.Owner, project.Name)
			}
			return nil
		},
	}
	cmd.Flags().IntVar(&page, "page", 0, "쪽 번호 (1부터, 생략 시 1, 한 쪽은 20개)")
	cmd.Flags().StringVar(&jsonFields, "json", "", "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json owner,name)")
	setJSONNames(cmd, "owner", "name", "overview", "originalProject", "createdAt")
	return cmd
}

func newSearchPullRequestsCmd(ctx *cmdContext) *cobra.Command {
	var page int
	var state, jsonFields string
	cmd := &cobra.Command{
		Use:   "prs <keyword>",
		Short: "풀 리퀘스트를 검색한다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			result, err := client.SearchPullRequests(cmd.Context(), args[0], state, page)
			if err != nil {
				return err
			}
			morePages(cmd, result.Page, result.TotalPages, result.TotalCount)
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, result.Items, jsonFields)
			}
			if len(result.Items) == 0 {
				if !pastEnd(result.Page, result.TotalPages) { // 있으면 [morePages]가 마지막 쪽을 알렸다
					fmt.Fprintln(cmd.OutOrStdout(), "검색 결과가 없습니다.")
				}
				return nil
			}
			for _, pr := range result.Items {
				fmt.Fprintf(cmd.OutOrStdout(), "%s/%s#%d\t%s\t%s\n", pr.ToProject.Owner, pr.ToProject.Name, pr.Number, pr.State, oneLine(pr.Title))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&state, "state", "", "상태로 필터링 (all, open, closed, 생략 시 서버 기본값)")
	cmd.Flags().IntVar(&page, "page", 0, "쪽 번호 (1부터, 생략 시 1, 한 쪽은 20개)")
	cmd.Flags().StringVar(&jsonFields, "json", "", "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json number,title,state)")
	jsonNames(cmd, api.PullRequest{}, "authorFirstTime")
	allowBlank(cmd, "state")
	return cmd
}
