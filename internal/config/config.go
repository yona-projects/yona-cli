// Package config은 yona CLI의 로컬 설정 파일([Path])을 읽고 쓴다.
// gh CLI의 ~/.config/gh/hosts.yml 패턴을 참고했다 — 서버(호스트) URL을 키로 삼아 여러 yona
// 서버에 대한 인증 정보를 동시에 보관할 수 있게 한다.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/yona-projects/yona-cli/internal/api"
	"gopkg.in/yaml.v3"
)

// Host는 한 yona 서버에 대해 저장된 인증 정보다. User는 토큰 주인의 로그인 ID다 — Git HTTP 인증이
// 사용자 이름을 토큰 주인의 로그인 ID와 대조하므로 Git 자격 증명 도우미가 함께 내보낸다.
// 옛 설정 파일에는 없을 수 있다.
type Host struct {
	Token string `yaml:"token"`
	User  string `yaml:"user,omitempty"`
	// Git은 git이 이 서버의 토큰을 쓰게 설정했으면 참이다.
	Git bool `yaml:"git,omitempty"`
}

// Credential은 Git 자격 증명 도우미가 찾은 서버, 사용자 이름, 토큰이다.
type Credential struct {
	Server string
	User   string
	Token  string
}

// Config는 config.yml 파일 전체 내용을 표현한다.
type Config struct {
	CurrentHost string            `yaml:"current_host,omitempty"`
	Hosts       map[string]Host   `yaml:"hosts,omitempty"`
	Settings    map[string]string `yaml:"settings,omitempty"`
	Aliases     map[string]string `yaml:"aliases,omitempty"`
}

// ConfigDirEnvVar를 설정하면 기본 설정 디렉터리(운영체제의 설정 폴더 아래 yona-cli) 대신 이 값을 사용한다.
// 사용자가 설정 폴더를 옮길 때 쓰며, git 자격 증명 도우미의 설정에도 이 값을 함께 적는다. 시험도 이것으로 실제 폴더를 피한다.
const ConfigDirEnvVar = "YONA_CLI_CONFIG_DIR"

// ServerEnvVar는 --server 플래그가 없을 때 사용할 기본 서버 URL을 지정하는 환경변수다.
const ServerEnvVar = "YONA_HOST"

// TokenEnvVar는 설정 파일을 거치지 않고 바로 토큰을 넘길 때 쓰는 환경변수다(CI 등에서 유용).
const TokenEnvVar = "YONA_TOKEN"

// Dir은 설정 파일이 위치한 디렉터리 경로를 반환한다.
func Dir() (string, error) {
	if dir := os.Getenv(ConfigDirEnvVar); dir != "" {
		return dir, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("설정 디렉터리를 확인할 수 없습니다: %w", err)
	}
	return filepath.Join(base, "yona-cli"), nil
}

// Path는 config.yml 파일의 전체 경로를 반환한다.
func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.yml"), nil
}

// Load는 설정 파일을 읽는다. 파일이 없으면 오류 없이 빈 Config를 반환한다(최초 실행 대응).
func Load() (*Config, error) {
	path, err := Path()
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &Config{Hosts: map[string]Host{}}, nil
		}
		return nil, fmt.Errorf("설정 파일을 읽을 수 없습니다(%s): %w", path, err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("설정 파일 형식이 올바르지 않습니다(%s): %w", path, err)
	}
	cfg.oneForm()
	return &cfg, nil
}

// Save는 설정을 config.yml에 기록한다. 토큰이 담기므로 새 파일의 권한은 0600이다. 있던 파일이면 그룹에 준 권한은 두고
// 다른 모든 사용자의 권한은 거둔다.
func Save(cfg *Config) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("설정 디렉터리를 만들 수 없습니다(%s): %w", dir, err)
	}

	path, err := Path()
	if err != nil {
		return err
	}

	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("설정을 직렬화할 수 없습니다: %w", err)
	}

	if err := ReplaceFile(path, data, func(existing os.FileMode) os.FileMode { return existing &^ 0o007 }); err != nil {
		return fmt.Errorf("설정 파일을 쓸 수 없습니다(%s): %w", path, err)
	}
	return nil
}

// CheckWritable은 설정을 저장할 수 있는지 본다. 토큰을 발급받기 전에 부른다.
func CheckWritable() error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("설정 디렉터리를 만들 수 없습니다(%s): %w", dir, err)
	}
	path, err := Path()
	if err != nil {
		return err
	}
	path = target(path)
	if err := writable(path); err != nil {
		return fmt.Errorf("설정 파일을 쓸 수 없습니다(%s): %w", path, err)
	}
	return nil
}

