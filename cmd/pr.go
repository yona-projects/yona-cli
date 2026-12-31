package cmd

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yona-projects/yona-cli/internal/api"
	"github.com/yona-projects/yona-cli/internal/config"
	"github.com/yona-projects/yona-cli/internal/gitutil"
	"github.com/yona-projects/yona-cli/internal/textsafe"
	"github.com/yona-projects/yona-cli/internal/weburl"
)

func newPRCmd(ctx *cmdContext) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "pr",
		Short: "풀 리퀘스트 조회/생성/수정/머지/리뷰",
	}
	cmd.AddCommand(newPRListCmd(ctx))
	cmd.AddCommand(newPRViewCmd(ctx))
	cmd.AddCommand(newPRCreateCmd(ctx))
	cmd.AddCommand(newPREditCmd(ctx))
	cmd.AddCommand(newPRMergeCmd(ctx))
	cmd.AddCommand(newPRCloseCmd(ctx))
	cmd.AddCommand(newPRReopenCmd(ctx))
	cmd.AddCommand(newPRDiffCmd(ctx))
	cmd.AddCommand(newPRCommentCmd(ctx))
	cmd.AddCommand(newPRReviewCmd(ctx))
	cmd.AddCommand(newPRCheckoutCmd(ctx))
	return cmd
}

// newPRListCmd는 `GET $P/pullrequests`를 감싼다. 서버가 작성자, 담당자, 리뷰 요청자, 라벨,
// 검색어 조건과 쪽 나누기를 지원하므로 모두 서버에 맡기고(-L/--limit은 pageSize) 클라이언트에서
// 자르지 않는다. 라벨은 이름을 받아 프로젝트의 라벨 번호로 바꿔 보낸다.
func newPRListCmd(ctx *cmdContext) *cobra.Command {
	var repo, state, author, assignee, reviewRequested, search, jsonFields string
	var createdSince, createdUntil, updatedBefore, mergedSince, mergedUntil, sortBy string
	var labels []string
	var limit, page int
	var web bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "풀 리퀘스트 목록을 조회한다",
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
				return openWeb(cmd, weburl.PullRequestList(server, owner, project))
			}

			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			if strings.TrimSpace(state) == "" && (mergedSince != "" || mergedUntil != "") {
				state = "merged" // 생략하면 서버는 열린 것만 주는데, 열린 요청에는 병합한 때가 없다
			}
			opts := api.PullRequestListOptions{
				State: state, Query: search, Author: author, Assignee: assignee,
				ReviewRequested: reviewRequested, Page: page, Limit: limit,
				CreatedSince: createdSince, CreatedUntil: createdUntil, UpdatedBefore: updatedBefore, MergedSince: mergedSince, MergedUntil: mergedUntil, Sort: sortBy,
			}
			if labels := nonBlank(labels); len(labels) > 0 {
				ids, err := client.ResolveLabelIDs(cmd.Context(), owner, project, labels)
				if err != nil {
					return err
				}
				opts.LabelIDs = ids
			}
			result, err := client.ListPullRequests(cmd.Context(), owner, project, opts)
			if err != nil {
				return err
			}
			morePages(cmd, result.Page, result.TotalPages, result.TotalCount)
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, result.Items, jsonFields)
			}
			if len(result.Items) == 0 {
				if !pastEnd(result.Page, result.TotalPages) { // 있으면 [morePages]가 마지막 쪽을 알렸다
					fmt.Fprintln(cmd.OutOrStdout(), "풀 리퀘스트가 없습니다.")
				}
				return nil
			}
			for _, pr := range result.Items {
				fmt.Fprintf(cmd.OutOrStdout(), "#%d\t%s\t%s\n", pr.Number, pr.State, oneLine(pr.Title))
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().StringVar(&state, "state", "", "상태로 필터링 (open, closed, merged, all. closed는 병합된 것을 포함)")
	cmd.Flags().StringVar(&createdSince, "created-since", "", "이 시각 이상에 만든 것만 (2026-02-01은 UTC 0시, 또는 ISO-8601)")
	cmd.Flags().StringVar(&createdUntil, "created-until", "", "이 시각 미만에 만든 것만")
	cmd.Flags().StringVar(&updatedBefore, "updated-before", "", "마지막 갱신이 이 시각 미만인 오래된 것만")
	cmd.Flags().StringVar(&mergedSince, "merged-since", "", "이 시각 이상에 병합된 것만 (--state를 생략하면 merged로 본다)")
	cmd.Flags().StringVar(&mergedUntil, "merged-until", "", "이 시각 미만에 병합된 것만 (--state를 생략하면 merged로 본다)")
	cmd.Flags().StringVar(&sortBy, "sort", "", "정렬 (updated 또는 created, 내림차순)")
	cmd.Flags().StringVar(&author, "author", "", "보낸 사람 로그인ID로 필터링")
	cmd.Flags().StringVar(&assignee, "assignee", "", "담당자 로그인ID로 필터링")
	cmd.Flags().StringVar(&reviewRequested, "review-requested", "", "리뷰를 요청받은 사람의 로그인ID로 필터링")
	cmd.Flags().StringVar(&search, "search", "", "제목, 본문, 커밋 메시지, 리뷰 댓글에서 찾을 낱말")
	cmd.Flags().StringArrayVar(&labels, "label", nil, "라벨 이름으로 필터링 (반복 지정하면 모두 가진 풀 리퀘스트만)")
	cmd.Flags().IntVarP(&limit, "limit", "L", 0, "한 쪽의 개수 (서버 pageSize, 1에서 100, 생략 시 서버 기본값)")
	cmd.Flags().IntVar(&page, "page", 0, "쪽 번호 (1부터, 생략 시 1)")
	jsonFlag(cmd, &jsonFields, "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json number,title,state)")
	jsonNames(cmd, api.PullRequest{})
	cmd.Flags().BoolVar(&web, "web", false, "API 호출 대신 풀 리퀘스트 목록 웹 페이지를 브라우저로 연다")
	allowBlank(cmd, "state", "created-since", "created-until", "updated-before", "merged-since", "merged-until", "sort", "author", "assignee", "review-requested", "search", "label")
	return cmd
}

