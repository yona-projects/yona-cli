// Package config은 yona CLI의 로컬 설정 파일(~/.config/yona-cli/config.yml)을 읽고 쓴다.
// gh CLI의 ~/.config/gh/hosts.yml 패턴을 참고했다 — 서버(호스트) URL을 키로 삼아 여러 yona
// 서버에 대한 인증 정보를 동시에 보관할 수 있게 한다.
package config

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Host는 한 yona 서버에 대해 저장된 인증 정보다. User는 토큰 주인의 로그인 ID다 — Git HTTP 인증이
// 사용자 이름을 토큰 주인의 로그인 ID와 대조하므로 Git 자격 증명 도우미가 함께 내보낸다.
// 옛 설정 파일에는 없을 수 있다.
type Host struct {
	Token string `yaml:"token"`
	User  string `yaml:"user,omitempty"`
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

// ConfigDirEnvVar를 설정하면 기본 설정 디렉터리(~/.config/yona-cli) 대신 이 값을 사용한다.
// 테스트에서 실제 홈 디렉터리를 건드리지 않기 위한 용도다.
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
	if cfg.Hosts == nil {
		cfg.Hosts = map[string]Host{}
	}
	return &cfg, nil
}

// Save는 설정을 config.yml에 기록한다. 토큰이 담기므로 파일 권한을 0600으로 제한한다.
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

	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("설정 파일을 쓸 수 없습니다(%s): %w", path, err)
	}
	return nil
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
	c.SetHost(server, token)
	c.Hosts[server] = Host{Token: token, User: user}
}

// LookupCredential은 Git이 물어 온 스킴(protocol)과 호스트(host, 포트가 있으면 "host:port")에 해당하는
// 서버의 자격 증명을 찾는다. 서버 URL에 경로(컨텍스트 경로)나 끝 슬래시가 있어도 스킴과 호스트만 비교하고,
// 호스트 이름은 대소문자를 가리지 않는다.
func (c *Config) LookupCredential(protocol, host string) (Credential, bool) {
	for server, entry := range c.Hosts {
		u, err := url.Parse(server)
		if err != nil || u.Host == "" {
			continue
		}
		if strings.EqualFold(u.Scheme, protocol) && strings.EqualFold(u.Host, host) && entry.Token != "" {
			return Credential{Server: server, User: entry.User, Token: entry.Token}, true
		}
	}
	return Credential{}, false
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

// ErrHostNotRegistered는 "yona server use"에 등록된 적 없는 호스트를 넘겼을 때 반환된다.
var ErrHostNotRegistered = fmt.Errorf("등록되지 않은 서버입니다 — 먼저 'yona auth login --server <서버>'로 로그인하세요")

// UseHost는 이미 로그인된(토큰이 저장된) 서버로 current host만 전환한다("yona server use") —
// gh CLI의 "gh auth switch"에 대응하되, 토큰은 그대로 재사용하고 재로그인을 요구하지 않는다.
// 등록되지 않은 호스트면 ErrHostNotRegistered를 반환한다.
func (c *Config) UseHost(server string) error {
	if _, ok := c.Hosts[server]; !ok {
		return ErrHostNotRegistered
	}
	c.CurrentHost = server
	return nil
}

// ErrNoHost는 로그인된 서버가 하나도 없을 때 반환된다.
var ErrNoHost = fmt.Errorf("로그인된 yona 서버가 없습니다 — 먼저 'yona auth login'을 실행하세요")

// Environment는 환경 변수의 값이다. 정하지 않았으면 빈 문자열이고, 정했지만 비어 있으면 오류다. 비밀 값이
// 빠진 CI가 저장된 전권 토큰이나 다른 서버로 조용히 넘어가지 않게 한다.
func Environment(name string) (string, error) {
	value, set := os.LookupEnv(name)
	if value = strings.TrimSpace(value); set && value == "" {
		return "", fmt.Errorf("환경 변수 %s의 값이 비어 있습니다. 값을 넣거나 변수를 지우세요", name)
	}
	return value, nil
}

// CleanAddress는 저장할 때처럼 앞뒤 공백과 끝의 슬래시를 뗀 주소다. 남겨 두면 저장된 로그인을 찾지 못한다.
func CleanAddress(address string) string { return strings.TrimRight(strings.TrimSpace(address), "/") }

// ErrBlankAddress는 서버 주소에 슬래시와 공백뿐일 때의 오류다.
var ErrBlankAddress = fmt.Errorf("서버 주소가 비어 있습니다. --server나 %s에 https://yona.example.com 같은 주소를 주세요", ServerEnvVar)

func requireAddress(address string) (string, error) {
	if address = CleanAddress(address); address == "" {
		return "", ErrBlankAddress
	}
	return address, nil
}

// ResolveServer는 명령행 --server 플래그, YONA_HOST 환경변수, 설정 파일의 current_host 순으로
// 사용할 서버 URL을 결정한다.
func ResolveServer(flagServer string) (string, error) {
	if flagServer != "" {
		return requireAddress(flagServer)
	}
	if envServer, err := Environment(ServerEnvVar); err != nil {
		return "", err
	} else if envServer != "" {
		return requireAddress(envServer)
	}
	cfg, err := Load()
	if err != nil {
		return "", err
	}
	if cfg.CurrentHost == "" {
		return "", ErrNoHost
	}
	return cfg.CurrentHost, nil
}

// ResolveToken은 --token 플래그, YONA_TOKEN 환경변수, 설정 파일에 저장된 서버별 토큰 순으로
// 사용할 토큰을 결정한다.
func ResolveToken(flagServer, flagToken string) (server string, token string, err error) {
	if flagToken != "" {
		server, err = ResolveServer(flagServer)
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
		server, err = ResolveServer(flagServer)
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
	if !ok || host.Token == "" {
		return "", "", ErrNoHost
	}
	return server, host.Token, nil
}
