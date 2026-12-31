package cmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// `--json`은 어느 명령의 어느 항목이든 서버가 준 값을 그대로 낸다. 받는 이름 모두에 null을 준다.
func TestJSON_AnyFieldKeepsNull(t *testing.T) {
	isolateConfigDir(t)
	root := NewRootCmd()
	for path, shape := range map[string]string{
		"issue list": `{"items":[%]}`, "issue view": `{"result":%}`, "org view": `{"result":%}`, "org list": `{"result":[%]}`, "project list": `{"projects":[%]}`, "project view": `%`,
		"pr list": `{"items":[%]}`, "pr view": `%`, "pr diff": `{"files":[%]}`, "label list": `{"labels":[%]}`, "tag list": `{"tags":[%]}`, "search issues": `{"items":[%]}`, "search projects": `{"items":[%]}`,
		"admin webhook list": `{"result":[%]}`, "team list": `{"result":[%]}`, "admin permission list": `{"members":[%]}`,
	} {
		args := strings.Fields(path)
		cmd, _, err := root.Find(args)
		require.NoError(t, err)
		names := cmd.Flags().Lookup("json").Annotations[jsonNamesAnnotation]
		require.NotEmpty(t, names, path)
		sent := map[string]interface{}{}
		for _, name := range names {
			sent[name] = nil
		}
		item, _ := json.Marshal(sent)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(strings.Replace(shape, "%", string(item), 1)))
		}))
		switch path {
		case "issue view", "pr view", "pr diff":
			args = append(args, "1", "-R", "a/b")
		case "org view":
			args = append(args, "acme")
		case "project view":
			args = append(args, "a/b")
		case "team list", "project list":
			args = append(args, "acme")
		case "search issues", "search projects":
			args = append(args, "x")
		case "org list":
		default:
			args = append(args, "-R", "a/b")
		}
		for _, name := range names {
			if path == "org view" && name == "projects" { // CLI가 따로 물어 채운다
				continue
			}
			out, err := runCLI(t, "", append(args, "--json", name, "--server", server.URL, "--token", "t")...)
			if assert.NoError(t, err, "%s %s", path, name) {
				assert.Contains(t, out, `"`+name+`": null`, "%s", path)
			}
		}
		server.Close()
	}
}

// 켜고 끄는 옵션을 주지 않은 명령에는 옵션을 붙여 적으라고 하지 않는다.
func TestSpacedSwitch_OnlyWithSwitch(t *testing.T) {
	isolateConfigDir(t)
	_, err := runCLI(t, "", "search", "issues", "is", "true", "--server", "http://h", "--token", "t")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "--옵션")
}

// README가 `--web`을 쓸 수 있다고 적은 명령이 실제와 같다.
func TestReadme_NamesWebCommands(t *testing.T) {
	data, err := os.ReadFile("../README.md")
	require.NoError(t, err)
	var walk func(*cobra.Command)
	walk = func(cmd *cobra.Command) {
		cmd.LocalNonPersistentFlags().VisitAll(func(f *pflag.Flag) {
			if f.Name == "web" {
				assert.Contains(t, webLine(string(data)), "`"+cmd.CommandPath()[len("yona "):]+"`")
			}
		})
		for _, child := range cmd.Commands() {
			walk(child)
		}
	}
	walk(NewRootCmd())
}

func webLine(readme string) string {
	for _, line := range strings.Split(readme, "\n") {
		if strings.HasPrefix(line, "- **`--web`") {
			return line
		}
	}
	return ""
}
