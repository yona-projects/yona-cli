package cmd

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yona-projects/yona-cli/internal/api"
	"github.com/yona-projects/yona-cli/internal/config"
	"github.com/yona-projects/yona-cli/internal/weburl"
)

func newIssueCmd(ctx *cmdContext) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "issue",
		Short: "이슈 조회/생성/수정/댓글/상태변경",
	}
	cmd.AddCommand(newIssueListCmd(ctx))
	cmd.AddCommand(newIssueViewCmd(ctx))
	cmd.AddCommand(newIssueCreateCmd(ctx))
	cmd.AddCommand(newIssueEditCmd(ctx))
	cmd.AddCommand(newIssueCommentCmd(ctx))
	cmd.AddCommand(newIssueCloseCmd(ctx))
	cmd.AddCommand(newIssueReopenCmd(ctx))
	cmd.AddCommand(newIssueTransferCmd(ctx))
	cmd.AddCommand(newIssueStatusCmd(ctx))
	return cmd
}

// newIssueListCmd는 `GET $P/issues`를 감싼다. 라벨은 이름을 받아 프로젝트의 라벨 번호로 바꿔
// 보낸다(서버가 번호만 받는다). -L/--limit은 서버의 pageSize이다.
func newIssueListCmd(ctx *cmdContext) *cobra.Command {
	var repo, state, assignee, author, jsonFields, createdSince, createdUntil string
	var labels []string
	var limit, page int
	var web bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "이슈 목록을 조회한다",
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := resolveRepo(cmd, repo)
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
				return openWeb(cmd, weburl.IssueList(server, owner, project))
			}

			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			opts := api.IssueListOptions{State: state, Assignee: assignee, Author: author, Page: page, Limit: limit, CreatedSince: createdSince, CreatedUntil: createdUntil}
			if labels := nonBlank(labels); len(labels) > 0 {
				ids, err := client.ResolveLabelIDs(cmd.Context(), owner, project, labels)
				if err != nil {
					return err
				}
				opts.LabelIDs = ids
			}
			result, err := client.ListIssues(cmd.Context(), owner, project, opts)
			if err != nil {
				return err
			}
			morePages(cmd, result.Page, result.TotalPages, result.TotalCount)
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, result.Items, jsonFields)
			}
			if len(result.Items) == 0 {
				if !pastEnd(result.Page, result.TotalPages) { // 있으면 [morePages]가 마지막 쪽을 알렸다
					fmt.Fprintln(cmd.OutOrStdout(), "이슈가 없습니다.")
				}
				return nil
			}
			for _, issue := range result.Items {
				fmt.Fprintf(cmd.OutOrStdout(), "#%d\t%s\t%s\n", issue.Number, issue.State, oneLine(issue.Title))
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().StringVar(&state, "state", "", "상태로 필터링 (open, closed, all)")
	cmd.Flags().StringVar(&assignee, "assignee", "", "담당자 로그인ID로 필터링")
	cmd.Flags().StringArrayVar(&labels, "label", nil, "라벨 이름으로 필터링 (반복 지정하면 모두 가진 이슈만)")
	cmd.Flags().StringVar(&author, "author", "", "작성자 로그인ID로 필터링")
	cmd.Flags().StringVar(&createdSince, "created-since", "", "이 시각 이상에 만든 이슈만 (2026-02-01은 UTC 0시, 또는 ISO-8601)")
	cmd.Flags().StringVar(&createdUntil, "created-until", "", "이 시각 미만에 만든 이슈만 (2026-03-01은 UTC 0시, 또는 ISO-8601)")
	cmd.Flags().IntVarP(&limit, "limit", "L", 0, "한 쪽의 개수 (서버 pageSize, 1에서 100, 생략 시 서버 기본값)")
	cmd.Flags().IntVar(&page, "page", 0, "쪽 번호 (1부터, 생략 시 1)")
	cmd.Flags().StringVar(&jsonFields, "json", "", "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json number,title,state,closedAt,authorFirstTime)")
	jsonNames(cmd, api.IssueSummary{})
	cmd.Flags().BoolVar(&web, "web", false, "API 호출 대신 이슈 목록 웹 페이지를 브라우저로 연다")
	allowBlank(cmd, "state", "assignee", "label", "author", "created-since", "created-until")
	return cmd
}

