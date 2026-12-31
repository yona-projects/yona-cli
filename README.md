# yona-cli

[![Release](https://img.shields.io/github/v/release/yona-projects/yona-cli)](https://github.com/yona-projects/yona-cli/releases)

[yona](https://github.com/yona-projects/yona) 서버의 REST API를 감싸는 커맨드라인 도구다.
GitHub CLI(`gh`)와 사용법이 같다.

## 설치

```bash
curl -fsSL https://raw.githubusercontent.com/yona-projects/yona-cli/main/install.sh | sh
```

Linux/macOS(amd64/arm64) 바이너리를 [GitHub Releases](https://github.com/yona-projects/yona-cli/releases)에서 받아 `~/.local/bin`에 설치한다. 설치 경로는 `YONA_INSTALL_DIR`로, 버전은 `YONA_VERSION`(예: `v0.1.1`)으로 지정할 수 있다. Windows는 Releases 페이지에서 `.zip`을 내려받는다.

소스에서 직접 빌드하려면:

```bash
go build -o bin/yona .
```

Homebrew/Scoop/`.deb`/`.rpm` 패키지는 아직 지원하지 않는다.

## 사용법

```bash
# 로그인 (화면에 나온 코드를 브라우저에서 승인한다)
yona auth login --server https://yona.example.com

# 로그인 상태 확인
yona auth status

# 이슈/PR/프로젝트 조회 (--repo 생략 시 현재 디렉터리의 git origin remote로 자동감지)
yona project list acme
yona project view acme/widgets
yona issue list
yona issue view 42
yona pr list

# 로그아웃
yona auth logout
```

## 인증

`yona auth login`은 코드를 보여 주고 브라우저를 연다. 로그인한 브라우저에서 그 코드를 승인하면 토큰이 발급되어 설정 파일에 저장된다. 미리 발급받은 토큰은 필요 없다. 브라우저가 없는 컴퓨터에서는 `--no-browser`로 주소와 코드만 본다. 요청할 범위는 `--scopes`로 좁힌다.

이미 발급받은 토큰이 있으면 표준입력으로 저장한다. `--token <값>`도 되지만 셸 기록에 토큰이 남는다.

```bash
yona auth login --server https://yona.example.com --with-token < token.txt
```

CI나 봇처럼 권한을 좁히고 싶을 때는 필요한 범위만 고른 토큰을 발급받아 `--token`이나 `YONA_TOKEN`으로 넘긴다. 이 값은 설정 파일에 저장되지 않고 해당 호출에만 적용된다. `--token`이나 `YONA_TOKEN`이 비어 있으면 저장된 토큰을 쓰지 않고 오류로 끝난다. `YONA_HOST`도 같다.

```bash
yona issue list --repo acme/widgets --token <제한된 토큰>
```

서버와 토큰은 다음 순서로 결정된다.

1. `--server`/`--token` 플래그
2. `YONA_HOST`/`YONA_TOKEN` 환경변수
3. 설정 파일에 저장된 값(`yona auth login`이 기록). 위치는 Linux에서 `~/.config/yona-cli/config.yml`, macOS에서 `~/Library/Application Support/yona-cli/config.yml`, Windows에서 `%AppData%\yona-cli\config.yml`이고, `YONA_CLI_CONFIG_DIR`로 폴더를 바꿀 수 있다

## 공통 플래그

`gh` CLI와 동일한 관례를 따른다.

- **`--repo`/`-R`**: 생략하면 현재 디렉터리의 `git remote get-url origin`으로 owner/project를 자동감지한다(지금 서버의 하위 경로를 떼고 마지막 조각을 프로젝트로, 앞의 모두를 owner로 본다). 다른 서버의 저장소이면 멈춘다. git 저장소 밖이면 오류를 반환한다.
- **`--json <fields>`**: 콤마로 구분한 필드만 JSON으로 출력한다(예: `--json number,title,state`). 필드 목록은 필수이고, 없는 이름을 주면 쓸 수 있는 이름을 알리고 끝난다.
- **`-L, --limit <N>`**: 결과 개수를 제한한다. `issue list`와 `pr list`는 한 쪽의 개수(1에서 100)이고 나머지는 `--page`로 본다. `project list`에는 상한이 없다.
- **`--web`**: API 호출 대신 해당 리소스의 웹 페이지를 브라우저로 연다(`issue list`, `issue view`, `pr list`, `pr view`, `project view`).

이름, 역할, 리뷰어, `--token`, `--server`, `--repo`처럼 비울 수 없는 옵션과 인자에 빈 값을 주면 요청을 보내지 않고 오류로 끝난다. 본문과 설명은 빈 값을 주면 비워지고, 목록과 검색의 거르는 조건은 빈 값이면 생략한 것과 같다(`--state`를 생략하면 목록은 열린 것만, `yona search prs`는 모두 나온다).

## 명령어

### `yona auth`

| 명령 | 설명 |
|---|---|
| `yona auth login [--server <URL>] [--with-token\|--token <값>] [--scopes <범위>] [--no-browser] [--no-git-setup]` | 브라우저에서 승인해 로그인. `--server`를 생략하면 지금 서버이다. Git 자격 증명 도우미도 설정한다(`--no-git-setup`으로 생략) |
| `yona auth logout` | 로그인 정보와 그 서버의 Git 자격 증명 도우미 설정 삭제 |
| `yona auth status` | 로그인 상태 표시(토큰은 마스킹) |
| `yona auth token` | 명령이 실제로 쓸 토큰 출력 |
| `yona auth setup-git` | git clone/push가 저장된 토큰을 쓰도록 Git 자격 증명 도우미 설정. 호스트 이름에 밑줄이 있는 서버는 git이 지원하지 않으므로 밑줄이 없는 이름이나 IP 주소로 로그인한다 |

### `yona server`

여러 yona 서버를 오갈 때 쓴다. `use`는 이미 로그인된 서버로 전환만 하며 재로그인을 요구하지 않는다.

| 명령 | 설명 |
|---|---|
| `yona server list` | 로그인된 서버 목록(현재 서버는 `*` 표시) |
| `yona server use <서버 URL>` | 이미 로그인된 서버로 전환 |

### `yona browse`

| 명령 | 설명 |
|---|---|
| `yona browse [--repo <owner/project>]` | 프로젝트 홈 열기 |
| `yona browse issue <number> [--repo ...]` | 이슈 상세 페이지 열기 |
| `yona browse pr <number> [--repo ...]` | PR 상세 페이지 열기 |

### `yona issue`

| 명령 | 설명 |
|---|---|
| `yona issue list [-R <owner/project>] [--state] [--assignee] [--label] [--author] [--created-since] [--created-until] [-L N] [--page] [--json fields] [--web]` | 목록. `--created-since`는 이상, `--created-until`은 미만(날짜만 쓰면 UTC 0시). `--json`에 `closedAt`, `authorFirstTime`을 쓸 수 있다 |
| `yona issue view <number> [-R ...] [--json fields] [--web]` | 조회 |
| `yona issue create [-R <owner/project>] --title <제목> [--body] [--assignee] [--label]` | 생성 |
| `yona issue edit <number> [-R ...] [--title] [--body] [--assignee\|--remove-assignee] [--label]` | 수정(생략한 항목은 그대로). `--label`은 라벨 전체를 지정한 것으로 바꾼다. 이름이 같은 라벨이 여러 분류에 있으면 `분류/이름`이나 따옴표로 감싼 번호(`'#12'`)로 적는다 |
| `yona issue comment <number> [-R ...] --body <내용>` | 댓글 작성. 서버는 이 명령과 `close`, `reopen`으로는 아무에게도 알리지 않는다(`create`는 알리고, `edit`은 담당자나 본문이 바뀔 때만 알린다) |
| `yona issue close <number> [-R ...]` | 닫기 |
| `yona issue reopen <number> [-R ...]` | 다시 열기 |
| `yona issue transfer <number> [-R ...] --to <owner/project>` | 다른 프로젝트로 이동 |
| `yona issue status [--state] [--filter] [--page] [--json fields]` | 담당/작성/댓글단/멘션된/즐겨찾기한/공유받은 이슈 현황. 모든 쪽을 읽으며 `--page`를 주면 그 쪽(10건)만 본다. `--filter all`은 댓글단 이슈와 공유받은 이슈를 뺀다 |

### `yona pr`

| 명령 | 설명 |
|---|---|
| `yona pr list [-R <owner/project>] [--state open\|closed\|merged\|all] [--author] [--assignee] [--review-requested] [--search] [--label] [--created-since] [--created-until] [--updated-before] [--merged-since] [--merged-until] [--sort updated\|created] [-L N] [--page] [--json fields] [--web]` | 목록. 기간 옵션은 이상과 미만(날짜만 쓰면 UTC 0시), `--state` 없이 병합한 기간만 주면 병합된 것을 찾는다. `--json`에 `authorFirstTime`을 쓸 수 있다 |
| `yona pr view <number> [-R ...] [--json fields] [--web]` | 조회 |
| `yona pr create [-R <owner/project>] --title <제목> --from <owner/project> --from-branch <브랜치> --to-branch <브랜치> [--body]` | 생성(`--from`은 fork 프로젝트를 "owner/project" 형식으로 지정) |
| `yona pr edit <number> [-R ...] [--title] [--body] [--assignee\|--remove-assignee] [--add-label] [--remove-label] [--add-reviewer ID[,ID]] [--remove-reviewer ID[,ID]]` | 수정(생략한 항목은 그대로). 리뷰어에는 팀(`조직/팀`)도 쓸 수 있다(Yona 2.1 이상) |
| `yona pr merge <number> [-R ...] [--method merge\|squash\|rebase] [--commit-title] [--commit-message] [--json fields]` | 머지. `--method`를 생략하면 프로젝트의 기본 방식이고, 프로젝트가 허용하지 않은 방식은 서버가 거절한다. `--json`에 `mergedCommitIdTo`, `mergeMethod`를 쓸 수 있다 |
| `yona pr close <number> [-R ...]` | 닫기 |
| `yona pr reopen <number> [-R ...]` | 다시 열기 |
| `yona pr diff <number> [-R ...] [--json fields]` | 변경된 파일과 내용(`--json`에 `path`, `oldPath`, `status`, `patch`). 단말기에 바로 출력하면 내용의 숨은 문자를 `<U+202E>`처럼 드러낸다. 파이프나 파일로 보내면 내용은 원문 그대로이고 파일 이름의 숨은 문자만 드러낸다 |
| `yona pr comment <number> [-R ...] --body <내용>` | PR 전체에 댓글 작성 |
| `yona pr review <number> [-R ...] (--approve\|--request-changes\|--comment) [--body]` | Approve/Request changes/Comment 판정 제출 (리뷰어 지정은 `pr edit --add-reviewer`) |
| `yona pr checkout <number> [-R ...] [--force]` | fromProject/fromBranch로 로컬 브랜치 생성 |

### `yona project`

| 명령 | 설명 |
|---|---|
| `yona project list <owner> [-L N] [--json fields]` | owner 아래 프로젝트 목록 |
| `yona project view <owner/project> [--json fields] [--web]` | 프로젝트 조회 |
| `yona project create <owner/name> [--overview] [--scope PUBLIC\|PROTECTED\|PRIVATE] [--vcs GIT\|Subversion\|Mercurial]` | 생성. owner가 본인이면 내 계정에, 아니면 그 조직에 만든다. 토큰에 `repo` 범위가 있어야 한다 |
| `yona project fork <owner/project> [--to-owner <대상>] [--to-name <이름>]` | 자신의 계정 또는 조직 아래로 fork |
| `yona project edit <owner/project> [--name] [--overview] [--scope] [--default-branch]` | 설정 수정(생략한 필드는 기존 값 유지) |
| `yona project delete <owner/project> --yes` | 삭제(되돌릴 수 없음) |

### `yona label`

| 명령 | 설명 |
|---|---|
| `yona label list [-R <owner/project>] [--json fields]` | 목록 |
| `yona label create [-R ...] --name --color --category` | 생성 |
| `yona label edit <id> [-R ...] [--name] [--color] [--category]` | 수정 |
| `yona label delete <id> [-R ...]` | 삭제 |

### `yona tag`

| 명령 | 설명 |
|---|---|
| `yona tag list [-R <owner/project>] [--json fields]` | 목록(lightweight/annotated 구분) |
| `yona tag create <name> [-R ...] [--target] [--message]` | 생성(`--message`를 주면 annotated 태그, 생략하면 lightweight 태그). Mercurial 프로젝트에서는 태그를 만들거나 지울 때마다 기본 브랜치에 커밋이 하나 늘고, `--message`는 그 커밋의 글이다 |
| `yona tag delete <name> [-R ...]` | 삭제(매니저/조직관리자 권한 필요) |

### `yona wiki`

프로젝트 위키 페이지를 다룬다. 페이지는 제목으로 가리키며 제목의 공백은 페이지 이름에서 하이픈이 된다(`My Page`와 `My-Page`는 같은 페이지). 본문에는 `[[페이지]]`, `[[글자|페이지]]` 링크를 쓸 수 있다. 하위 경로(슬래시)는 지원하지 않는다. 읽기는 프로젝트를 읽을 수 있으면 되고 쓰기는 프로젝트 구성원이어야 한다.

| 명령 | 설명 |
|---|---|
| `yona wiki list [-R <owner/project>] [--query] [--json fields]` | 페이지 목록(`--query`로 제목 검색) |
| `yona wiki view <title> [-R ...] [--revision <커밋>] [--json fields]` | 페이지 원문 조회(`--revision`은 옛 시점의 내용) |
| `yona wiki create <title> [-R ...] [--content <텍스트>\|--content-file <파일>] [--message]` | 페이지 생성 |
| `yona wiki edit <title> [-R ...] [--new-title] [--content\|--content-file] [--message]` | 페이지 수정(`--new-title`만 주면 이름만 바뀐다) |
| `yona wiki delete <title> [-R ...] [--message]` | 페이지 삭제 |
| `yona wiki history <title> [-R ...] [--page] [--page-size] [--json fields]` | 리비전 목록(다른 명령과 달리 `--page`는 0부터 센다) |
| `yona wiki diff <commit-id> <title> [-R ...]` | 해당 리비전의 변경 내용 |
| `yona wiki compare <rev-a> <rev-b> <title> [-R ...]` | 두 리비전 사이의 변경 내용 |
| `yona wiki attach <file> [-R ...] [--name] [--message]` | 파일을 위키 `uploads/`에 올리고 본문에 넣을 마크다운 조각을 출력 |
| `yona wiki file <name> [-R ...]` | 첨부 파일(`uploads/<name>`) 내용을 표준 출력으로 내려받기 |

`--content-file`은 `-`를 주면 표준입력에서 읽는다(`--content`와 동시에 쓸 수 없음).

### `yona search`

| 명령 | 설명 |
|---|---|
| `yona search issues <query> [--page] [--json fields]` | 이슈 검색 |
| `yona search prs <query> [--state] [--page] [--json fields]` | 풀 리퀘스트 검색 |
| `yona search projects <query> [--page] [--json fields]` | 프로젝트 검색 |

### `yona org`

조회는 `read:org`(소속 프로젝트는 `read:repo`나 `public_repo`도), 생성과 수정은 `admin:org` 범위의 토큰이 필요하다.

| 명령 | 설명 |
|---|---|
| `yona org list [--json fields]` | 내가 속한 조직과 역할 목록 |
| `yona org view <name> [--json fields]` | 조직 조회(소속 프로젝트 포함) |
| `yona org create <name> [--description] [--json fields]` | 조직 생성(만든 사람이 조직 관리자가 된다) |
| `yona org edit <name> [--name] [--description] [--json fields]` | 이름이나 설명 수정(지정한 항목만 바뀜, 조직 관리자만). 이름을 바꾸면 소속 프로젝트와 저장소의 주소도 바뀐다 |

### `yona team`

조직의 팀이다. Yona 2.1 이상의 서버가 필요하다. 필요한 토큰 범위는 다음과 같다.

- 조회는 `read:org`, 변경은 `write:org`이다.
- `team view`의 프로젝트 목록과 `team list`의 프로젝트 수(`projectCount`)는 `read:repo`(공개 프로젝트만이면 `public_repo`)도 있어야 한다. `read:repo`나 `repo`가 없으면 나오지 않거나 세지 않은 프로젝트가 있을 수 있다고 표준 오류로 알린다.
- `team project add`와 `remove`는 `repo`(공개 프로젝트이면 `public_repo`)도 있어야 한다.
- `team edit --all-projects`는 항상 `repo`도 있어야 한다.

| 명령 | 설명 |
|---|---|
| `yona team list <조직> [--json fields]` | 팀 목록(조직에 속한 사람과 사이트 관리자만) |
| `yona team view <조직>/<팀> [--json fields]` | 팀, 구성원, 프로젝트 권한 |
| `yona team create <조직>/<팀> [--description] [--json fields]` | 팀 생성(조직에 속한 사람이 만들면 담당자가 된다). 조직 설정에서 조직 관리자만 만들도록 막을 수 있다 |
| `yona team edit <조직>/<팀> [--name] [--description] [--notifications=true\|false] [--all-projects read\|write\|admin\|none] [--json fields]` | 지정한 항목만 수정. `--all-projects`는 비공개 프로젝트까지 조직의 모든 프로젝트를 열며 조직 관리자만 쓴다 |
| `yona team delete <조직>/<팀> --yes` | 팀 삭제(조직 관리자만) |
| `yona team member add <조직>/<팀> <로그인ID> [--role member\|maintainer]` | 조직 구성원을 팀에 넣거나 역할 변경. 조직 구성원이 아니거나 활성 계정이 아니면 서버가 거절한다 |
| `yona team member remove <조직>/<팀> <로그인ID>` | 팀에서 빼기 |
| `yona team project add <조직>/<팀> <프로젝트> --permission read\|write\|admin` | 프로젝트 권한 부여나 변경(그 프로젝트의 관리자와 조직 관리자) |
| `yona team project remove <조직>/<팀> <프로젝트>` | 직접 준 프로젝트 권한 회수 |

### `yona admin`

`yona admin backup`은 사이트 관리자의 토큰에 `site_admin` 범위가 있어야 한다. 기본 로그인은 이 범위를 요청하지 않으므로 `403`으로 끝난다. 같은 컴퓨터에서 다시 로그인하면 전의 토큰을 대신하므로 늘 쓰는 범위도 함께 적는다.

```sh
yona auth login --scopes "repo user admin:org admin:gpg_key admin:ssh_key admin:deploy_key site_admin"
```

| 명령 | 설명 |
|---|---|
| `yona admin backup export [-o <파일>]` | 전체 백업 다운로드(사이트 매니저 전용) |
| `yona admin backup import <파일> --yes` | 전체 복원(기존 데이터 완전 교체) |
| `yona admin webhook create --repo <owner/project> --url <URL> [--secret][--git-push][--type]` | 웹훅 생성 |
| `yona admin webhook delete <id> --repo <owner/project>` | 웹훅 삭제 |
| `yona admin webhook list --repo <owner/project> [--json fields]` | 웹훅 목록 |
| `yona admin permission add <loginId> --repo <owner/project> [--role manager\|member]` | 멤버 추가 |
| `yona admin permission update-role <loginId> <manager\|member> --repo <owner/project>` | 역할 변경 |
| `yona admin permission remove <loginId> --repo <owner/project>` | 멤버 제거 |
| `yona admin permission list --repo <owner/project> [--json fields]` | 멤버/권한 목록 |

### `yona api`

| 명령 | 설명 |
|---|---|
| `yona api <path> [-X <메서드>] [-f key=value] [-H "Key: Value"] [--input <파일>]` | CLI가 감싸지 않은 엔드포인트를 직접 호출한다. `-X`를 생략하면 본문이 있을 때 POST, 없으면 GET이다. `--input -`는 표준입력이다. `-f`의 값은 언제나 문자열이므로 참, 거짓이나 숫자는 `--input`으로 보낸다 |

```bash
yona api /-_-api/v1/owners/acme/projects
yona api -X PATCH -f title=hello -f body=world /-_-api/v1/owners/acme/projects/widgets/issues/1
yona api -X DELETE /-_-api/v1/owners/acme/projects/widgets/issues/1
echo '{"title":"raw body"}' | yona api -X PATCH --input - /-_-api/v1/owners/acme/projects/widgets/issues/1
```

### `yona config`

| 명령 | 설명 |
|---|---|
| `yona config get <key>` | 설정값 조회 |
| `yona config set <key> <value>` | 설정값 저장 |
| `yona config list` | 지원 키와 현재 값 목록 |

지원 키: `browser`(`--web`/`browse` 계열이 열 브라우저 명령, `BROWSER` 환경변수가 우선한다). `yona config set browser ""`로 운영체제의 기본 브라우저로 되돌린다.

### `yona alias`

| 명령 | 설명 |
|---|---|
| `yona alias set <name> <expansion>` | 별칭 등록(예: `yona alias set pv "pr view"`) |
| `yona alias list` | 등록된 별칭 목록 |
| `yona alias delete <name>` | 별칭 삭제 |

다른 yona 하위 명령으로만 확장되는 별칭만 지원한다(셸 명령 별칭은 지원하지 않는다). 기존 최상위 명령과 이름이 겹치는 별칭은 등록할 수 없다.

### 기타

| 명령 | 설명 |
|---|---|
| `yona status [--json fields]` | 담당 이슈와 풀 리퀘스트, 리뷰 요청, 멘션, 최근 알림을 한 화면에 표시 |

- `yona --version` — 버전 출력
- `yona completion [bash|zsh|fish|powershell]` — 쉘 자동완성 스크립트 생성

## 개발

```
.
├── main.go              # 진입점
├── install.sh            # 설치 스크립트
├── scripts/release.sh     # 릴리즈 빌드 및 배포
├── cmd/                  # Cobra 명령 트리
├── internal/api/          # yona REST API HTTP 클라이언트
├── internal/gitutil/      # 로컬 git 연동
├── internal/weburl/       # 웹 UI 페이지 URL 계산
├── internal/textsafe/      # 단말기에 보일 글 다듬기
└── internal/config/       # 설정 파일 로드/저장
```

```bash
go test ./...
```

실제 yona 서버 없이 `net/http/httptest`로 서버 응답을 목킹해 검증한다.

## 알려진 제한사항

- SSH 인증, `runner`/`workflow`, `mcp serve`는 CLI 명령으로 제공하지 않는다.
- Homebrew/Scoop/`.deb`/`.rpm` 패키지 배포는 아직 지원하지 않는다.
