package cmd

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yona-projects/yona-cli/internal/config"
)

// isolateConfigDir는 실제 사용자의 ~/.config/yona-cli를 절대 건드리지 않도록 각 테스트마다
// 독립된 임시 설정 디렉터리를 쓰게 한다.
func isolateConfigDir(t *testing.T) {
	t.Helper()
	t.Setenv(config.ConfigDirEnvVar, t.TempDir())
	for _, name := range []string{config.ServerEnvVar, config.TokenEnvVar} {
		t.Setenv(name, "") // 시험이 끝나면 원래 값으로 되돌리게 한 뒤 지운다
		os.Unsetenv(name)
	}
	// 로그인이 Git 전역 설정에 자격 증명 도우미를 쓰므로 실제 ~/.gitconfig를 건드리지 않게 한다.
	t.Setenv("GIT_CONFIG_GLOBAL", t.TempDir()+"/gitconfig")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	t.Setenv("BROWSER", "true") // 시험이 진짜 브라우저를 열지 않게 한다
	// 기기 인증의 대기는 시험에서 건너뛰고 브라우저는 열지 않는다.
	pollSleep = func(time.Duration) {}
	openBrowser = func(string) error { return nil }
	t.Cleanup(func() { pollSleep = time.Sleep; openBrowser = defaultOpenBrowser })
}

// fakeYona는 로그인에 필요한 서버 쪽을 흉내 내는 시험용 서버다: 기기 코드 발급, 토큰 교환(처음 pending 한 번 뒤 승인),
// 그리고 GET /user(Authorization 토큰이 validToken일 때만 jiho를 알려 준다).
type fakeYona struct {
	*httptest.Server
	ValidToken  string
	User        string
	Polls       int32
	DeviceForms []url.Values
	// DenyDevice가 참이면 토큰 교환이 access_denied를 돌려준다.
	DenyDevice bool
}

func newFakeYona(t *testing.T) *fakeYona {
	t.Helper()
	f := &fakeYona{ValidToken: "yona_pat_valid", User: "jiho"}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/-_-api/v1/oauth/device/code":
			_ = r.ParseForm()
			f.DeviceForms = append(f.DeviceForms, r.PostForm)
			_, _ = w.Write([]byte(`{"device_code":"dev123","user_code":"BCDF-GHJK","verification_uri":"` + f.URL + `/users/device","verification_uri_complete":"` + f.URL + `/users/device?user_code=BCDF-GHJK","expires_in":900,"interval":5}`))
		case "/-_-api/v1/oauth/token":
			n := atomic.AddInt32(&f.Polls, 1)
			switch {
			case f.DenyDevice:
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"access_denied"}`))
			case n == 1:
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"authorization_pending"}`))
			default:
				_, _ = w.Write([]byte(`{"access_token":"` + f.ValidToken + `","token_type":"bearer","scope":"repo read:org"}`))
			}
		case "/-_-api/v1/user":
			if r.Header.Get("Authorization") != "token "+f.ValidToken {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"message":"unauthorized request"}`))
				return
			}
			_, _ = w.Write([]byte(`{"loginId":"` + f.User + `","name":"Ji-ho","email":"j@example.com","siteAdmin":false,"scopes":["repo"]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

// loginTo는 --token 흐름으로 서버에 로그인해 둔다(다른 명령의 시험이 로그인된 상태를 쓸 때).
func loginTo(t *testing.T, f *fakeYona) {
	t.Helper()
	if _, err := runCLI(t, "", "auth", "login", "--server", f.URL, "--token", f.ValidToken, "--no-git-setup"); err != nil {
		t.Fatalf("로그인 준비 실패: %v", err)
	}
}

// runCLI는 NewRootCmd()를 새로 만들어(플래그 상태 격리) args로 실행하고, stdin/stdout을
// 캡처해 돌려준다.
func runCLI(t *testing.T, stdin string, args ...string) (stdout string, err error) {
	t.Helper()
	root := NewRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetIn(strings.NewReader(stdin))
	if args, err = expandAlias(args, root); err != nil {
		return "", err
	}
	root.SetArgs(args)
	err = run(root)
	return out.String(), err
}

// runCLISplit은 [runCLI]와 같지만 표준 출력과 표준 오류를 나누어 돌려준다.
func runCLISplit(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	root := NewRootCmd()
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	if args, err = expandAlias(args, root); err != nil {
		return "", "", err
	}
	root.SetArgs(args)
	err = run(root)
	return out.String(), errOut.String(), err
}

// TestMain은 git이 이 시험 프로그램을 자격 증명 도우미로 부르면 정해진 답을 하고 끝낸다. 그러지 않으면 시험 전체를 되풀이한다.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "auth" {
		if os.Args[len(os.Args)-1] == "get" {
			os.Stdout.WriteString("username=u\npassword=FROM-YONA\n")
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}