// writable은 저장할 수 있는지 본다. 있는 파일은 쓰려고 열어 보고, 없으면 옆에 임시 파일을 만들어 본다.
func writable(path string) error {
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if os.IsNotExist(err) {
		if file, err = os.CreateTemp(filepath.Dir(path), ".config-*.tmp"); err == nil {
			defer os.Remove(file.Name())
		}
		var where *fs.PathError
		if errors.As(err, &where) { // 적지 않은 임시 파일의 이름 대신 폴더를 알린다
			return fmt.Errorf("폴더 %s에 파일을 만들 수 없습니다: %w", filepath.Dir(path), where.Err)
		}
	}
	if err != nil {
		return err
	}
	return file.Close()
}

// CheckTarget은 path에 저장할 수 있는지 본다. 오래 걸려 내려받기 전에 부른다.
func CheckTarget(path string) error {
	if existing, err := os.Stat(path); err == nil && !existing.Mode().IsRegular() {
		if existing.IsDir() {
			return fmt.Errorf("%s은(는) 폴더입니다", path)
		}
		return nil // 장치나 파이프
	}
	return writable(target(path))
}

// target은 심볼릭 링크가 가리키는 파일이다. 그 파일이 아직 없어도 된다.
func target(path string) string {
	for range 10 {
		next, err := os.Readlink(path)
		if err != nil {
			break
		}
		if !filepath.IsAbs(next) {
			// 디렉터리도 링크일 수 있다. `..`는 실제 디렉터리에서 푼다
			dir := filepath.Dir(path)
			if real, err := filepath.EvalSymlinks(dir); err == nil {
				dir = real
			}
			next = filepath.Join(dir, next)
		}
		path = next
	}
	return path
}

// ReplaceFile은 옆에 새 파일을 다 쓴 뒤 이름을 바꾼다. 디스크가 차서 쓰지 못해도 있던 내용이 남는다. 읽기 전용 파일은
// 바꾸지 않고, 심볼릭 링크는 가리키는 파일을 바꾼다. 소유자와 그룹은 그대로 두고 권한은 mode가 정한다(새 파일은 0600).
// 장치나 파이프와, 파일은 쓸 수 있지만 폴더에는 만들 수 없거나 바꿔 끼울 수 없는 곳에는 직접 쓴다.
func ReplaceFile(path string, data []byte, mode func(existing os.FileMode) os.FileMode) error {
	// 링크를 풀기 전에 본다. 파이프로 이어진 /dev/stdout을 풀면 없는 경로가 된다
	existing, statErr := os.Stat(path)
	if statErr == nil && !existing.Mode().IsRegular() {
		return os.WriteFile(path, data, 0o600)
	}
	path = target(path)
	if statErr == nil {
		if err := writable(path); err != nil {
			return err
		}
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".config-*.tmp") // 권한은 0600이다
	if errors.Is(err, fs.ErrPermission) && statErr == nil {
		return writeInPlace(path, data, existing, mode) // 파일은 쓸 수 있지만 폴더에는 만들 수 없다
	}
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, err = temp.Write(data)
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if statErr == nil {
		perm := mode(existing.Mode().Perm())
		group, err := keepOwner(temp.Name(), existing)
		if !group {
			perm &^= 0o070
		}
		if err := errors.Join(err, os.Chmod(temp.Name(), perm)); err != nil {
			return err
		}
	}
	err = rename(temp.Name(), path)
	if statErr == nil && errors.Is(err, syscall.EBUSY) {
		return writeInPlace(path, data, existing, mode) // 컨테이너에 파일 하나만 연결한 것이라 바꿔 끼울 수 없다
	}
	return err
}

// rename은 시험이 바꿔 끼운다.
var rename = os.Rename

