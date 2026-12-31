package cmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/yona-projects/yona-cli/internal/api"
	"github.com/yona-projects/yona-cli/internal/textsafe"
)

// newWikiCmd는 yona 서버의 프로젝트 위키 REST(X-17, D-60, ExternalWikiApiController)를 감싼다. 위키
// 페이지는 DB가 아니라 그 프로젝트의 별도 bare git 저장소("<owner>/<project>.wiki.git") 안의
// 마크다운 파일이다. 페이지는 제목으로 가리키며(공백과 하이픈은 같은 페이지) 하위 경로(슬래시)는
// 아직 지원하지 않는다. gh CLI에는 위키 명령이 없어 tag/label 명령과 같은 형태로 설계했다.
func newWikiCmd(ctx *cmdContext) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "wiki",
		Short: "프로젝트 위키 페이지 조회/생성/수정/삭제/히스토리",
		Long: "프로젝트 위키 페이지를 다룬다.\n\n" +
			"페이지는 제목으로 가리킨다. 제목의 공백은 페이지 이름에서 하이픈이 되며 두 표기는 같은 페이지다.\n" +
			"읽기는 프로젝트를 읽을 수 있으면 되고, 만들기와 수정과 삭제는 프로젝트 구성원이어야 한다.",
	}
	cmd.AddCommand(newWikiListCmd(ctx))
	cmd.AddCommand(newWikiViewCmd(ctx))
	cmd.AddCommand(newWikiCreateCmd(ctx))
	cmd.AddCommand(newWikiEditCmd(ctx))
	cmd.AddCommand(newWikiDeleteCmd(ctx))
	cmd.AddCommand(newWikiHistoryCmd(ctx))
	cmd.AddCommand(newWikiDiffCmd(ctx))
	cmd.AddCommand(newWikiCompareCmd(ctx))
	cmd.AddCommand(newWikiAttachCmd(ctx))
	cmd.AddCommand(newWikiFileCmd(ctx))
	return cmd
}

// readContentInput은 --content(리터럴 문자열)와 --content-file(파일 경로, "-"는 표준입력) 중
// 정확히 하나만 허용한다 — yona api 명령의 --input 관례(cmd/api.go)와 동일하다.
func readContentInput(cmd *cobra.Command, content, contentFile string) (string, error) {
	hasContent := cmd.Flags().Changed("content")
	hasFile := contentFile != ""
	if hasContent && hasFile {
		return "", fmt.Errorf("--content와 --content-file은 함께 쓸 수 없습니다")
	}
	if hasFile {
		if contentFile == "-" {
			data, err := io.ReadAll(cmd.InOrStdin())
			if err != nil {
				return "", fmt.Errorf("표준입력을 읽을 수 없습니다: %w", err)
			}
			return utf8Text("표준입력", data)
		}
		data, err := os.ReadFile(contentFile)
		if err != nil {
			return "", fmt.Errorf("--content-file을 읽을 수 없습니다(%s): %w", contentFile, err)
		}
		return utf8Text(contentFile, data)
	}
	return content, nil
}

func newWikiListCmd(ctx *cmdContext) *cobra.Command {
	var repo, query, jsonFields string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "위키 페이지 목록을 조회한다(--query로 제목 검색)",
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := resolveRepo(cmd, repo)
			if err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			pages, err := client.ListWikiPages(cmd.Context(), owner, project, query)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, pages, jsonFields)
			}
			if len(pages) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "위키 페이지가 없습니다.")
				return nil
			}
			for _, p := range pages {
				fmt.Fprintln(cmd.OutOrStdout(), nameText(p.Title))
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().StringVar(&query, "query", "", "제목 부분일치 검색어(생략하면 전체 목록)")
	jsonFlag(cmd, &jsonFields, "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json name,title)")
	jsonNames(cmd, api.WikiPageRef{})
	allowBlank(cmd, "query")
	return cmd
}

func newWikiViewCmd(ctx *cmdContext) *cobra.Command {
	var repo, revision, jsonFields string
	cmd := &cobra.Command{
		Use:   "view <title>",
		Short: "위키 페이지 원문을 조회한다(--revision으로 옛 시점의 내용)",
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
			page, err := client.GetWikiPage(cmd.Context(), owner, project, args[0], revision)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, page, jsonFields)
			}
			return writeRaw(cmd, []byte(page.Content))
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().StringVar(&revision, "revision", "", "읽을 시점의 커밋 번호(앞부분만 가능, 생략하면 최신)")
	jsonFlag(cmd, &jsonFields, "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json name,title,content,lastCommit)")
	jsonNames(cmd, api.WikiPage{})
	return cmd
}

