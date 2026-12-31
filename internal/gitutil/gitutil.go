// Package gitutil은 로컬 git 저장소와 상호작용하는 얇은 헬퍼를 모은다 — "--repo 로컬 git
// 컨텍스트 자동감지"(gh CLI가 현재 디렉터리의 origin 리모트로 owner/repo를 알아내는 것과 동일한
// 관례)와 "yona pr checkout"(fromProject/fromBranch로 로컬 브랜치를 만드는 git 명령 시퀀스)에 쓴다.
package gitutil

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"

	"github.com/yona-projects/yona-cli/internal/api"
	"github.com/yona-projects/yona-cli/internal/config"
)

// RemoteOriginURL은 현재 작업 디렉터리에서 "git remote get-url origin"을 실행한다. git이 없거나
// 저장소 밖이거나 origin이 없으면 오류를 반환한다.
func RemoteOriginURL(ctx context.Context) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "remote", "get-url", "origin")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git remote origin을 확인할 수 없습니다: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// ParseOwnerProject는 yona clone URL(TemplateHelper.getCloneUrl() 참고, 형식
// "scheme://[user@]host[:port]/{owner}/{project}[.git]")과, git@host:owner/project.git 같은
// scp 스타일 SSH URL을 모두 지원해 owner/project를 뽑아낸다. server(로그인한 서버의 주소)의 저장소이면 마지막
// 조각을 프로젝트, 앞의 모두를 소유자로 본다. 서브 조직의 저장소는 `조직/서브조직/프로젝트`이기 때문이다. HTTP
// 주소에는 서버의 하위 경로가 붙으므로 떼고 읽고, SSH 주소에는 붙지 않으므로 그대로 읽는다. 다른 서버의 저장소이거나
// server가 비어 있으면 마지막 두 조각만 본다.
func ParseOwnerProject(remoteURL, server string) (owner string, project string, err error) {
	trimmed := strings.TrimSpace(remoteURL)
	if trimmed == "" {
		return "", "", fmt.Errorf("빈 remote URL입니다")
	}

	base, err := url.Parse(server)
	if err != nil {
		base = &url.URL{}
	}
	var path, shown string // shown은 오류에 적을 주소다. 주소에 든 토큰은 적지 않는다.
	known := false
	if strings.Contains(trimmed, "://") {
		u, err := url.Parse(trimmed)
		if err != nil {
			return "", "", fmt.Errorf("remote URL의 형식이 올바르지 않습니다")
		}
		path = strings.Trim(u.Path, "/")
		address := *u
		address.User = nil // 토큰을 사용자 이름 자리에 넣기도 한다
		shown = address.String()
		sameHost := base.Host != "" && strings.EqualFold(base.Hostname(), u.Hostname())
		if u.Scheme != "http" && u.Scheme != "https" {
			known = sameHost
		} else if prefix := strings.Trim(base.Path, "/"); sameHost && samePort(base, u) && (prefix == "" || strings.HasPrefix(path, prefix+"/")) {
			known, path = true, strings.TrimPrefix(strings.TrimPrefix(path, prefix), "/")
		}
	} else if before, after, ok := strings.Cut(trimmed, ":"); ok && !strings.Contains(before, "/") {
		// git@host:owner/project.git 같은 scp 스타일 SSH URL. 서버가 이름의 한글을 %로 적어 준다.
		if decoded, err := url.PathUnescape(after); err == nil {
			after = decoded
		}
		path, shown = strings.Trim(after, "/"), trimmed
		known = base.Host != "" && strings.EqualFold(base.Hostname(), before[strings.LastIndex(before, "@")+1:])
	} else {
		path, shown = strings.Trim(trimmed, "/"), trimmed
	}

	segments := strings.Split(strings.TrimSuffix(path, ".git"), "/")
	if n := len(segments); !known && n > 2 {
		segments = segments[n-2:]
	}
	if len(segments) < 2 || slices.Contains(segments, "") {
		return "", "", fmt.Errorf("remote URL에서 owner/project를 알아낼 수 없습니다: %q", shown)
	}
	last := len(segments) - 1
	return strings.Join(segments[:last], "/"), segments[last], nil
}

