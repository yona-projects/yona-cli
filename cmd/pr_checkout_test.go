package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "init.defaultBranch=master"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

// pr checkout은 풀 리퀘스트를 조회한 뒤 보내는 프로젝트의 복제 주소({서버}/{owner}/{name})에서 보내는 브랜치를 가져와
// 로컬 브랜치 pr-<번호>로 체크아웃한다. 서버의 Git 주소를 시험용 베어 저장소로 연결(insteadOf)해 실제 git 명령까지 확인한다.
func TestPRCheckout_FetchesTheFromBranchAndChecksItOut(t *testing.T) {
	isolateConfigDir(t)

	// 보내는 프로젝트: feature 브랜치에 파일이 있는 베어 저장소
	seed := t.TempDir()
	gitIn(t, seed, "init", "-q")
	require.NoError(t, os.WriteFile(filepath.Join(seed, "base.txt"), []byte("base"), 0o644))
	gitIn(t, seed, "add", ".")
	gitIn(t, seed, "commit", "-qm", "base")
	gitIn(t, seed, "checkout", "-qb", "feature")
	require.NoError(t, os.WriteFile(filepath.Join(seed, "feature.txt"), []byte("feature"), 0o644))
	gitIn(t, seed, "add", ".")
	gitIn(t, seed, "commit", "-qm", "feature")
	bare := filepath.Join(t.TempDir(), "web.git")
	gitIn(t, seed, "clone", "-q", "--bare", seed, bare)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/projects/web") {
			_, _ = w.Write([]byte(`{"vcs":"GIT"}`))
			return
		}
		if r.URL.Path == "/-_-api/v1/user" {
			_, _ = w.Write([]byte(`{"loginId":"jiho"}`))
			return
		}
		if r.URL.Path != "/-_-api/v1/owners/acme/projects/web/pullrequests/7" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"number":7,"title":"기능","state":"open","fromProject":{"owner":"acme","name":"web"},"fromBranch":"refs/heads/feature","toBranch":"refs/heads/master"}`))
	}))
	defer server.Close()

	// 서버의 Git 주소를 베어 저장소로 연결한다(전역 설정은 isolateConfigDir가 시험용 파일로 돌려 두었다)
	gitConfig := os.Getenv("GIT_CONFIG_GLOBAL")
	require.NoError(t, os.WriteFile(gitConfig, []byte("[url \"file://"+bare+"\"]\n\tinsteadOf = "+server.URL+"/acme/web\n"), 0o600))

	work := t.TempDir()
	gitIn(t, work, "init", "-q")
	t.Chdir(work)

	out, err := runCLI(t, "", "pr", "checkout", "7", "-R", "acme/web", "--server", server.URL, "--token", "t")

	require.NoError(t, err, out)
	assert.Contains(t, out, "pr-7")
	assert.Equal(t, "pr-7", gitIn(t, work, "rev-parse", "--abbrev-ref", "HEAD"))
	assert.FileExists(t, filepath.Join(work, "feature.txt"), "보내는 브랜치의 내용이 체크아웃되었다")

	// 같은 풀 리퀘스트를 다시 체크아웃해도 실패하지 않는다(-B로 갱신)
	_, err = runCLI(t, "", "pr", "checkout", "7", "-R", "acme/web", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
}

func TestPRCheckout_FailsWhenTheServerHasNoSuchPullRequest(t *testing.T) {
	isolateConfigDir(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"no pull request by request"}`))
	}))
	defer server.Close()

	_, err := runCLI(t, "", "pr", "checkout", "9", "-R", "acme/web", "--server", server.URL, "--token", "t")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "no pull request")
}
