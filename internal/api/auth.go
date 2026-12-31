package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/yona-projects/yona-cli/internal/textsafe"
)

// 기기 인증(Device Flow, RFC 8628) 경로다. 서버는 토큰 없이 이 두 경로를 받는다.
const (
	deviceCodePath  = "/-_-api/v1/oauth/device/code"
	deviceTokenPath = "/-_-api/v1/oauth/token"
	deviceGrantType = "urn:ietf:params:oauth:grant-type:device_code"
)

// ErrDeviceAccessDenied는 사용자가 웹에서 승인을 거절했거나 서버가 토큰을 만들 수 없을 때(사용자당 토큰 개수 한도 등) 돌려준다.
var ErrDeviceAccessDenied = errors.New("승인이 거절되었습니다")

// ErrDeviceExpired는 사용자가 승인하기 전에 기기 코드가 만료되었을 때 돌려준다.
var ErrDeviceExpired = errors.New("기기 코드가 만료되었습니다 — 'yona auth login'을 다시 실행하세요")

// DeviceCode는 POST /oauth/device/code의 응답이다. DeviceCode는 CLI만 알고(토큰 교환에 쓴다),
// UserCode는 사용자가 웹 화면(VerificationURI)에서 입력한다. VerificationURIComplete에는 코드가 이미 채워져 있다.
type DeviceCode struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

// DeviceToken은 승인된 뒤 POST /oauth/token이 주는 개인용 API 토큰이다. Scope는 공백으로 이은 범위다.
type DeviceToken struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	Scope       string `json:"scope"`
}

// deviceError는 기기 인증 경로가 400에 담아 주는 RFC 8628 오류다.
type deviceError struct {
	Code        string `json:"error"`
	Description string `json:"error_description"`
}

// postDeviceForm은 토큰 없이 폼을 보내고 응답 본문과 상태 코드를 돌려준다.
func postDeviceForm(ctx context.Context, baseURL, path string, form url.Values) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(baseURL, "/")+path, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, nil, fmt.Errorf("요청을 만들 수 없습니다(POST %s): %w", path, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: Timeout, CheckRedirect: refuseRedirect}).Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("POST %s 요청 실패: %w", path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("POST %s 응답을 읽을 수 없습니다: %w", path, err)
	}
	return resp.StatusCode, data, nil
}

// RequestDeviceCode는 로그인을 시작한다. clientName은 승인 화면과 토큰 이름에 쓰이는 기기 이름(비워도 된다),
// scope는 공백으로 이은 범위다(비우면 서버가 사이트 관리자 범위를 뺀 모든 일반 범위를 요청한 것으로 본다).
func RequestDeviceCode(ctx context.Context, baseURL, clientName, scope string) (*DeviceCode, error) {
	form := url.Values{}
	if clientName != "" {
		form.Set("client_name", clientName)
	}
	if scope != "" {
		form.Set("scope", scope)
	}
	status, data, err := postDeviceForm(ctx, baseURL, deviceCodePath, form)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, describeDeviceError(deviceCodePath, status, data)
	}
	var out DeviceCode
	if err := json.Unmarshal(data, &out); err != nil || out.DeviceCode == "" {
		return nil, fmt.Errorf("기기 코드 응답을 해석할 수 없습니다: %s", textsafe.Printable(strings.TrimSpace(string(data))))
	}
	return &out, nil
}

// describeDeviceError는 기기 인증 경로의 실패 응답을 사람이 읽을 오류로 바꾼다.
func describeDeviceError(path string, status int, data []byte) error {
	var e deviceError
	if json.Unmarshal(data, &e) == nil && e.Code != "" && e.Description == "" {
		return fmt.Errorf("POST %s: HTTP %d: %s", path, status, textsafe.Printable(e.Code))
	}
	if e.Code != "" {
		return fmt.Errorf("POST %s: %s: %s", path, textsafe.Printable(e.Code), textsafe.Printable(e.Description))
	}
	return fmt.Errorf("POST %s: HTTP %d: %s", path, status, shorten(textsafe.Printable(strings.TrimSpace(string(data)))))
}

// maybeIssued는 토큰을 만든 답을 받지 못했을 수 있을 때의 안내다.
const maybeIssued = "토큰은 이미 발급되었을 수 있습니다. 'yona auth login'을 다시 실행하고, 쓰지 않는 토큰은 사용자 설정에서 지우세요"