// writeInPlace는 있는 파일에 직접 쓴다. 내용을 쓰기 전에 권한을 맞추고, 맞추지 못해 다른 사람이 읽게 되면 쓰지 않는다.
func writeInPlace(path string, data []byte, existing os.FileInfo, mode func(existing os.FileMode) os.FileMode) error {
	if err := os.Chmod(path, mode(existing.Mode().Perm())); err != nil && existing.Mode().Perm()&0o007 != 0 {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// SetHost는 서버 URL에 대한 토큰을 저장하고, 이를 현재(current) 호스트로 지정한다.
func (c *Config) SetHost(server, token string) {
	if c.Hosts == nil {
		c.Hosts = map[string]Host{}
	}
	c.Hosts[server] = Host{Token: token}
	c.CurrentHost = server
}

// SetHostUser는 SetHost와 같되 토큰 주인의 로그인 ID도 함께 저장한다.
func (c *Config) SetHostUser(server, token, user string) {
	git := c.Hosts[server].Git // 다시 로그인해도 git에 건 것은 그대로이다
	c.SetHost(server, token)
	c.Hosts[server] = Host{Token: token, User: user, Git: git}
}

// LookupCredential은 Git이 물어 온 스킴(protocol), 호스트(host, 포트가 있으면 "host:port"), 저장소의 경로(path)에
// 해당하는 서버의 자격 증명을 찾는다. 호스트 이름은 대소문자와 국제화 이름의 표기를 가리지 않고 기본 포트는 적지 않은 것과 같다. 한 호스트에
// 서버가 여럿이면 하위 경로가 가장 길게 맞는 서버이다. 경로를 받지 못했는데 서버가 여럿이면 다른 서버에 토큰을 보내지 않도록
// 찾지 못한 것으로 답하고, ambiguous에 그 서버들을 돌려준다.
func (c *Config) LookupCredential(protocol, host, path string) (found Credential, ambiguous []string) {
	// LFS는 늘 `프로젝트.git/info/lfs`로 묻는다. `info`나 `lfs`로 시작하는 이름도 있어 `.git`이 앞에 있을 때만 뗀다
	if i := strings.LastIndex(path+"/", ".git/info/lfs/"); i >= 0 {
		path = path[:i]
	}
	path = strings.Trim(path, "/") + "/"
	origin := func(scheme, host string) string {
		u, err := url.Parse(strings.ToLower(scheme) + "://" + host)
		if err != nil {
			return ""
		}
		return u.Scheme + "://" + api.HostKey(u.Hostname()) + ":" + api.Port(u)
	}

	longest := -1
	bases := map[string]bool{}
	servers := slices.Sorted(maps.Keys(c.Hosts))
	for _, server := range servers {
		entry := c.Hosts[server]
		u, err := url.Parse(server)
		if err != nil || u.Host == "" || entry.Token == "" || origin(u.Scheme, u.Host) != origin(protocol, host) {
			continue
		}
		base := strings.Trim(u.Path, "/") + "/"
		if path != "/" && base != "/" && !strings.HasPrefix(path, base) {
			continue
		}
		// 하위 경로를 떼고 소유자와 프로젝트가 남지 않으면 그 서버의 것이 아니라 소유자의 이름이 하위 경로와 같은 것이다
		if rest := strings.Trim(strings.TrimPrefix(path, base), "/"); path != "/" && base != "/" && !strings.Contains(rest, "/") {
			continue
		}
		bases[base] = true
		ambiguous = append(ambiguous, server)
		if len(base) > longest || len(base) == longest && server == c.CurrentHost {
			longest = len(base)
			found = Credential{Server: server, User: entry.User, Token: entry.Token}
		}
	}
	if path == "/" && len(bases) > 1 {
		return Credential{}, ambiguous
	}
	return found, nil
}

// RemoveHost는 서버 URL에 대한 저장된 인증 정보를 삭제한다. 그 서버가 current host였다면
// current host도 함께 지운다(다른 host가 남아 있어도 자동으로 승격하지 않음 — 명시적 재로그인 유도).
func (c *Config) RemoveHost(server string) {
	delete(c.Hosts, server)
	if c.CurrentHost == server {
		c.CurrentHost = ""
	}
}

// GetSetting은 "yona config"로 저장된 설정값을 반환한다("yona alias"의 별칭 이름과는 별개
// 네임스페이스다).
func (c *Config) GetSetting(key string) (string, bool) {
	value, ok := c.Settings[key]
	return value, ok
}

// SetSetting은 "yona config set"으로 설정값을 저장한다.
func (c *Config) SetSetting(key, value string) {
	if c.Settings == nil {
		c.Settings = map[string]string{}
	}
	c.Settings[key] = value
}

// SetAlias는 "yona alias set"으로 별칭을 등록한다(같은 이름이 있으면 덮어쓴다).
func (c *Config) SetAlias(name, expansion string) {
	if c.Aliases == nil {
		c.Aliases = map[string]string{}
	}
	c.Aliases[name] = expansion
}

// RemoveAlias는 "yona alias delete"로 별칭을 삭제한다. 등록된 적 없는 이름이면 false를
// 반환한다.
func (c *Config) RemoveAlias(name string) bool {
	if _, ok := c.Aliases[name]; !ok {
		return false
	}
	delete(c.Aliases, name)
	return true
}

// NotRegistered는 [ErrHostNotRegistered]에 로그인한 서버의 목록을 붙인 것이다.
func (c *Config) NotRegistered() error {
	if len(c.Hosts) == 0 {
		return ErrHostNotRegistered
	}
	return fmt.Errorf("%w(로그인한 서버: %s)", ErrHostNotRegistered, strings.Join(slices.Sorted(maps.Keys(c.Hosts)), ", "))
}

// ErrHostNotRegistered는 "yona server use"에 등록된 적 없는 호스트를 넘겼을 때 반환된다.
var ErrHostNotRegistered = fmt.Errorf("등록되지 않은 서버입니다 — 먼저 'yona auth login --server <서버>'로 로그인하세요")

// UseHost는 이미 로그인된(토큰이 저장된) 서버로 current host만 전환한다("yona server use") —
// gh CLI의 "gh auth switch"에 대응하되, 토큰은 그대로 재사용하고 재로그인을 요구하지 않는다.
// 등록되지 않은 호스트면 ErrHostNotRegistered를 반환한다.
func (c *Config) UseHost(server string) error {
	if _, ok := c.Hosts[server]; !ok {
		return c.NotRegistered()
	}
	c.CurrentHost = server
	return nil
}

// ErrNoHost는 로그인된 서버가 하나도 없을 때 반환된다.
var ErrNoHost = fmt.Errorf("로그인된 yona 서버가 없습니다 — 먼저 'yona auth login --server https://yona.example.com'처럼 로그인하세요")

// Environment는 환경 변수의 값이다. 정하지 않았으면 빈 문자열이고, 정했지만 비어 있으면 오류다. 비밀 값이
// 빠진 CI가 저장된 전권 토큰이나 다른 서버로 조용히 넘어가지 않게 한다.
func Environment(name string) (string, error) {
	value, set := os.LookupEnv(name)
	if value = strings.TrimSpace(value); set && value == "" {
		return "", fmt.Errorf("환경 변수 %s의 값이 비어 있습니다. 값을 넣거나 변수를 지우세요", name)
	}
	return value, nil
}

// userInfo는 주소의 `아이디:비밀번호@`이다. 웹에 보이는 복제 주소에 아이디가 있다. 비밀번호에 `%`나 `@`가 그대로 들어 있기도 해서 주소를
// 읽기 전에 뗀다.
var userInfo = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9+.-]*://)[^/]*@`)

// beforeAt은 읽을 수 없는 주소를 오류에 보일 때 가리는 부분이다. 어디까지가 비밀번호인지 몰라 마지막 `@`까지 모두 가린다.
var beforeAt = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9+.-]*://)?.*@`)