func newIssueViewCmd(ctx *cmdContext) *cobra.Command {
	var repo, jsonFields string
	var web bool
	cmd := &cobra.Command{
		Use:   "view <number>",
		Short: "이슈 하나를 조회한다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := resolveRepo(cmd, repo)
			if err != nil {
				return err
			}
			number, err := parseNumberArg(args[0])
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
				return openWeb(cmd, weburl.Issue(server, owner, project, number))
			}

			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			issue, err := client.GetIssue(cmd.Context(), owner, project, number)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, issue, jsonFields)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "#%d %s\n상태: %s\n\n%s\n", issue.Number, oneLine(issue.Title), issue.State, bodyText(cmd, issue.Body))
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().StringVar(&jsonFields, "json", "", "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json number,title,state)")
	jsonNames(cmd, api.IssueDetail{})
	cmd.Flags().BoolVar(&web, "web", false, "API 호출 대신 이슈 웹 페이지를 브라우저로 연다")
	return cmd
}

// newIssueCreateCmd는 `POST $P/issues`로 이슈를 만든다. 서버는 이슈를 `{"issues": [...]}` 배열로
// 받고 담당자를 이메일로, 라벨을 이름·색·분류로 받아 로그인 ID와 라벨 이름을 받는 이 명령과 모양이
// 다르다. 그래서 먼저 제목과 본문으로 이슈를 만들고(응답의 주소에서 번호를 읽는다), --assignee나
// --label이 있으면 곧바로 `PATCH $P/issues/{n}`으로 로그인 ID와 라벨 번호를 붙인다. 서버에 초안
// 개념이 없어 예전의 --draft 플래그는 없앴다.
func newIssueCreateCmd(ctx *cmdContext) *cobra.Command {
	var repo, title, body, assignee string
	var labels []string
	cmd := &cobra.Command{
		Use:   "create",
		Short: "새 이슈를 만든다",
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := resolveRepo(cmd, repo)
			if err != nil {
				return err
			}
			if title == "" {
				return fmt.Errorf("--title은 필수입니다")
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			// 담당자나 라벨이 틀렸을 때 이슈만 만들어지고 알림이 가지 않도록 만들기 전에 확인한다.
			if assignee != "" {
				if assignee, err = client.ResolveAssignee(cmd.Context(), owner, project, assignee); err != nil {
					return err
				}
			}
			var labelIDs []int64
			if len(labels) > 0 {
				labelIDs, err = client.ResolveIssueLabels(cmd.Context(), owner, project, labels)
				if err != nil {
					return err
				}
			}
			number, err := client.CreateIssue(cmd.Context(), owner, project, api.CreateIssueItem{Title: title, Body: body})
			if err != nil {
				return err
			}
			if assignee != "" || len(labelIDs) > 0 {
				req := api.UpdateIssueRequest{}
				if assignee != "" {
					req.Assignees = &[]string{assignee}
				}
				if len(labelIDs) > 0 {
					req.Labels = &labelIDs
				}
				if _, err := client.UpdateIssue(cmd.Context(), owner, project, number, req); err != nil {
					return fmt.Errorf("이슈 #%d은(는) 만들었지만 담당자나 라벨을 붙이지 못했습니다: %w", number, err)
				}
			}
			fmt.Fprintf(cmd.OutOrStdout(), "이슈 #%d 생성됨: %s\n", number, oneLine(title))
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().StringVar(&title, "title", "", "이슈 제목 (필수)")
	cmd.Flags().StringVar(&body, "body", "", "이슈 본문")
	cmd.Flags().StringVar(&assignee, "assignee", "", "담당자 로그인ID")
	cmd.Flags().StringArrayVar(&labels, "label", nil, "라벨 이름 (반복 지정 가능)")
	_ = cmd.MarkFlagRequired("title")
	return cmd
}

// newIssueEditCmd는 "gh issue edit" 대응이며 `PATCH $P/issues/{n}`을 감싼다. 서버가 보낸 항목만
// 바꾸므로(담당자, 마일스톤, 라벨이 지워지는 일이 없다) 현재 값을 읽어 다시 보낼 필요가 없다. 담당자는
// 로그인 ID 배열로 보내며(한 명까지) --remove-assignee는 빈 배열이다. --label은 지정한 집합으로
// 라벨 전체를 바꾼다(서버의 labels가 전체 교체이다).
func newIssueEditCmd(ctx *cmdContext) *cobra.Command {
	var repo, title, body, assignee string
	var removeAssignee bool
	var labels []string
	cmd := &cobra.Command{
		Use:   "edit <number>",
		Short: "이슈 제목/본문/담당자/라벨을 수정한다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := resolveRepo(cmd, repo)
			if err != nil {
				return err
			}
			number, err := parseNumberArg(args[0])
			if err != nil {
				return err
			}
			retitled, rewritten := cmd.Flags().Changed("title"), cmd.Flags().Changed("body")
			if !retitled && !rewritten && assignee == "" && !removeAssignee && len(labels) == 0 {
				return fmt.Errorf("--title, --body, --assignee, --remove-assignee, --label 중 하나는 지정해야 합니다")
			}
			if assignee != "" && removeAssignee {
				return fmt.Errorf("--assignee와 --remove-assignee는 함께 쓸 수 없습니다")
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			req := api.UpdateIssueRequest{}
			if retitled {
				req.Title = &title
			}
			if rewritten {
				req.Body = &body
			}
			switch {
			case removeAssignee:
				req.Assignees = &[]string{}
			case assignee != "":
				if assignee, err = client.ResolveAssignee(cmd.Context(), owner, project, assignee); err != nil {
					return err
				}
				req.Assignees = &[]string{assignee}
			}
			if len(labels) > 0 {
				ids, err := client.ResolveLabelIDs(cmd.Context(), owner, project, labels)
				if err != nil {
					return err
				}
				req.Labels = &ids
			}
			if _, err := client.UpdateIssue(cmd.Context(), owner, project, number, req); err != nil {
				// 이미 함께 붙어 있는 라벨은 서버가 받으므로 거절당한 뒤에 까닭을 찾는다
				if strings.Contains(err.Error(), "labels of an exclusive category") {
					if _, why := client.ResolveIssueLabels(cmd.Context(), owner, project, labels); why != nil {
						return why
					}
				}
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "이슈 #%d을(를) 수정했습니다.\n", number)
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().StringVar(&title, "title", "", "새 제목")
	cmd.Flags().StringVar(&body, "body", "", "새 본문 (빈 값을 주면 본문을 비운다)")
	cmd.Flags().StringVar(&assignee, "assignee", "", "담당자로 지정할 로그인ID (한 명까지)")
	cmd.Flags().BoolVar(&removeAssignee, "remove-assignee", false, "담당자 지정을 해제한다")
	cmd.Flags().StringArrayVar(&labels, "label", nil, "라벨 이름 (반복 지정 가능 — 지정하면 기존 라벨 전체를 이 집합으로 교체)")
	return cmd
}

func newIssueCommentCmd(ctx *cmdContext) *cobra.Command {
	var repo, body string
	cmd := &cobra.Command{
		Use:   "comment <number>",
		Short: "이슈에 댓글을 남긴다",
		Long:  "이슈에 댓글을 남긴다. 이 명령으로는 아무에게도 알림이 가지 않는다. 지켜보는 사람과 부른 사람에게 알리려면 웹 화면에서 한다.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := resolveRepo(cmd, repo)
			if err != nil {
				return err
			}
			number, err := parseNumberArg(args[0])
			if err != nil {
				return err
			}
			if strings.TrimSpace(body) == "" {
				return fmt.Errorf("--body는 필수입니다")
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			if _, err := client.AddIssueComment(cmd.Context(), owner, project, number, api.IssueCommentRequest{Comment: body}); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "이슈 #%d에 댓글을 남겼습니다.\n", number)
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().StringVar(&body, "body", "", "댓글 내용 (필수)")
	_ = cmd.MarkFlagRequired("body")
	return cmd
}

func newIssueCloseCmd(ctx *cmdContext) *cobra.Command {
	var repo string
	cmd := &cobra.Command{
		Use:   "close <number>",
		Short: "이슈를 닫는다",
		Long:  "이슈를 닫는다. 이 명령으로는 아무에게도 알림이 가지 않는다. 지켜보는 사람과 부른 사람에게 알리려면 웹 화면에서 한다.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := resolveRepo(cmd, repo)
			if err != nil {
				return err
			}
			number, err := parseNumberArg(args[0])
			if err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			if _, err := client.CloseIssue(cmd.Context(), owner, project, number); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "이슈 #%d을(를) 닫았습니다.\n", number)
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	return cmd
}

// newIssueReopenCmd는 "gh issue reopen" 대응이다. 서버에 전용 경로가 없어 `PATCH $P/issues/{n}`에
// 상태 `open`만 보낸다(close도 `closed`만 보낸다).
func newIssueReopenCmd(ctx *cmdContext) *cobra.Command {
	var repo string
	cmd := &cobra.Command{
		Use:   "reopen <number>",
		Short: "닫힌 이슈를 다시 연다",
		Long:  "닫힌 이슈를 다시 연다. 이 명령으로는 아무에게도 알림이 가지 않는다. 지켜보는 사람과 부른 사람에게 알리려면 웹 화면에서 한다.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := resolveRepo(cmd, repo)
			if err != nil {
				return err
			}
			number, err := parseNumberArg(args[0])
			if err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			if _, err := client.ReopenIssue(cmd.Context(), owner, project, number); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "이슈 #%d을(를) 다시 열었습니다.\n", number)
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	return cmd
}

// newIssueTransferCmd는 "gh issue transfer" 대응이며 `POST $P/issues/{n}/transfer`를 감싼다.
// 대상 프로젝트를 owner/project 이름으로 보내면 서버가 번호를 찾는다. 이슈는 대상 프로젝트의 다음
// 번호를 받고 마일스톤은 지워진다.
func newIssueTransferCmd(ctx *cmdContext) *cobra.Command {
	var repo, target string
	cmd := &cobra.Command{
		Use:   "transfer <number>",
		Short: "이슈를 다른 프로젝트로 옮긴다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := resolveRepo(cmd, repo)
			if err != nil {
				return err
			}
			number, err := parseNumberArg(args[0])
			if err != nil {
				return err
			}
			if target == "" {
				return fmt.Errorf(`--to는 필수입니다 ("owner/project" 형식)`)
			}
			targetOwner, targetProject, err := parseRepo(target)
			if err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			moved, err := client.TransferIssue(cmd.Context(), owner, project, number, api.TransferIssueRequest{
				TargetOwner: targetOwner, TargetProject: targetProject,
			})
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "이슈 #%d을(를) %s/%s#%d(으)로 옮겼습니다.\n", number, targetOwner, targetProject, moved.Number)
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().StringVar(&target, "to", "", `옮길 대상 프로젝트, "owner/project" 형식 (필수)`)
	_ = cmd.MarkFlagRequired("to")
	return cmd
}

// issueStatusSections는 `issue status`가 filter를 주지 않았을 때 차례로 보여 주는 구분과
// 제목이다(서버의 `GET /user/issues?filter=` 값).
var issueStatusSections = []struct{ Filter, Heading string }{
	{api.MyIssuesAssigned, "담당 중인 이슈"},
	{api.MyIssuesCreated, "작성한 이슈"},
	{api.MyIssuesCommented, "댓글단 이슈"},
	{api.MyIssuesMentioned, "멘션된 이슈"},
	{api.MyIssuesFavorite, "즐겨찾기한 이슈"},
	{api.MyIssuesShared, "공유받은 이슈"},
}

// newIssueStatusCmd는 "gh issue status" 대응이며 `GET /user/issues?filter=`를 감싼다. 서버는 한
// 번에 한 구분(assigned, created, mentioned, favorite, commented, shared, all)만 주므로 --filter를
// 생략하면 여섯 구분을 차례로 불러 구분별로 보여 주고, 지정하면 그 구분만 부른다. 서버에 상태
// 조건과 열림/닫힘 집계가 없어 --state는 클라이언트가 거르며(기본 open) 구분
// 제목에는 거른 뒤의 개수를 적는다. --page는 서버의 page(1부터)이고, 주면 그 쪽만 본다. 생략하면 모든 쪽을 읽는다.
func newIssueStatusCmd(ctx *cmdContext) *cobra.Command {
	var state, filter, jsonFields string
	var page int
	cmd := &cobra.Command{
		Use:   "status",
		Short: "내 이슈 현황(담당/작성/댓글/멘션/즐겨찾기/공유)을 보여준다",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			if state == "" {
				state = "open"
			}
			if err := oneOf("--state", strings.ToLower(state), []string{"open", "closed", "all"}); err != nil {
				return err
			}
			known := []string{}
			for _, section := range issueStatusSections {
				known = append(known, section.Filter)
			}
			sections := issueStatusSections
			if filter != "" {
				if err := oneOf("--filter", filter, append(slices.Clone(known), "all")); err != nil {
					return err
				}
				sections = []struct{ Filter, Heading string }{{filter, "전체 이슈(댓글단 이슈와 공유받은 이슈 제외)"}}
				if i := slices.Index(known, filter); i >= 0 {
					sections = issueStatusSections[i : i+1]
				}
				known = []string{filter}
			}
			if cmd.Flags().Changed("json") { // 고르지 않은 구분은 읽지 않는다
				wanted := splitFields(jsonFields)
				if err := checkJSONNames(wanted, known); err != nil {
					return err
				}
				sections = slices.DeleteFunc(slices.Clone(sections), func(s struct{ Filter, Heading string }) bool { return !slices.Contains(wanted, s.Filter) })
			}
			result := map[string][]api.MyIssue{}
			for _, section := range sections {
				if page > 0 {
					issues, err := client.ListMyIssues(cmd.Context(), section.Filter, page, 0)
					if err != nil {
						return err
					}
					if len(issues) == myIssuesPage {
						fmt.Fprintf(cmd.ErrOrStderr(), "%s: 뒤에 더 있을 수 있습니다. 다음 쪽은 --page %d로 봅니다.\n", section.Heading, page+1)
					} else if len(issues) == 0 && page > 1 {
						fmt.Fprintf(cmd.ErrOrStderr(), "%s: %d쪽에는 이슈가 없습니다. 앞쪽을 보세요.\n", section.Heading, page)
					}
					result[section.Filter] = filterIssuesByState(issues, state)
					continue
				}
				// 서버는 상태를 가리지 않고 최근 수정 순서로 준다. 첫 쪽만 거르면 뒤에 있는 열린 이슈를 없는 것으로 알린다
				issues, err := allMyIssues(cmd.Context(), client, section.Filter)
				if err != nil {
					return err
				}
				result[section.Filter] = filterIssuesByState(issues, state)
			}
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, result, jsonFields)
			}
			out := cmd.OutOrStdout()
			for _, section := range sections {
				printIssueStatusSection(out, section.Heading, result[section.Filter])
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&state, "state", "", "상태로 거름 (open, closed, all, 생략 시 open)")
	cmd.Flags().StringVar(&filter, "filter", "", "한 구분만 본다 (assigned, created, commented, mentioned, favorite, shared, all. all은 댓글단 이슈와 공유받은 이슈를 뺀다)")
	cmd.Flags().IntVar(&page, "page", 0, "이 쪽만 본다 (1부터 시작, 한 쪽은 10건. 생략하면 모두 읽는다)")
	cmd.Flags().StringVar(&jsonFields, "json", "", "콤마로 구분한 구분 이름만 뽑아 JSON으로 출력 (예: --json assigned,mentioned)")
	names := []string{}
	for _, section := range issueStatusSections {
		names = append(names, section.Filter)
	}
	setJSONNames(cmd, names...)
	_ = cmd.Flags().SetAnnotation("json", jsonHiddenAnnotation, []string{"all"}) // --filter all과 함께일 때만 쓴다
	allowBlank(cmd, "state", "filter")
	return cmd
}

// filterIssuesByState는 서버가 준 상태(`OPEN`, `CLOSED`)를 대소문자 없이 견주어 거른다. state가
// `all`이면 거르지 않는다.
func filterIssuesByState(issues []api.MyIssue, state string) []api.MyIssue {
	if strings.EqualFold(state, "all") {
		return issues
	}
	kept := []api.MyIssue{} // --json이 null이 아니라 빈 목록을 내보낸다
	for _, issue := range issues {
		if strings.EqualFold(issue.State, state) {
			kept = append(kept, issue)
		}
	}
	return kept
}

func printIssueStatusSection(out io.Writer, heading string, issues []api.MyIssue) {
	fmt.Fprintf(out, "%s (%d건)\n", heading, len(issues))
	if len(issues) == 0 {
		fmt.Fprintf(out, "  (없음)\n")
	}
	for _, issue := range issues {
		fmt.Fprintf(out, "  %s/%s#%d\t%s\n", issue.Owner, issue.Project.Name, issue.Number, oneLine(issue.Title))
	}
	fmt.Fprintln(out)
}

// myIssuesPage는 쪽을 정해 볼 때 서버가 한 번에 주는 수이다.
const myIssuesPage = 10

// myIssuesPerPage는 내 이슈를 모두 읽을 때 한 번에 받는 수이다.
const myIssuesPerPage = 100

// allMyIssues는 내 이슈를 모든 쪽에서 읽는다.
func allMyIssues(ctx context.Context, client *api.Client, filter string) ([]api.MyIssue, error) {
	found := []api.MyIssue{} // --json이 null이 아니라 빈 목록을 내보낸다
	for page := 1; ; page++ {
		issues, err := client.ListMyIssues(ctx, filter, page, myIssuesPerPage)
		if err != nil {
			return nil, err
		}
		found = append(found, issues...)
		if len(issues) < myIssuesPerPage {
			return found, nil
		}
	}
}
