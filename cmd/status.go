package cmd

import (
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yona-projects/yona-cli/internal/api"
)

// newStatusCmd는 "gh status" 대응이며 `GET /user/status`를 감싼다. 최상위 커맨드로 서브커맨드 없이
// 바로 실행된다. 담당 이슈, 담당 풀 리퀘스트, 리뷰 요청, 멘션된 이슈를 한 화면에 보여 주고 이전
// 서버의 저장소 활동(`repositoryActivity`) 자리에는 최근 알림(`notifications`)을 보여 준다. 구역의
// 항목은 열린 것이고 열림/닫힘 수는 읽을 수 있는 것만 센 값이다. gh status처럼 쪽 나누기와 상태
// 조건은 두지 않는다.
func newStatusCmd(ctx *cmdContext) *cobra.Command {
	var jsonFields string
	cmd := &cobra.Command{
		Use:   "status",
		Short: "내가 담당/리뷰요청받은 이슈·PR과 최근 알림을 한 화면에 보여준다",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			status, err := client.GetUserStatus(cmd.Context())
			if err != nil {
				return err
			}
			// 서버는 구역마다 최근의 것 몇 건만 준다. 전체로 알지 않게 알린다
			for _, section := range []struct {
				name, heading string
				open, shown   int
			}{
				{"assignedIssues", "담당 이슈", status.AssignedIssues.OpenCount, len(status.AssignedIssues.Items)},
				{"assignedPullRequests", "담당 풀 리퀘스트", status.AssignedPullRequests.OpenCount, len(status.AssignedPullRequests.Items)},
				{"reviewRequests", "리뷰 요청", status.ReviewRequests.OpenCount, len(status.ReviewRequests.Items)},
				{"mentionedIssues", "멘션된 이슈", status.MentionedIssues.OpenCount, len(status.MentionedIssues.Items)},
			} {
				if section.open > section.shown && showsAny(cmd, jsonFields, section.name) {
					fmt.Fprintf(cmd.ErrOrStderr(), "%s: 보이지 않은 열린 것이 %d건 더 있습니다.\n", section.heading, section.open-section.shown)
				}
			}
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, status, jsonFields)
			}

			out := cmd.OutOrStdout()
			printStatusSection(out, "담당 이슈 (Assigned Issues)", status.AssignedIssues.OpenCount, status.AssignedIssues.ClosedCount, issueLines(client.BaseURL, status.AssignedIssues.Items))
			printStatusSection(out, "담당 풀 리퀘스트 (Assigned Pull Requests)", status.AssignedPullRequests.OpenCount, status.AssignedPullRequests.ClosedCount, pullRequestLines(status.AssignedPullRequests.Items))
			printStatusSection(out, "리뷰 요청 (Review Requests)", status.ReviewRequests.OpenCount, status.ReviewRequests.ClosedCount, pullRequestLines(status.ReviewRequests.Items))
			printStatusSection(out, "멘션된 이슈 (Mentions)", status.MentionedIssues.OpenCount, status.MentionedIssues.ClosedCount, issueLines(client.BaseURL, status.MentionedIssues.Items))

			fmt.Fprintf(out, "\n최근 알림 (Notifications)\n")
			if len(status.Notifications) == 0 {
				fmt.Fprintf(out, "  (없음)\n")
			}
			for _, n := range status.Notifications {
				fmt.Fprintf(out, "  [%s] %s\n", n.Type, oneLine(n.Title))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&jsonFields, "json", "", "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json assignedIssues,reviewRequests)")
	jsonNames(cmd, api.UserStatus{})
	return cmd
}

func issueLines(server string, issues []api.IssueSummary) []string {
	lines := make([]string, 0, len(issues))
	for _, issue := range issues {
		lines = append(lines, fmt.Sprintf("%s#%d\t%s", projectOf(server, issue.URL), issue.Number, oneLine(issue.Title)))
	}
	return lines
}

// projectOf는 이슈의 화면 주소(`{서버의 하위 경로}/{owner}/{project}/issue/{번호}`)에서 owner/project를 읽는다. 여러
// 프로젝트의 이슈가 섞인 목록에서 어느 프로젝트의 것인지 알리는 데 쓴다. 소유자는 서브 조직(`조직/서브조직`)일 수
// 있으므로 server의 하위 경로를 떼고 남은 것을 모두 쓴다. 모양이 다르면 빈 문자열이다.
func projectOf(server, issueURL string) string {
	u, err := url.Parse(issueURL)
	base, baseErr := url.Parse(server)
	if err != nil || baseErr != nil {
		return ""
	}
	path, ok := strings.CutPrefix(u.Path, strings.TrimRight(base.Path, "/")+"/")
	parts := strings.Split(path, "/")
	if n := len(parts); ok && n >= 4 && parts[n-2] == "issue" {
		return strings.Join(parts[:n-2], "/")
	}
	return ""
}

func pullRequestLines(prs []api.PullRequest) []string {
	lines := make([]string, 0, len(prs))
	for _, pr := range prs {
		lines = append(lines, fmt.Sprintf("%s/%s#%d\t%s", pr.ToProject.Owner, pr.ToProject.Name, pr.Number, oneLine(pr.Title)))
	}
	return lines
}

func printStatusSection(out io.Writer, heading string, open, closed int, lines []string) {
	fmt.Fprintf(out, "%s (열림 %d / 닫힘 %d)\n", heading, open, closed)
	if len(lines) == 0 {
		fmt.Fprintf(out, "  (없음)\n")
	}
	for _, line := range lines {
		fmt.Fprintf(out, "  %s\n", line)
	}
}
