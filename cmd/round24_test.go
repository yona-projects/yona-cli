package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 이슈가 없는 구분은 상태를 가리지 않을 때도 null이 아니라 빈 목록이다.
func TestIssueStatus_EmptySectionIsAList(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"result":[]}`)
	}))
	defer server.Close()
	out, err := runCLI(t, "", "issue", "status", "--state", "all", "--json", "assigned", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.JSONEq(t, `{"assigned":[]}`, out)
}

// 읽는 동안 앞의 이슈가 빠지면 뒤의 이슈가 이미 읽은 쪽으로 당겨진다. 그것도 빠뜨리지 않는다.
func TestIssueStatus_FindsIssuesThatMovedForward(t *testing.T) {
	isolateConfigDir(t)
	numbers := []int{}
	for i := 1; i <= 250; i++ {
		numbers = append(numbers, i)
	}
	removed := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var page int
		fmt.Sscan(r.URL.Query().Get("page"), &page)
		if page == 3 && !removed {
			removed = true
			numbers = append(numbers[:4:4], numbers[5:]...)
		}
		issues := []map[string]any{}
		for i := (page - 1) * 100; i < page*100 && i < len(numbers); i++ {
			issues = append(issues, map[string]any{"number": numbers[i], "state": "OPEN", "title": "t", "owner": "o", "project": map[string]any{"name": "p"}})
		}
		w.Header().Set("Content-Type", "application/json")
		assert.NoError(t, json.NewEncoder(w).Encode(map[string]any{"result": issues}))
	}))
	defer server.Close()
	out, err := runCLI(t, "", "issue", "status", "--filter", "assigned", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Contains(t, out, "o/p#201\t")
}

// 서버에 아무것도 보내지 못했으면 데이터가 바뀌었을 수 있다고 하지 않는다. 보낸 뒤에 끊기면 그렇게 알린다.
func TestBackupImport_WarnsOnlyAfterSending(t *testing.T) {
	isolateConfigDir(t)
	file := filepath.Join(t.TempDir(), "backup.json")
	require.NoError(t, os.WriteFile(file, []byte("{}"), 0o600))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic(http.ErrAbortHandler)
	}))
	defer server.Close()
	for name, c := range map[string]struct {
		file, server string
		warned       bool
	}{
		"폴더":        {t.TempDir(), server.URL, false},
		"TLS가 아닌 곳": {file, strings.Replace(server.URL, "http:", "https:", 1), false},
		"방식이 없는 주소": {file, "foo.example", false},
		"보낸 뒤 끊김":   {file, server.URL, true},
	} {
		_, err := runCLI(t, "", "admin", "backup", "import", c.file, "--server", c.server, "--token", "t")
		require.Error(t, err, name)
		assert.Equal(t, c.warned, strings.Contains(err.Error(), "일부만 바뀌었을"), "%s: %v", name, err)
	}
}

// --json으로 고른 구분만 읽는다. 나머지까지 모든 쪽을 읽으면 느리고, 쓰지 않을 구분의 오류로 실패한다.
func TestIssueStatus_ReadsOnlyRequestedSections(t *testing.T) {
	isolateConfigDir(t)
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Query().Get("filter"))
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"result":[]}`)
	}))
	defer server.Close()
	out, err := runCLI(t, "", "issue", "status", "--json", "assigned,mentioned", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"assigned", "mentioned"}, asked)
	assert.JSONEq(t, `{"assigned":[],"mentioned":[]}`, out)
}

func TestPREdit_HelpMentionsReviewers(t *testing.T) {
	out, err := runCLI(t, "", "pr", "--help")
	require.NoError(t, err)
	assert.Regexp(t, `edit +.*리뷰어`, out)
}