// trailing은 주소의 끝에 남은 `/`와 빈 `?`, `#`이다.
var trailing = regexp.MustCompile(`[/?#]+$`)

// CleanAddress는 저장하고 견줄 때 쓰는 주소다. 같은 서버이면 어떻게 적어도 같은 글자가 되게, 방식과 호스트를 소문자의 ASCII로
// 바꾸고 사용자 이름, 기본 포트와 끝의 점, 슬래시를 뗀다. 주소로 읽을 수 없으면 앞뒤 공백과 끝의 슬래시만 뗀다.
func CleanAddress(address string) string {
	address = userInfo.ReplaceAllString(strings.TrimSpace(address), "$1")
	// 브라우저의 주소 줄에서 베끼면 끝에 빈 `#`이나 `?`가 남기도 한다. 뒤에 무엇이 더 있으면 RequireAddress가 거절한다
	address = trailing.ReplaceAllString(address, "")
	u, err := url.Parse(address)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return address
	}
	host := api.HostKey(u.Hostname())
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port := u.Port(); port != "" && !(u.Scheme == "http" && port == "80" || u.Scheme == "https" && port == "443") {
		host += ":" + port
	}
	u.Host = host
	return u.String()
}

// oneForm은 저장된 주소를 [CleanAddress]의 표기로 바꾼다. 전의 판은 적은 그대로 저장해 같은 서버가 둘일 수 있다. 그러면 지금
// 서버의 것을, 아니면 이미 바른 표기로 적힌 것을 남긴다. 둘 가운데 하나라도 git에 걸었으면 건 것이다.
func (c *Config) oneForm() {
	hosts := map[string]Host{}
	rank := func(server string) int {
		switch server {
		case c.CurrentHost:
			return 2
		case CleanAddress(server):
			return 1
		}
		return 0
	}
	servers := slices.Sorted(maps.Keys(c.Hosts))
	slices.SortStableFunc(servers, func(a, b string) int { return rank(a) - rank(b) })
	for _, server := range servers { // 뒤의 것이 남는다
		host, clean := c.Hosts[server], CleanAddress(server)
		host.Git = host.Git || hosts[clean].Git
		hosts[clean] = host
	}
	c.Hosts, c.CurrentHost = hosts, CleanAddress(c.CurrentHost)
}

