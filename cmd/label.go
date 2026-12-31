package cmd

import (
	"fmt"
	"net/http"

	"github.com/spf13/cobra"
	"github.com/yona-projects/yona-cli/internal/api"
)

// newLabelCmd는 "gh label list/create/edit/delete" 대응이며 서버의 `$P/labels`
// (`/-_-api/v1/owners/{owner}/projects/{projectName}/labels`)를 감싼다.
func newLabelCmd(ctx *cmdContext) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "label",
		Short: "프로젝트 라벨 조회/생성/수정/삭제",
	}
	cmd.AddCommand(newLabelListCmd(ctx))
	cmd.AddCommand(newLabelCreateCmd(ctx))
	cmd.AddCommand(newLabelEditCmd(ctx))
	cmd.AddCommand(newLabelDeleteCmd(ctx))
	return cmd
}

func newLabelListCmd(ctx *cmdContext) *cobra.Command {
	var repo, jsonFields string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "라벨 목록을 조회한다",
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := resolveRepo(cmd, repo)
			if err != nil {
				return err
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			labels, err := client.ListLabels(cmd.Context(), owner, project)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("json") {
				return printJSON(cmd, labels, jsonFields)
			}
			if len(labels) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "라벨이 없습니다.")
				return nil
			}
			for _, l := range labels {
				fmt.Fprintf(cmd.OutOrStdout(), "#%d\t%s\t%s\t%s\n", l.ID, nameText(l.Name), l.Color, nameText(l.CategoryName()))
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().StringVar(&jsonFields, "json", "", "콤마로 구분한 필드만 뽑아 JSON으로 출력 (예: --json id,labelName,labelColor)")
	jsonNames(cmd, api.Label{})
	return cmd
}

// newLabelCreateCmd는 라벨 하나를 만든다. 서버는 라벨을 배열(`{"labels": [...]}`)로 받고 분류가
// 없으면 단일 선택이 아닌 분류로 새로 만든다. 단일 선택 분류는 웹의 라벨 화면이나
// `yona api`(`isExclusive`)로 만든다. 응답은 항목마다 상태(201 만듦, 409 이미 있음)를 주며
// 만든 라벨의 번호는 주지 않는다.
func newLabelCreateCmd(ctx *cmdContext) *cobra.Command {
	var repo, name, color, category string
	cmd := &cobra.Command{
		Use:   "create",
		Short: "새 라벨을 만든다",
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := resolveRepo(cmd, repo)
			if err != nil {
				return err
			}
			if name == "" || color == "" || category == "" {
				return fmt.Errorf("--name, --color, --category는 모두 필수입니다")
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			items, err := client.CreateLabels(cmd.Context(), owner, project, api.CreateLabelRequest{
				Labels: []api.LabelByName{{Name: name, Color: color, Category: category}},
			})
			if err != nil {
				return err
			}
			for _, item := range items {
				if item.Status == http.StatusConflict {
					return fmt.Errorf("라벨 %q은(는) 분류 %q에 이미 있습니다", name, category)
				}
			}
			if len(items) != 1 || items[0].Status != http.StatusCreated {
				return fmt.Errorf("서버가 라벨을 만들었다고 답하지 않았습니다. 서버의 주소와 앞단의 서버를 확인하세요")
			}
			fmt.Fprintf(cmd.OutOrStdout(), "라벨 생성됨: %s (%s)\n", name, category)
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().StringVar(&name, "name", "", "라벨 이름 (필수)")
	cmd.Flags().StringVar(&color, "color", "", "라벨 색상 (필수)")
	cmd.Flags().StringVar(&category, "category", "", "라벨 분류 이름 (필수, 없는 분류면 서버가 새로 만든다)")
	_ = cmd.MarkFlagRequired("name")
	_ = cmd.MarkFlagRequired("color")
	_ = cmd.MarkFlagRequired("category")
	return cmd
}

// newLabelEditCmd는 라벨을 고친다. 서버가 보낸 항목만 바꾸므로 플래그를 준 항목만 보낸다
// (분류는 번호가 아니라 이름으로 가리키며, 없는 이름이면 서버가 새로 만든다).
func newLabelEditCmd(ctx *cmdContext) *cobra.Command {
	var repo, name, color, category string
	cmd := &cobra.Command{
		Use:   "edit <id>",
		Short: "라벨을 수정한다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := resolveRepo(cmd, repo)
			if err != nil {
				return err
			}
			id, err := parseNumberArg(args[0])
			if err != nil {
				return err
			}
			req := api.UpdateLabelRequest{}
			if cmd.Flags().Changed("name") {
				req.Name = &name
			}
			if cmd.Flags().Changed("color") {
				req.Color = &color
			}
			if cmd.Flags().Changed("category") {
				req.Category = &category
			}
			if req.Name == nil && req.Color == nil && req.Category == nil {
				return fmt.Errorf("--name, --color, --category 중 하나는 지정해야 합니다")
			}
			client, err := ctx.newClient()
			if err != nil {
				return err
			}
			if _, err := client.UpdateLabel(cmd.Context(), owner, project, id, req); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "라벨 #%d을(를) 수정했습니다.\n", id)
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	cmd.Flags().StringVar(&name, "name", "", "새 이름")
	cmd.Flags().StringVar(&color, "color", "", "새 색상")
	cmd.Flags().StringVar(&category, "category", "", "새 분류 이름 (없는 분류면 서버가 새로 만든다)")
	return cmd
}

func newLabelDeleteCmd(ctx *cmdContext) *cobra.Command {
	var repo string
	cmd := &cobra.Command{
		Use:   "delete <id>",
		Short: "라벨을 삭제한다",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, project, err := resolveRepo(cmd, repo)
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
			if err := client.DeleteLabel(cmd.Context(), owner, project, id); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "라벨 #%d을(를) 삭제했습니다.\n", id)
			return nil
		},
	}
	cmd.Flags().StringVarP(&repo, "repo", "R", "", `대상 프로젝트, "owner/project" 형식 (생략 시 현재 디렉터리의 git origin remote로 자동감지)`)
	return cmd
}
