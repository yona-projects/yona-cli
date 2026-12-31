// Package gitutil은 로컬 git 저장소와 상호작용하는 얇은 헬퍼를 모은다 — "--repo 로컬 git
// 컨텍스트 자동감지"(gh CLI가 현재 디렉터리의 origin 리모트로 owner/repo를 알아내는 것과 동일한
// 관례)와 "yona pr checkout"(fromProject/fromBranch로 로컬 브랜치를 만드는 git 명령 시퀀스)에 쓴다.
package gitutil

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/yona-projects/yona-cli/internal/api"
	"github.com/yona-projects/yona-cli/internal/config"
	"github.com/yona-projects/yona-cli/internal/textsafe"
)

// RemoteOriginURL은 현재 작업 디렉터리에서 "git remote get-url origin"을 실행한다. git이 없거나
// 저장소 밖이거나 origin이 없으면 오류를 반환한다.
func RemoteOriginURL(ctx context.Context) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "remote", "get-url", "origin")
	cmd.Env = append(os.Environ(), "LC_ALL=C") // 까닭을 가리려고 영어로 받는다
	out, err := cmd.Output()
	if errors.Is(err, exec.ErrNotFound) {
		return "", fmt.Errorf("git이 설치되어 있지 않습니다")
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			if said := strings.TrimSpace(string(exit.Stderr)); said != "" && !strings.Contains(said, "not a git repository") && !strings.Contains(said, "No such remote") {
				return "", fmt.Errorf("git이 저장소를 읽지 못했습니다: %s", textsafe.Printable(said))
			}
		}
		return "", fmt.Errorf("git 저장소가 아니거나 origin이 없습니다")
	}
	return strings.TrimSpace(string(out)), nil
}

// remote는 origin 주소를 읽은 것이다.
type remote struct {
	web  bool     // http나 https이다
	at   *url.URL // 호스트와 포트. 사용자 정보는 없다
	path string   // 앞뒤의 `/`와 `.git`을 뺀 경로
}

// userInfo는 주소의 `user:password@`이다. 비밀번호에 `%`나 `@`가 그대로 들어 있기도 해서 읽기 전에 뗀다.
var userInfo = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9+.-]*://)[^/]*@`)

// bracketed는 대괄호를 쓴 scp 형식이다: `git@[::1]:경로`, `[git@host:2222]:경로`.
var bracketed = regexp.MustCompile(`^(?:[^@/\[]*@)?\[([^/\]]+)\]:(.*)$`)

// parseRemote는 HTTP 주소와 `ssh://` 주소, `git@host:owner/project.git` 같은 scp 형식의 주소를 읽는다.
func parseRemote(address string) (remote, error) {
	address = userInfo.ReplaceAllString(strings.TrimSpace(address), "$1")
	clean := func(path string) string { return strings.TrimSuffix(strings.Trim(path, "/"), ".git") }
	if strings.Contains(address, "://") {
		u, err := url.Parse(address)
		if err != nil {
			return remote{}, fmt.Errorf("remote URL의 형식이 올바르지 않습니다")
		}
		return remote{web: u.Scheme == "http" || u.Scheme == "https", at: u, path: clean(u.Path)}, nil
	}
	before, after, ok := strings.Cut(address, ":")
	if m := bracketed.FindStringSubmatch(address); m != nil {
		before, after, ok = m[1][strings.LastIndex(m[1], "@")+1:], m[2], true
		if net.ParseIP(before) != nil {
			before = "[" + before + "]"
		}
	}
	if ok && !strings.Contains(before, "/") {
		// git@host:owner/project.git 같은 scp 스타일 SSH URL. 서버가 이름의 한글을 %로 적어 준다.
		if decoded, err := url.PathUnescape(after); err == nil {
			after = decoded
		}
		return remote{at: &url.URL{Scheme: "ssh", Host: before[strings.LastIndex(before, "@")+1:]}, path: clean(after)}, nil
	}
	return remote{at: &url.URL{}, path: clean(address)}, nil
}

// under는 server의 저장소이면 소유자와 프로젝트의 경로를 돌려준다. HTTP 주소에는 서버의 하위 경로가 붙으므로 떼고,
// SSH 주소에는 붙지 않으므로 그대로 둔다.
func (r remote) under(server string) (path string, ok bool) {
	base, err := url.Parse(server)
	if err != nil || base.Host == "" || r.at.Host == "" || !api.SameHost(base, r.at) {
		return "", false
	}
	if !r.web {
		return r.path, true
	}
	prefix := strings.Trim(base.Path, "/")
	if !samePort(base, r.at) || prefix != "" && !strings.HasPrefix(r.path, prefix+"/") {
		return "", false
	}
	return strings.TrimPrefix(strings.TrimPrefix(r.path, prefix), "/"), true
}