// ErrBlankAddress는 서버 주소에 슬래시와 공백뿐일 때의 오류다.
var ErrBlankAddress = fmt.Errorf("서버 주소가 비어 있습니다. --server나 %s에 https://yona.example.com 같은 주소를 주세요", ServerEnvVar)

// RequireAddress는 사용자가 준 서버 주소를 [CleanAddress]의 표기로 돌려준다. http나 https의 주소가 아니면 오류다.
func RequireAddress(address string) (string, error) {
	if address = CleanAddress(address); address == "" {
		return "", ErrBlankAddress
	}
	if u, err := url.Parse(address); err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("서버 주소(%s)를 읽을 수 없습니다. https://yona.example.com처럼 http나 https로 시작하고 물음표나 #이 없는 주소를 주세요", beforeAt.ReplaceAllString(address, "$1"))
	}
	return address, nil
}

// ResolveServer는 명령행 --server 플래그, YONA_HOST 환경변수, 설정 파일의 current_host 순으로
// 사용할 서버 URL을 결정한다.
func ResolveServer(flagServer string) (string, error) {
	if flagServer != "" {
		return RequireAddress(flagServer)
	}
	if envServer, err := Environment(ServerEnvVar); err != nil {
		return "", err
	} else if envServer != "" {
		return RequireAddress(envServer)
	}
	cfg, err := Load()
	if err != nil {
		return "", err
	}
	if cfg.CurrentHost == "" && len(cfg.Hosts) > 0 {
		return "", fmt.Errorf("지금 쓸 서버를 정하지 않았습니다. 'yona server use <서버>'로 고르세요(로그인한 서버: %s)", strings.Join(slices.Sorted(maps.Keys(cfg.Hosts)), ", "))
	}
	if cfg.CurrentHost == "" {
		return "", ErrNoHost
	}
	return cfg.CurrentHost, nil
}

// serverForToken은 [ResolveServer]와 같되, 토큰을 받았는데 서버를 모르면 로그인하라고 하지 않고 서버를 정하라고 알린다.
func serverForToken(flagServer string) (string, error) {
	server, err := ResolveServer(flagServer)
	if errors.Is(err, ErrNoHost) {
		return "", fmt.Errorf("토큰은 있지만 어느 서버의 것인지 모릅니다. --server나 환경 변수 %s에 서버 주소를 주세요", ServerEnvVar)
	}
	return server, err
}

// ResolveToken은 --token 플래그, YONA_TOKEN 환경변수, 설정 파일에 저장된 서버별 토큰 순으로
// 사용할 토큰을 결정한다.
func ResolveToken(flagServer, flagToken string) (server string, token string, err error) {
	if flagToken != "" {
		server, err = serverForToken(flagServer)
		if err != nil {
			return "", "", err
		}
		return server, strings.TrimSpace(flagToken), nil
	}
	envToken, err := Environment(TokenEnvVar)
	if err != nil {
		return "", "", err
	}
	if envToken != "" {
		server, err = serverForToken(flagServer)
		if err != nil {
			return "", "", err
		}
		return server, envToken, nil
	}

	server, err = ResolveServer(flagServer)
	if err != nil {
		return "", "", err
	}
	cfg, err := Load()
	if err != nil {
		return "", "", err
	}
	host, ok := cfg.Hosts[server]
	if !ok && len(cfg.Hosts) > 0 {
		return "", "", fmt.Errorf("%s 서버에는 로그인하지 않았습니다. 주소를 확인하거나 'yona auth login --server %s'로 로그인하세요", server, server)
	}
	if !ok || host.Token == "" {
		return "", "", ErrNoHost
	}
	return server, host.Token, nil
}