func newPRViewCmd(ctx *cmdContext) *cobra.Command {
	var repo, jsonFields string
	var web bool
	cmd := &cobra.Command{
		Use:   "view <number>",
		Short: "풀 리퀘스트 하나를 조회한다",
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
				return openWeb(cmd, weburl.PullRequest(server, owner, project, number))
			}

			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			pr, err := client.GetPullRequest(cmd.Context(), owner, project, number)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, pr, jsonFields)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "#%d %s\n상태: %s\n%s -> %s\n\n%s\n",
				pr.Number, oneLine(pr.Title), pr.State, nameText(pr.FromBranch), nameText(pr.ToBranch), bodyText(cmd, pr.Body))
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	jsonFlag(cmd, &jsonFields, "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json number,title,state)")
	jsonNames(cmd, api.PullRequest{}, "authorFirstTime")
	cmd.Flags().BoolVar(&web, "web", false, "API 호출 대신 풀 리퀘스트 웹 페이지를 브라우저로 연다")
	return cmd
}

// newPRCreateCmd — gh pr create는 로컬 git 체크아웃의 브랜치만으로 동작하지만, yona는
// 보내는(from) 프로젝트를 명시해야 한다. "owner/project" 형식의 --from을 받아 서버가 요구하는
// fromProject({owner, name})로 그대로 보낸다(번호를 조회할 필요가 없다).
func newPRCreateCmd(ctx *cmdContext) *cobra.Command {
	var repo, title, body, from, fromBranch, toBranch string
	cmd := &cobra.Command{
		Use:   "create",
		Short: "새 풀 리퀘스트를 만든다",
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := resolveRepo(cmd, repo)
			if err != nil {
				return err
			}
			if title == "" || from == "" || fromBranch == "" || toBranch == "" {
				return fmt.Errorf("--title, --from, --from-branch, --to-branch는 모두 필수입니다")
			}
			fromOwner, fromProject, err := parseRepo(from)
			if err != nil {
				return fmt.Errorf("--from 형식이 올바르지 않습니다: %w", err)
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			pr, err := client.CreatePullRequest(cmd.Context(), owner, project, api.CreatePullRequestRequest{
				Title: title, Body: body, FromProject: &api.ProjectRef{Owner: fromOwner, Name: fromProject},
				FromBranch: fromBranch, ToBranch: toBranch,
			})
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "풀 리퀘스트 #%d 생성됨: %s\n", pr.Number, oneLine(pr.Title))
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상(to) 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().StringVar(&title, "title", "", "제목 (필수)")
	cmd.Flags().StringVar(&body, "body", "", "본문")
	cmd.Flags().StringVar(&from, "from", "", `fork(from) 프로젝트, "owner/project" 형식 (필수)`)
	cmd.Flags().StringVar(&fromBranch, "from-branch", "", "fork(from) 브랜치 (필수)")
	cmd.Flags().StringVar(&toBranch, "to-branch", "", "대상(to) 브랜치 (필수)")
	_ = cmd.MarkFlagRequired("title")
	_ = cmd.MarkFlagRequired("from")
	_ = cmd.MarkFlagRequired("from-branch")
	_ = cmd.MarkFlagRequired("to-branch")
	return cmd
}

// newPREditCmd는 제목/본문(`PATCH $P/pullrequests/{n}`)과 담당자(`POST .../assignees`), 라벨
// (`POST .../labels`)을 함께 다룬다. 서버가 보낸 항목만 고치므로 제목을 생략해도 현재 값을 읽어 올
// 필요가 없다. 담당자는 로그인 ID 배열로 보내며(한 명까지) --remove-assignee는 빈 배열이다. 라벨은
// 이름을 프로젝트의 라벨 번호로 바꿔 붙일 것과 뗄 것을 한 번에 보낸다. 리뷰어는 사람이나 팀이다.
func newPREditCmd(ctx *cmdContext) *cobra.Command {
	var repo, title, body, assignee string
	var removeAssignee bool
	var addLabels, removeLabels, addReviewers, removeReviewers []string
	cmd := &cobra.Command{
		Use:   "edit <number>",
		Short: "풀 리퀘스트 제목/본문/담당자/라벨/리뷰어를 수정한다",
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
			if !retitled && !rewritten && assignee == "" && !removeAssignee && len(addLabels) == 0 && len(removeLabels) == 0 &&
				len(addReviewers) == 0 && len(removeReviewers) == 0 {
				return fmt.Errorf("--title, --body, --assignee, --remove-assignee, --add-label, --remove-label, --add-reviewer, --remove-reviewer 중 하나는 지정해야 합니다")
			}
			if assignee != "" && removeAssignee {
				return fmt.Errorf("--assignee와 --remove-assignee는 함께 쓸 수 없습니다")
			}
			// 리뷰어는 마지막에 보내므로 모양이 틀린 팀은 앞의 것을 바꾸기 전에 거른다.
			for _, reviewer := range append(splitList(addReviewers), splitList(removeReviewers)...) {
				if strings.Contains(reviewer, "/") {
					if _, _, err := parseTeam(reviewer); err != nil {
						return err
					}
				}
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}

			// 담당자나 라벨이 틀렸을 때 앞의 것만 바뀌지 않도록 먼저 확인한다.
			if assignee != "" {
				if assignee, err = client.ResolvePullRequestAssignee(cmd.Context(), owner, project, number, assignee); err != nil {
					return err
				}
			}
			var attach, detach []int64
			if len(addLabels) > 0 {
				if attach, err = client.ResolveIssueLabels(cmd.Context(), owner, project, addLabels); err != nil {
					return err
				}
			}
			if len(removeLabels) > 0 {
				if detach, err = client.ResolveLabelIDs(cmd.Context(), owner, project, removeLabels); err != nil {
					return err
				}
			}

			// 항목마다 요청이 나뉘므로 도중에 거절되면 이미 바꾼 것을 함께 알린다.
			var changed []string
			failed := func(err error) error {
				if len(changed) == 0 {
					return err
				}
				return fmt.Errorf("%s은(는) 바꿨지만 나머지는 바꾸지 못했습니다: %w", strings.Join(changed, ", "), err)
			}
			if retitled || rewritten {
				req := api.UpdatePullRequestRequest{}
				var parts []string
				if retitled {
					req.Title = &title
					parts = append(parts, "제목")
				}
				if rewritten {
					req.Body = &body
					parts = append(parts, "본문")
				}
				if _, err := client.UpdatePullRequest(cmd.Context(), owner, project, number, req); err != nil {
					return failed(err)
				}
				changed = append(changed, parts...)
			}

			if removeAssignee || assignee != "" {
				var assignees []string
				if assignee != "" {
					assignees = []string{assignee}
				}
				if _, err := client.SetPullRequestAssignees(cmd.Context(), owner, project, number, assignees); err != nil {
					return failed(err)
				}
				changed = append(changed, "담당자")
			}

			if len(addLabels) > 0 || len(removeLabels) > 0 {
				if _, err := client.ChangePullRequestLabels(cmd.Context(), owner, project, number, attach, detach); err != nil {
					return failed(err)
				}
				changed = append(changed, "라벨")
			}

			// 리뷰어는 서버가 하나씩 받으므로 요청과 취소를 따로 보낸다. 하나가 거절되어도 나머지는 마저 보낸다.
			var refused []error
			for _, reviewer := range splitList(addReviewers) {
				if _, err := client.RequestPullRequestReviewer(cmd.Context(), owner, project, number, reviewer); err != nil {
					refused = append(refused, fmt.Errorf("리뷰어 %s 요청 실패: %w", reviewer, err))
				} else {
					changed = append(changed, "리뷰어 "+reviewer+" 요청")
				}
			}
			for _, reviewer := range splitList(removeReviewers) {
				if _, err := client.CancelPullRequestReviewer(cmd.Context(), owner, project, number, reviewer); err != nil {
					refused = append(refused, fmt.Errorf("리뷰어 %s 요청 취소 실패: %w", reviewer, err))
				} else {
					changed = append(changed, "리뷰어 "+reviewer+" 요청 취소")
				}
			}
			if len(refused) > 0 {
				return failed(errors.Join(refused...))
			}

			fmt.Fprintf(cmd.OutOrStdout(), "풀 리퀘스트 #%d을(를) 수정했습니다.\n", number)
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().StringVar(&title, "title", "", "새 제목")
	cmd.Flags().StringVar(&body, "body", "", "새 본문 (빈 값을 주면 본문을 비운다)")
	cmd.Flags().StringVar(&assignee, "assignee", "", "담당자로 지정할 로그인ID (한 명까지)")
	cmd.Flags().BoolVar(&removeAssignee, "remove-assignee", false, "담당자 지정을 해제한다")
	cmd.Flags().StringArrayVar(&addLabels, "add-label", nil, "추가할 라벨 이름 (반복 지정 가능)")
	cmd.Flags().StringArrayVar(&removeLabels, "remove-label", nil, "제거할 라벨 이름 (반복 지정 가능)")
	cmd.Flags().StringArrayVar(&addReviewers, "add-reviewer", nil, "리뷰를 요청할 로그인ID나 팀(조직/팀, Yona 2.1 이상) (반복 지정 또는 쉼표로 구분)")
	cmd.Flags().StringArrayVar(&removeReviewers, "remove-reviewer", nil, "리뷰 요청을 취소할 로그인ID나 팀(조직/팀, Yona 2.1 이상) (반복 지정 또는 쉼표로 구분)")
	return cmd
}

// nonBlank는 빈 값을 뺀 목록이다.
func nonBlank(values []string) []string {
	return slices.DeleteFunc(slices.Clone(values), func(v string) bool { return strings.TrimSpace(v) == "" })
}

// splitList는 반복 지정한 값 각각을 쉼표로 나눠 공백을 걷어낸 하나의 목록으로 편다.
func splitList(values []string) []string {
	var out []string
	for _, v := range values {
		for _, part := range strings.Split(v, ",") {
			if part = strings.TrimSpace(part); part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}

func newPRMergeCmd(ctx *cmdContext) *cobra.Command {
	var repo, method, commitTitle, commitMessage, jsonFields string
	cmd := &cobra.Command{
		Use:   "merge <number>",
		Short: "풀 리퀘스트를 머지한다",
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
			if method != "" && method != "merge" && method != "squash" && method != "rebase" {
				return fmt.Errorf("--method는 merge, squash, rebase 중 하나여야 합니다 (입력값: %q)", method)
			}
			for _, name := range []string{"commit-title", "commit-message"} {
				if method == "rebase" && strings.TrimSpace(cmd.Flag(name).Value.String()) != "" {
					return fmt.Errorf("--%s은(는) --method rebase와 함께 쓸 수 없습니다. 리베이스는 커밋을 그대로 옮깁니다", name)
				}
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			// 충돌하거나 규칙 묶음의 조건에 걸리면 서버가 409와 이유를 돌려주므로 오류로 전달된다.
			merged, err := client.MergePullRequestWith(cmd.Context(), owner, project, number, api.MergeOptions{Method: method, CommitTitle: commitTitle, CommitMessage: commitMessage})
			if err != nil {
				return err
			}
			if text(merged.MergeMethod) == "rebase" && (commitTitle != "" || commitMessage != "") {
				fmt.Fprintln(cmd.ErrOrStderr(), "! 이 프로젝트의 기본 방식인 리베이스로 병합해 준 커밋 제목과 본문은 쓰지 않았습니다.")
			}
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, merged, jsonFields)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "풀 리퀘스트 #%d을(를) 머지했습니다.\n", number)
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().StringVar(&method, "method", "", "병합 방식 (merge, squash, rebase. 생략하면 프로젝트의 기본 방식)")
	cmd.Flags().StringVar(&commitTitle, "commit-title", "", "병합 커밋(스쿼시)의 제목")
	cmd.Flags().StringVar(&commitMessage, "commit-message", "", "병합 커밋(스쿼시)의 본문")
	jsonFlag(cmd, &jsonFields, "병합한 풀 리퀘스트에서 콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json state,mergeMethod,mergedCommitIdTo)")
	jsonNames(cmd, api.PullRequest{}, "authorFirstTime")
	return cmd
}

// newPRCloseCmd/newPRReopenCmd는 "gh pr close"/"gh pr reopen" 대응이며
// `POST $P/pullrequests/{number}/close|reopen`을 감싼다.
func newPRCloseCmd(ctx *cmdContext) *cobra.Command {
	var repo string
	cmd := &cobra.Command{
		Use:   "close <number>",
		Short: "풀 리퀘스트를 닫는다",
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
			if _, err := client.ClosePullRequest(cmd.Context(), owner, project, number); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "풀 리퀘스트 #%d을(를) 닫았습니다.\n", number)
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	return cmd
}

func newPRReopenCmd(ctx *cmdContext) *cobra.Command {
	var repo string
	cmd := &cobra.Command{
		Use:   "reopen <number>",
		Short: "닫힌 풀 리퀘스트를 다시 연다",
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
			if _, err := client.ReopenPullRequest(cmd.Context(), owner, project, number); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "풀 리퀘스트 #%d을(를) 다시 열었습니다.\n", number)
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	return cmd
}

// newPRDiffCmd는 "gh pr diff" 대응이며 `GET $P/pullrequests/{number}/files`를 감싼다. 응답의 파일
// 마다 변경 종류(status), 이전 경로(oldPath), 경로(path)와 통합 diff(patch)가 있어 요약 헤더 뒤에
// patch를 그대로 보여 준다. 이진 파일이거나 너무 커서 patch가 없으면 헤더만 보여 준다.
func newPRDiffCmd(ctx *cmdContext) *cobra.Command {
	var repo, jsonFields string
	cmd := &cobra.Command{
		Use:   "diff <number>",
		Short: "풀 리퀘스트의 변경된 파일과 내용을 보여준다",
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
			files, err := client.GetPullRequestFiles(cmd.Context(), owner, project, number)
			if err != nil {
				return err
			}
			if len(files) == 0 {
				pr, err := client.GetPullRequest(cmd.Context(), owner, project, number)
				if err != nil {
					return err
				}
				if pr.IsConflict {
					return fmt.Errorf("충돌이 있어 서버가 변경을 계산하지 못합니다. 충돌을 푼 뒤 다시 부르세요")
				}
				if text(pr.MergedCommitIDFrom) == "" || text(pr.MergedCommitIDTo) == "" {
					return fmt.Errorf("서버가 변경을 아직 계산하지 않았거나 계산할 수 없습니다. 방금 만들거나 고쳤으면 잠시 뒤에 다시 부르세요")
				}
			}
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, files, jsonFields)
			}
			if len(files) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "변경된 파일이 없습니다.")
				return nil
			}
			for _, f := range files {
				oldPath := text(f.OldPath)
				if oldPath == "" {
					oldPath = f.Path
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s -> %s\t+%d -%d\n", f.Status, textsafe.VisibleName(oldPath), textsafe.VisibleName(f.Path), f.Additions, f.Deletions)
				if f.Binary {
					fmt.Fprintln(cmd.OutOrStdout(), "(이진 파일)")
				}
				if patch := text(f.Patch); patch != "" {
					fmt.Fprintln(cmd.OutOrStdout(), verbatim(cmd, patch))
				}
				if f.Truncated {
					fmt.Fprintln(cmd.OutOrStdout(), "(변경이 너무 커서 보여 줄 수 없습니다. 줄 수도 정확하지 않을 수 있습니다. pr checkout으로 받아 git으로 보세요)")
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	jsonFlag(cmd, &jsonFields, "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json path,oldPath,status,patch)")
	jsonNames(cmd, api.PullRequestFile{})
	return cmd
}

// newPRCommentCmd는 "gh pr comment" 대응이며 `POST $P/pullrequests/{number}/comments`를 감싼다.
// 파일 경로와 줄 범위를 주지 않으므로 변경 전체에 다는 스레드 댓글이 된다(줄 댓글은 `yona api`로
// 직접 보낸다).
func newPRCommentCmd(ctx *cmdContext) *cobra.Command {
	var repo, body string
	cmd := &cobra.Command{
		Use:   "comment <number>",
		Short: "풀 리퀘스트에 댓글을 남긴다",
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
			if _, err := client.AddPullRequestComment(cmd.Context(), owner, project, number, api.PullRequestCommentRequest{Body: body}); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "풀 리퀘스트 #%d에 댓글을 남겼습니다.\n", number)
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().StringVar(&body, "body", "", "댓글 내용 (필수)")
	_ = cmd.MarkFlagRequired("body")
	return cmd
}

// reviewVerdictLabels는 서버의 리뷰 판정 값(`APPROVED`, `CHANGES_REQUESTED`, `COMMENTED`)을
// 사용자에게 보여줄 한국어 문구로 옮긴다.
var reviewVerdictLabels = map[string]string{
	api.ReviewApproved:         "승인",
	api.ReviewChangesRequested: "변경 요청",
	api.ReviewCommented:        "코멘트",
}

// newPRReviewCmd는 `POST $P/pullrequests/{n}/reviews`로 판정을 제출한다. --approve/
// --request-changes/--comment(+--body) 중 정확히 하나를 지정해야 하며(`gh pr review`와 같은 관례),
// 서버의 `verdict` 값은 APPROVED, CHANGES_REQUESTED, COMMENTED이다. 리뷰어 지정은 이 명령이 아니라
// `pr edit --add-reviewer/--remove-reviewer`가 맡는다.
func newPRReviewCmd(ctx *cmdContext) *cobra.Command {
	var repo, body string
	var approve, requestChanges, comment bool
	cmd := &cobra.Command{
		Use:   "review <number>",
		Short: "--approve/--request-changes/--comment로 풀 리퀘스트에 리뷰 판정을 제출한다",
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

			verdictFlagCount := 0
			var verdict string
			if approve {
				verdictFlagCount++
				verdict = api.ReviewApproved
			}
			if requestChanges {
				verdictFlagCount++
				verdict = api.ReviewChangesRequested
			}
			if comment {
				verdictFlagCount++
				verdict = api.ReviewCommented
			}
			if verdictFlagCount == 0 {
				return fmt.Errorf("--approve, --request-changes, --comment 중 하나를 지정해야 합니다 (리뷰어 지정은 pr edit --add-reviewer)")
			}
			if verdictFlagCount > 1 {
				return fmt.Errorf("--approve, --request-changes, --comment 중 하나만 지정할 수 있습니다")
			}
			// Request changes/Comment는 이유/의견을 남기는 판정이라 본문이 필수다. Approve는 본문 없이도 된다.
			if (verdict == api.ReviewChangesRequested || verdict == api.ReviewCommented) && strings.TrimSpace(body) == "" {
				return fmt.Errorf("--request-changes/--comment에는 --body가 필수입니다")
			}

			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			if _, err := client.SubmitPullRequestReview(cmd.Context(), owner, project, number, api.SubmitPullRequestReviewRequest{Verdict: verdict, Body: body}); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "풀 리퀘스트 #%d에 %s 판정을 제출했습니다.\n", number, reviewVerdictLabels[verdict])
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().BoolVar(&approve, "approve", false, "이 풀 리퀘스트를 승인(Approve)한다")
	cmd.Flags().BoolVar(&requestChanges, "request-changes", false, "변경을 요청(Request changes)한다 (--body 필수)")
	cmd.Flags().BoolVar(&comment, "comment", false, "판정 없이 코멘트만 남긴다(Comment) (--body 필수)")
	cmd.Flags().StringVar(&body, "body", "", "리뷰 본문(Approve는 선택, Request changes/Comment는 필수)")
	return cmd
}

// planCheckout은 "yona pr checkout"이 git fetch/checkout에 쓸 remote URL/브랜치/로컬 브랜치
// 이름을 계산하는 순수 함수다(테스트하기 쉽도록 git 실행과 분리). 풀 리퀘스트는 GitHub의
// refs/pull/N/head 같은 특수 ref가 아니라 실제 fromProject(owner/name)/fromBranch(평범한 브랜치)라
// 복제 주소만 계산하면 된다. 서버의 Git smart-HTTP 주소는 `{서버}/{owner}/{name}`이다(접두사나
// `.git` 접미사가 없다). 브랜치는 `feature`와 `refs/heads/feature` 모두 올 수 있어 앞 접두사를 뗀다.
func planCheckout(pr *api.PullRequest, baseURL string, number int64) (remoteURL, branch, localBranch string, err error) {
	fromOwner := pr.FromProject.Owner
	fromName := pr.FromProject.Name
	fromBranch := strings.TrimPrefix(pr.FromBranch, "refs/heads/")
	if fromOwner == "" || fromName == "" || fromBranch == "" {
		return "", "", "", fmt.Errorf("서버 응답에서 fromProject/fromBranch를 확인할 수 없습니다")
	}
	remoteURL = strings.TrimRight(baseURL, "/") + "/" + fromOwner + "/" + fromName
	localBranch = fmt.Sprintf("pr-%d", number)
	return remoteURL, fromBranch, localBranch, nil
}

// newPRCheckoutCmd는 "gh pr checkout" 대응이다. 풀 리퀘스트 조회 외에 서버 API가 필요 없고
// "git fetch <fromProject 복제 주소> <fromBranch>" + "git checkout -B pr-<number> FETCH_HEAD"로
// 구현한다.
func newPRCheckoutCmd(ctx *cmdContext) *cobra.Command {
	var repo string
	var force bool
	cmd := &cobra.Command{
		Use:   "checkout <number>",
		Short: "풀 리퀘스트의 브랜치를 로컬로 체크아웃한다",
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
			pr, err := client.GetPullRequest(cmd.Context(), owner, project, number)
			if err != nil {
				return err
			}
			target, err := client.GetProject(cmd.Context(), owner, project)
			if err != nil {
				return err
			}
			if target.VCS != "" && !strings.EqualFold(target.VCS, "GIT") {
				return fmt.Errorf("pr checkout은 Git 저장소만 받습니다. 이 프로젝트는 %s입니다", target.VCS)
			}
			remoteURL, branch, localBranch, err := planCheckout(pr, client.BaseURL, number)
			if err != nil {
				return err
			}
			// --token이나 YONA_TOKEN은 git의 자격 증명 도우미가 모르고, 저장된 토큰도 도우미를 설정하지 않았거나 못 했을 수 있으므로
			// 늘 이 호출에 준다
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			login := &gitutil.Login{Token: client.Token}
			if saved := cfg.Hosts[client.BaseURL]; saved.Token == client.Token {
				login.User = saved.User
			}
			if login.User == "" {
				me, err := client.GetCurrentUser(cmd.Context())
				if err != nil {
					return err
				}
				login.User = me.LoginID
			}
			if err := gitutil.FetchBranch(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), remoteURL, branch, login); err != nil {
				return err
			}
			if err := gitutil.CheckoutNewBranchFromFetchHead(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), remoteURL, localBranch, force, login); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "풀 리퀘스트 #%d을(를) 로컬 브랜치 %s(으)로 체크아웃했습니다.\n", number, localBranch)
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().BoolVar(&force, "force", false, "로컬 브랜치에만 있는 커밋을 버리고 다시 받는다")
	return cmd
}