// split은 경로를 소유자와 프로젝트로 나눈다. server의 저장소이면 마지막 조각이 프로젝트이고 앞의 모두가 소유자이다. 서브
// 조직의 저장소는 `조직/서브조직/프로젝트`이기 때문이다. 다른 서버의 저장소이거나 server가 비어 있으면 마지막 두 조각만
// 본다. 오류에는 주소에 든 토큰을 적지 않는다.
func (r remote) split(server string) (owner string, project string, err error) {
	path, known := r.under(server)
	if !known {
		path = r.path
	}
	segments := strings.Split(path, "/")
	if n := len(segments); !known && n > 2 {
		segments = segments[n-2:]
	}
	if len(segments) < 2 || slices.Contains(segments, "") {
		return "", "", fmt.Errorf("remote URL에서 owner/project를 알아낼 수 없습니다 (호스트 %q, 경로 %q)", r.at.Host, r.path)
	}
	last := len(segments) - 1
	return strings.Join(segments[:last], "/"), segments[last], nil
}

// samePort는 두 웹 주소의 포트가 같으면 참이다. 기본 포트의 http와 https는 같은 서버로 본다.
func samePort(a, b *url.URL) bool {
	standard := func(port string) bool { return port == "80" || port == "443" }
	return api.Port(a) == api.Port(b) || standard(api.Port(a)) && standard(api.Port(b))
}

// sameServer는 http와 https, 기본 포트, 끝의 `/`만 다르게 적은 같은 서버이면 참이다.
func sameServer(a, b string) bool {
	x, errX := url.Parse(a)
	y, errY := url.Parse(b)
	return errX == nil && errY == nil && api.SameHost(x, y) && samePort(x, y) && subPath(a) == subPath(b)
}

func subPath(server string) string {
	u, err := url.Parse(server)
	if err != nil {
		return ""
	}
	return strings.Trim(u.Path, "/")
}

// sshHost는 SSH 별칭(~/.ssh/config의 Host)이 가리키는 실제 호스트다. ssh가 없거나 별칭이 아니면 빈 문자열이다. 시험에서
// 바꿔 끼운다.
var sshHost = func(ctx context.Context, alias string) string {
	if alias == "" || strings.HasPrefix(alias, "-") {
		return ""
	}
	out, err := exec.CommandContext(ctx, "ssh", "-G", alias).Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		if name, ok := strings.CutPrefix(line, "hostname "); ok {
			return strings.TrimSpace(name)
		}
	}
	return ""
}

// DetectRepo는 현재 디렉터리의 git origin remote로부터 owner/project를 자동감지한다. server는 요청을 보낼 서버의
// 주소이고 비워도 된다([remote.split]). others는 로그인한 서버들이고, explicit은 사용자가 server를 직접 정했으면
// 참이다. --repo/-R이 없을 때 이 함수를 호출하고, 실패하면 호출자가 "--repo 필수" 오류로 폴백해야 한다.
//
// 저장소가 server의 것이 아니면 오류다. 그대로 두면 server에 있는 이름이 같은 다른 프로젝트를 다룬다. 한 호스트에 서버가
// 여럿이면 웹 주소는 하위 경로가 가장 길게 맞는 서버의 것이다. SSH 주소에는 하위 경로가 없어 구분할 수 없으므로
// 직접 정하지 않았으면 멈춘다.
func DetectRepo(ctx context.Context, server string, others []string, explicit bool) (owner string, project string, err error) {
	address, err := RemoteOriginURL(ctx)
	if err != nil {
		return "", "", err
	}
	r, err := parseRemote(address)
	if err != nil {
		return "", "", err
	}
	if server == "" {
		return r.split("")
	}
	shown := r.at.Host
	candidates := append([]string{server}, others...)
	known := slices.ContainsFunc(candidates, func(c string) bool { _, ok := r.under(c); return ok })
	if !known && !r.web {
		if host := sshHost(ctx, r.at.Hostname()); host != "" {
			if net.ParseIP(host) != nil && strings.Contains(host, ":") {
				host = "[" + host + "]"
			}
			r.at = &url.URL{Scheme: r.at.Scheme, Host: host}
		}
	}

	var matched []string
	for _, candidate := range candidates {
		known := slices.ContainsFunc(matched, func(m string) bool { return sameServer(m, candidate) })
		// 하위 경로를 떼고 소유자와 프로젝트가 남지 않으면 그 서버의 것이 아니라 소유자의 이름이 하위 경로와 같은 것이다
		if rest, ok := r.under(candidate); ok && !known && strings.Contains(rest, "/") {
			matched = append(matched, candidate)
		}
	}
	if len(matched) == 0 && shown == "" {
		return "", "", fmt.Errorf("이 저장소의 origin(%s)은 서버의 주소가 아닙니다", userInfo.ReplaceAllString(strings.TrimSpace(address), "$1"))
	}
	if len(matched) == 0 {
		return "", "", fmt.Errorf("이 저장소(%s)는 지금 서버(%s)의 것이 아닙니다. 이름만 다른 같은 서버이면 -R로 프로젝트를 정하세요", shown, server)
	}
	if !r.web && len(matched) > 1 && !(explicit && matched[0] == server) {
		return "", "", fmt.Errorf("SSH 주소로는 이 저장소가 %s 가운데 어느 서버의 것인지 알 수 없습니다. --server로 정하세요", strings.Join(matched, ", "))
	}
	best := matched[0]
	for _, candidate := range matched[1:] {
		if r.web && len(subPath(candidate)) > len(subPath(best)) {
			best = candidate
		}
	}
	if best != server && explicit && matched[0] != server {
		return "", "", fmt.Errorf("이 저장소는 %s의 것인데 --server나 YONA_HOST로 %s을(를) 정했습니다. --server %s을(를) 주거나 YONA_HOST를 바꾸세요", best, server, best)
	}
	if best != server && !(explicit && matched[0] == server) {
		return "", "", fmt.Errorf("이 저장소는 %s의 것인데 지금 서버는 %s입니다. --server %s을(를) 주거나 yona server use로 바꾸세요", best, server, best)
	}
	owner, project, err = r.split(server)
	if name, wiki := strings.CutSuffix(project, ".wiki"); err == nil && wiki {
		// 위키의 저장소는 `프로젝트.wiki.git`이지만, v1.6에서 옮긴 사이트에는 그런 이름의 프로젝트도 있다
		return "", "", fmt.Errorf("위키의 저장소인지 이름이 %q인 프로젝트인지 알 수 없습니다. -R %s/%s 또는 -R %s/%s(으)로 정하세요", project, owner, name, owner, project)
	}
	return owner, project, err
}