// samePort는 두 웹 주소의 포트가 같으면 참이다. 기본 포트의 http와 https는 같은 서버로 본다.
func samePort(a, b *url.URL) bool {
	standard := func(port string) bool { return port == "80" || port == "443" }
	return api.Port(a) == api.Port(b) || standard(api.Port(a)) && standard(api.Port(b))
}

// DetectRepo는 현재 디렉터리의 git origin remote로부터 owner/project를 자동감지한다.
// server는 로그인한 서버의 주소이고 비워도 된다([ParseOwnerProject]). --repo/-R이 없을 때 이 함수를 호출하고, 실패하면 호출자가 "--repo 필수" 오류로 폴백해야 한다.
func DetectRepo(ctx context.Context, server string) (owner string, project string, err error) {
	remote, err := RemoteOriginURL(ctx)
	if err != nil {
		return "", "", err
	}
	return ParseOwnerProject(remote, server)
}

// FetchBranch는 "git fetch <remoteURL> <branch>"를 현재 디렉터리에서 실행한다("yona pr checkout"의
// 1단계) — yona의 PR은 GitHub의 refs/pull/N/head 같은 특수 ref가 아니라 실제 fromProject의 평범한
// 브랜치라 이 방식으로 충분하다. 이름이 `-`로 시작하는 브랜치를 git이 옵션으로 읽지 않도록 전체 이름으로 준다.
func FetchBranch(ctx context.Context, stdout, stderr interface{ Write([]byte) (int, error) }, remoteURL, branch string) error {
	cmd := exec.CommandContext(ctx, "git", "fetch", remoteURL, "refs/heads/"+branch)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git fetch %s %s 실패: %w", remoteURL, branch, err)
	}
	return nil
}

// CheckoutNewBranchFromFetchHead는 "git checkout -B <branchName> FETCH_HEAD"를 실행한다(2단계).
// -B를 쓰는 이유: 같은 이름의 브랜치가 이미 있으면(예: 같은 PR을 두 번째로 checkout) gh pr
// checkout처럼 그 브랜치를 FETCH_HEAD로 갱신하기 위함이다(-b는 이미 존재하면 실패한다).
func CheckoutNewBranchFromFetchHead(ctx context.Context, stdout, stderr interface{ Write([]byte) (int, error) }, branchName string) error {
	cmd := exec.CommandContext(ctx, "git", "checkout", "-B", branchName, "FETCH_HEAD")
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git checkout -B %s FETCH_HEAD 실패: %w", branchName, err)
	}
	return nil
}

// OpenInBrowser는 url을 브라우저로 연다(--web/yona browse 공용). BROWSER 환경변수 또는
// "yona config set browser <명령>"으로 지정한 값이 있으면 OS 기본 브라우저 대신 그 명령을
// 쓴다(gh CLI의 browser 설정과 동일한 우선순위 — env가 config보다 우선).
func OpenInBrowser(url string) error {
	var cmd *exec.Cmd
	if custom := browserOverride(); custom != "" {
		parts := strings.Fields(custom)
		if len(parts) == 0 {
			return fmt.Errorf("browser 설정값이 비어 있습니다")
		}
		args := append(append([]string{}, parts[1:]...), url)
		cmd = exec.Command(parts[0], args...)
	} else {
		switch runtime.GOOS {
		case "darwin":
			cmd = exec.Command("open", url)
		case "windows":
			cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
		default:
			cmd = exec.Command("xdg-open", url)
		}
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("브라우저를 열 수 없습니다: %w", err)
	}
	// 브라우저 프로세스가 끝날 때까지 기다리지 않는다(fire-and-forget) — 다만 좀비 프로세스가
	// 남지 않도록 백그라운드에서 종료를 거둬들인다.
	go func() { _ = cmd.Wait() }()
	return nil
}

// browserOverride는 BROWSER 환경변수, 없으면 설정 파일의 "browser" 값을 반환한다(둘 다
// 없으면 빈 문자열 — 호출자가 OS 기본 브라우저로 폴백한다).
func browserOverride() string {
	if b := os.Getenv("BROWSER"); b != "" {
		return b
	}
	cfg, err := config.Load()
	if err != nil {
		return ""
	}
	value, _ := cfg.GetSetting("browser")
	return value
}