// PollDeviceToken은 사용자가 승인할 때까지 기기 코드를 토큰으로 바꿔 보며 기다린다(RFC 8628 3.5).
// 서버가 알려 준 간격(code.Interval, 기본 5초)마다 부르고, slow_down을 받으면 간격을 5초 늘린다.
// 거절은 ErrDeviceAccessDenied, 만료는 ErrDeviceExpired다. 기다린 시간이 ExpiresIn을 넘기거나 ctx가 끝나도 멈춘다. 연결이 끊긴 것은 만료될 때까지 다시 시도한다.
// 실패하기만 하다가 만료되면 마지막 까닭을 함께 돌려주고, 처음 다시 물을 때 onRetry로 한 번 알린다(nil이면 알리지 않는다).
// sleep은 대기를 바꿔 끼우는 자리다(nil이면 time.Sleep).
func PollDeviceToken(ctx context.Context, baseURL string, code *DeviceCode, sleep func(time.Duration), onRetry func(error)) (*DeviceToken, error) {
	if sleep == nil {
		sleep = time.Sleep
	}
	interval := time.Duration(code.Interval) * time.Second
	if interval <= 0 {
		interval = 5 * time.Second
	}
	limit := time.Duration(code.ExpiresIn) * time.Second
	start := time.Now()
	var waited time.Duration
	var failure error // 앞의 요청이 답을 받지 못한 까닭. 서버는 토큰을 만들었을 수 있다.
	expired := func() error {
		if failure == nil {
			return ErrDeviceExpired
		}
		return fmt.Errorf("%w. 서버에서 답을 받지 못했습니다(%w). %s", ErrDeviceExpired, failure, maybeIssued)
	}
	for {
		if limit > 0 {
			// 기다린 시간뿐 아니라 요청에 걸린 시간도 센다.
			remaining := limit - max(waited, time.Since(start))
			if remaining <= 0 {
				return nil, expired()
			}
			interval = min(interval, remaining)
		}
		sleep(interval)
		waited += interval
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		status, data, err := postDeviceForm(ctx, baseURL, deviceTokenPath, url.Values{"grant_type": {deviceGrantType}, "device_code": {code.DeviceCode}})
		var e deviceError
		if err == nil {
			_ = json.Unmarshal(data, &e)
		}
		// 이때의 `error`는 기기 인증의 코드가 아니라 `Internal Server Error` 같은 글일 수 있으므로 상태만 본다.
		if err != nil || status >= 500 || status == http.StatusTooManyRequests || status == http.StatusRequestTimeout {
			// 연결이 잠깐 끊기거나 앞단의 서버가 502나 429로 답해도 코드는 그대로 쓸 수 있다. 만료될 때까지 간격을 늘려 다시 묻는다.
			var refused *RedirectError
			if err != nil && (ctx.Err() != nil || errors.As(err, &refused)) {
				return nil, err
			}
			if err == nil {
				err = describeDeviceError(deviceTokenPath, status, data)
			}
			if limit <= 0 {
				return nil, err
			}
			if onRetry != nil {
				onRetry(err)
				onRetry = nil
			}
			failure = err
			interval += 5 * time.Second
			continue
		}
		if status == http.StatusOK {
			var out DeviceToken
			if err := json.Unmarshal(data, &out); err != nil || out.AccessToken == "" {
				return nil, fmt.Errorf("토큰 응답을 해석할 수 없습니다: %s", textsafe.Printable(strings.TrimSpace(string(data))))
			}
			return &out, nil
		}
		switch e.Code {
		case "authorization_pending": // 아직 승인되지 않았으므로 앞에서 잃은 답에도 토큰은 없었다
			failure = nil
		case "slow_down":
			failure = nil
			interval += 5 * time.Second
		case "access_denied":
			// 사용자가 거절했을 때와 서버가 토큰을 만들 수 없을 때(개수 한도 등)가 같은 오류이므로 이유를 함께 보인다.
			if e.Description != "" {
				return nil, fmt.Errorf("%w (%s)", ErrDeviceAccessDenied, textsafe.OneLine(e.Description))
			}
			return nil, ErrDeviceAccessDenied
		case "expired_token":
			return nil, expired()
		default:
			err := describeDeviceError(deviceTokenPath, status, data)
			if failure != nil && e.Code == "invalid_grant" {
				return nil, fmt.Errorf("토큰을 받는 동안 연결이 끊겼습니다. %s: %w", maybeIssued, err)
			}
			return nil, err
		}
	}
}

// CurrentUser는 GET /user의 응답이다. 토큰 주인의 로그인 ID와 토큰이 가진 범위를 알려 준다.
type CurrentUser struct {
	LoginID   string   `json:"loginId"`
	Name      string   `json:"name"`
	Email     string   `json:"email"`
	SiteAdmin bool     `json:"siteAdmin"`
	Scopes    []string `json:"scopes"`
}

// GetCurrentUser는 GET /-_-api/v1/user를 호출해 토큰 주인이 누구인지 확인한다. Git HTTP 인증은
// 사용자 이름이 토큰 주인의 로그인 ID와 같아야 하므로 로그인 직후 이 값을 알아 두어야 한다.
func (c *Client) GetCurrentUser(ctx context.Context) (*CurrentUser, error) {
	var out CurrentUser
	if err := c.DoJSON(ctx, http.MethodGet, "/-_-api/v1/user", nil, &out); err != nil {
		return nil, err
	}
	if out.LoginID == "" {
		return nil, fmt.Errorf("서버가 토큰 주인을 알려 주지 않았습니다. Yona 서버의 주소가 맞는지 확인하세요")
	}
	return &out, nil
}