// Login은 저장하지 않고 이 호출에만 쓰는 자격 증명이다.
type Login struct{ User, Token string }

// command는 login을 쓰는 git 명령이다. login이 nil이면 저장된 자격 증명을 쓰는 보통의 명령이다.
//
// 자격 증명은 remoteURL(`서버/소유자/프로젝트`)의 서버에만 건다. git은 이 설정을 하위 모듈과 LFS와, 넘겨진 다른 호스트에도
// 쓰므로 하위 경로까지 정하지 않으면 같은 호스트의 다른 서비스에 토큰이 샌다. 기본 포트의 http이면 같은 호스트의 https에도
// 건다. 서버가 그리로 넘기는 일이 흔하다. 토큰은 명령줄이나 주소가 아니라 환경 변수로 넘기고, 빈 도우미로 저장된 토큰을 쓰는
// 도우미를 끊는다. git은 401을 받으면 도우미보다 ~/.netrc를 먼저 쓰므로 처음부터 도우미에 묻게 한다(git 2.46부터. 그 전의
// git은 이 설정을 모르고 지나간다).
func (login *Login) command(ctx context.Context, remoteURL string, args ...string) (*exec.Cmd, error) {
	if login == nil {
		return exec.CommandContext(ctx, "git", args...), nil
	}
	at, err := url.Parse(remoteURL)
	if err != nil || at.Host == "" {
		return nil, fmt.Errorf("복제 주소를 해석할 수 없습니다")
	}
	base := strings.TrimRight(path.Dir(path.Dir(at.Path)), "/.")
	servers := []string{at.Scheme + "://" + at.Host + base}
	if at.Scheme == "http" && api.Port(at) == "80" {
		servers = append(servers, "https://"+strings.TrimSuffix(at.Host, ":80")+base)
	}
	helper := `!f() { test "$1" = get || return 0; while read -r line && test -n "$line"; do case "$line" in protocol=*) scheme=${line#protocol=};; host=*) host=${line#host=};; path=*) path=${line#path=};; esac; done; ` +
		`for server in $YONA_GIT_SERVERS; do case "$scheme://$host/$path" in "$server"/*) printf 'username=%s\npassword=%s\n' "$YONA_GIT_USER" "$YONA_GIT_TOKEN"; return;; esac; done; }; f`
	var settings []string
	for _, server := range servers {
		scope := "credential." + server
		if ascii := strings.IndexFunc(at.Host, func(r rune) bool { return r > 127 }) < 0; strings.Contains(at.Host, "_") || !ascii && base != "" {
			scope = "credential" // git은 이런 호스트를 주소로 거는 설정과 맞추지 못한다. 도우미가 호스트를 확인한다
		}
		// 도우미가 하위 경로를 확인하게 경로도 묻는다. 모든 호스트에 걸면 다른 서버의 하위 모듈이 호스트로만 저장한 자격 증명을 찾지 못한다
		settings = append(settings, "-c", scope+".useHttpPath=true", "-c", scope+".helper=", "-c", scope+".helper="+helper, "-c", "http."+server+".proactiveAuth=basic")
	}
	cmd := exec.CommandContext(ctx, "git", append(settings, args...)...)
	cmd.Env = append(os.Environ(), "YONA_GIT_USER="+login.User, "YONA_GIT_TOKEN="+login.Token, "YONA_GIT_SERVERS="+strings.Join(servers, " "))
	return cmd, nil
}