func newWikiCreateCmd(ctx *cmdContext) *cobra.Command {
	var repo, content, contentFile, message string
	cmd := &cobra.Command{
		Use:   "create <title>",
		Short: "새 위키 페이지를 만든다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := resolveRepo(cmd, repo)
			if err != nil {
				return err
			}
			body, err := readContentInput(cmd, content, contentFile)
			if err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			page, err := client.CreateWikiPage(cmd.Context(), owner, project, api.CreateWikiPageRequest{
				Title: args[0], Content: body, Message: message,
			})
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "위키 페이지 %q 생성됨 (이름: %s)\n", page.Title, page.Name)
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().StringVar(&content, "content", "", "페이지 본문(마크다운) 리터럴 문자열(생략하면 빈 페이지)")
	cmd.Flags().StringVar(&contentFile, "content-file", "", `페이지 본문을 파일에서 읽는다("-"는 표준입력). --content와 함께 쓸 수 없다`)
	cmd.Flags().StringVar(&message, "message", "", `커밋 메시지(생략하면 "Create <이름>")`)
	allowBlank(cmd, "message")
	return cmd
}

func newWikiEditCmd(ctx *cmdContext) *cobra.Command {
	var repo, newTitle, content, contentFile, message string
	cmd := &cobra.Command{
		Use:   "edit <title>",
		Short: "위키 페이지를 수정한다(--new-title을 주면 이름 바꾸기까지 한 커밋으로 반영)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := resolveRepo(cmd, repo)
			if err != nil {
				return err
			}
			hasContent := cmd.Flags().Changed("content") || contentFile != ""
			if !hasContent && newTitle == "" {
				return fmt.Errorf("--new-title 또는 --content/--content-file 중 하나는 지정해야 합니다")
			}
			req := api.UpdateWikiPageRequest{Message: message}
			if hasContent {
				body, err := readContentInput(cmd, content, contentFile)
				if err != nil {
					return err
				}
				req.Content = &body
			}
			if newTitle != "" {
				req.Title = &newTitle
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			page, err := client.UpdateWikiPage(cmd.Context(), owner, project, args[0], req)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "위키 페이지 %q 수정됨 (이름: %s)\n", page.Title, page.Name)
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().StringVar(&newTitle, "new-title", "", "새 제목(이름 바꾸기). 본문을 주지 않으면 이름만 바뀐다")
	cmd.Flags().StringVar(&content, "content", "", "새 본문(마크다운) 리터럴 문자열")
	cmd.Flags().StringVar(&contentFile, "content-file", "", `새 본문을 파일에서 읽는다("-"는 표준입력). --content와 함께 쓸 수 없다`)
	cmd.Flags().StringVar(&message, "message", "", `커밋 메시지(생략하면 "Update <이름>" 또는 "Rename <옛 이름> to <새 이름>")`)
	allowBlank(cmd, "message")
	return cmd
}

func newWikiDeleteCmd(ctx *cmdContext) *cobra.Command {
	var repo, message string
	cmd := &cobra.Command{
		Use:   "delete <title>",
		Short: "위키 페이지를 삭제한다(삭제한 기록은 이력에 남는다)",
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
			if err := client.DeleteWikiPage(cmd.Context(), owner, project, args[0], message); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "위키 페이지 %q을(를) 삭제했습니다.\n", args[0])
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().StringVar(&message, "message", "", `커밋 메시지(생략하면 "Delete <이름>")`)
	allowBlank(cmd, "message")
	return cmd
}

func newWikiHistoryCmd(ctx *cmdContext) *cobra.Command {
	var repo, jsonFields string
	var pageNum, pageSize int
	cmd := &cobra.Command{
		Use:   "history <title>",
		Short: "위키 페이지의 리비전(커밋) 목록을 최신순으로 조회한다",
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
			revisions, err := client.ListWikiHistory(cmd.Context(), owner, project, args[0], pageNum, pageSize)
			if err != nil {
				return err
			}
			if len(revisions) == pageSize {
				fmt.Fprintf(cmd.ErrOrStderr(), "뒤에 더 있을 수 있습니다. 다음 쪽은 --page %d로 봅니다.\n", pageNum+1)
			}
			if len(revisions) == 0 && pageNum > 0 {
				fmt.Fprintln(cmd.ErrOrStderr(), "이 쪽에는 리비전이 없습니다. 앞쪽을 보세요.")
			}
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, revisions, jsonFields)
			}
			if len(revisions) == 0 && pageNum == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "히스토리가 없습니다.")
				return nil
			}
			for _, r := range revisions {
				shortID := r.ID
				if len(shortID) > 7 {
					shortID = shortID[:7]
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\t%s\n", shortID, oneLine(r.Author.Name), oneLine(r.Message))
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().IntVar(&pageNum, "page", 0, "0부터 시작하는 페이지 번호")
	_ = cmd.Flags().SetAnnotation("page", zeroBasedAnnotation, []string{"true"})
	cmd.Flags().IntVar(&pageSize, "page-size", 30, "페이지당 리비전 개수(최대 100)")
	jsonFlag(cmd, &jsonFields, "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json id,message,author)")
	jsonNames(cmd, api.WikiCommit{})
	return cmd
}

func newWikiDiffCmd(ctx *cmdContext) *cobra.Command {
	var repo string
	cmd := &cobra.Command{
		Use:   "diff <commit-id> <title>",
		Short: "그 리비전(커밋 vs 부모)이 그 위키 페이지에 반영한 변경 내용을 unified diff로 보여준다",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := resolveRepo(cmd, repo)
			if err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			diff, err := client.GetWikiDiff(cmd.Context(), owner, project, args[1], args[0])
			if err != nil {
				return err
			}
			return printWikiDiff(cmd, diff)
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	return cmd
}

func newWikiCompareCmd(ctx *cmdContext) *cobra.Command {
	var repo string
	cmd := &cobra.Command{
		Use:   "compare <rev-a> <rev-b> <title>",
		Short: "임의의 두 리비전 사이에서 그 위키 페이지가 어떻게 달라졌는지 unified diff로 보여준다",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := resolveRepo(cmd, repo)
			if err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			diff, err := client.CompareWikiRevisions(cmd.Context(), owner, project, args[2], args[0], args[1])
			if err != nil {
				return err
			}
			return printWikiDiff(cmd, diff)
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	return cmd
}

func newWikiAttachCmd(ctx *cmdContext) *cobra.Command {
	var repo, name, message string
	cmd := &cobra.Command{
		Use:         "attach <file>",
		Annotations: map[string]string{pathArgsAnnotation: "true"},
		Short:       "파일을 위키의 uploads/ 아래에 올리고 본문에 넣을 마크다운 조각을 출력한다",
		Args:        cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := resolveRepo(cmd, repo)
			if err != nil {
				return err
			}
			f, err := os.Open(args[0])
			if err != nil {
				return fmt.Errorf("올릴 파일을 열 수 없습니다(%s): %w", args[0], err)
			}
			defer f.Close()
			fileName := name
			if fileName == "" {
				if fileName = filepath.Base(args[0]); !utf8.ValidString(fileName) {
					return fmt.Errorf("파일의 이름이 UTF-8이 아닙니다. --name으로 저장할 이름을 정하세요")
				}
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			uploaded, err := client.UploadWikiFile(cmd.Context(), owner, project, fileName, f, message)
			if err != nil {
				return err
			}
			snippet := oneLine(uploaded.Markdown)
			if at := strings.LastIndex(uploaded.Markdown, "]("); at >= 0 {
				snippet = oneLine(uploaded.Markdown[:at]) + "](" + textsafe.LinkTarget(uploaded.Markdown[at+2:])
			}
			fmt.Fprintln(cmd.OutOrStdout(), snippet)
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().StringVar(&name, "name", "", "저장할 파일 이름(생략하면 원래 이름). 같은 이름이 있으면 서버가 번호를 붙인다")
	cmd.Flags().StringVar(&message, "message", "", `커밋 메시지(생략하면 "Upload <이름>")`)
	allowBlank(cmd, "message")
	return cmd
}

func newWikiFileCmd(ctx *cmdContext) *cobra.Command {
	var repo string
	cmd := &cobra.Command{
		Use:   "file <name>",
		Short: "위키 첨부 파일(uploads/<name>)의 내용을 표준 출력으로 내려받는다",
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
			data, err := client.DownloadWikiFile(cmd.Context(), owner, project, args[0])
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), verbatim(cmd, string(data)))
			return err
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	return cmd
}

// printWikiDiff는 변경 내용을 보인다. 달라진 것이 없으면 표준 오류로 알린다. 파이프로 받는 쪽의 diff는 비어 있다.
func printWikiDiff(cmd *cobra.Command, diff string) error {
	if diff == "" {
		fmt.Fprintln(cmd.ErrOrStderr(), "변경된 내용이 없습니다.")
		return nil
	}
	_, err := fmt.Fprint(cmd.OutOrStdout(), verbatim(cmd, diff))
	return err
}