// FetchBranch는 "git fetch <remoteURL> <branch>"를 현재 디렉터리에서 실행한다("yona pr checkout"의
// 1단계) — yona의 PR은 GitHub의 refs/pull/N/head 같은 특수 ref가 아니라 실제 fromProject의 평범한
// 브랜치라 이 방식으로 충분하다. 이름이 `-`로 시작하는 브랜치를 git이 옵션으로 읽지 않도록 전체 이름으로 준다.
// login이 있으면 저장된 자격 증명 대신 그것을 쓴다.
func FetchBranch(ctx context.Context, stdout, stderr interface{ Write([]byte) (int, error) }, remoteURL, branch string, login *Login) error {
	cmd, err := login.command(ctx, remoteURL, "fetch", remoteURL, "refs/heads/"+branch)
	if err != nil {
		return err
	}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git fetch %s %s 실패: %w", remoteURL, textsafe.VisibleName(branch), err)
	}
	return nil
}

// CheckoutNewBranchFromFetchHead는 "git checkout -B <branchName> FETCH_HEAD"를 실행한다(2단계).
// -B를 쓰는 이유: 같은 이름의 브랜치가 이미 있으면(예: 같은 PR을 두 번째로 checkout) gh pr
// checkout처럼 그 브랜치를 FETCH_HEAD로 갱신하기 위함이다(-b는 이미 존재하면 실패한다). 그 브랜치에 FETCH_HEAD에 없는
// 커밋이 있으면 말없이 버리지 않고 멈춘다. force이면 버린다. Git LFS는 체크아웃하며 remoteURL의
// 서버에서 파일을 내려받으므로 login을 함께 준다.
func CheckoutNewBranchFromFetchHead(ctx context.Context, stdout, stderr interface{ Write([]byte) (int, error) }, remoteURL, branchName string, force bool, login *Login) error {
	local := "refs/heads/" + branchName
	if exists := exec.CommandContext(ctx, "git", "rev-parse", "--verify", "--quiet", local).Run() == nil; exists && !force {
		if exec.CommandContext(ctx, "git", "merge-base", "--is-ancestor", local, "FETCH_HEAD").Run() != nil {
			return fmt.Errorf("로컬 브랜치 %s에 받은 브랜치에 없는 커밋이 있습니다. 버리고 다시 받으려면 --force를 주세요", textsafe.VisibleName(branchName))
		}
	}
	args := []string{"checkout", "-B", branchName, "FETCH_HEAD"}
	if !configuresLFS(ctx) {
		// 정하지 않으면 git-lfs는 origin에 묻는데, 포크가 더한 파일은 거기에 없다
		args = append([]string{"-c", "lfs.url=" + strings.TrimSuffix(remoteURL, ".git") + ".git/info/lfs"}, args...)
	}
	cmd, err := login.command(ctx, remoteURL, args...)
	if err != nil {
		return err
	}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git checkout -B %s FETCH_HEAD 실패: %w", textsafe.VisibleName(branchName), err)
	}
	return nil
}

// configuresLFS는 사용자의 설정이나 받은 브랜치의 .lfsconfig가 LFS의 주소를 정했으면 참이다.
func configuresLFS(ctx context.Context) bool {
	return exec.CommandContext(ctx, "git", "config", "--get", "lfs.url").Run() == nil ||
		exec.CommandContext(ctx, "git", "config", "--blob", "FETCH_HEAD:.lfsconfig", "--get", "lfs.url").Run() == nil
}

// OpenInBrowser는 url을 브라우저로 연다(--web/yona browse 공용). BROWSER 환경변수 또는
// "yona config set browser <명령>"으로 지정한 값이 있으면 OS 기본 브라우저 대신 그 명령을
// 쓴다(gh CLI의 browser 설정과 동일한 우선순위 — env가 config보다 우선).
func OpenInBrowser(url string) error {
	var cmd *exec.Cmd
	if custom := browserOverride(); custom != "" {
		parts, err := textsafe.SplitWords(custom)
		if err != nil {
			return fmt.Errorf("browser 설정을 읽을 수 없습니다: %w", err)
		}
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
		return fmt.Errorf("브라우저를 열 수 없습니다. 위의 주소를 직접 여세요: %w", err)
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
