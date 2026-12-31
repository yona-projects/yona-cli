// Package api는 yona 서버(REST API + 일부 레거시 세션 기반 컨트롤러)에 HTTP로 접근하는 얇은
// 클라이언트다. 인증은 yona의 config/ApiTokenAuthenticationFilter.kt가 지원하는
// "Authorization: token <값>" 헤더 방식을 사용한다(대안인 "Yona-Token" 헤더도 필터가 지원하지만,
// GitHub CLI(gh)와 동일한 관례를 따르기 위해 Authorization 헤더를 기본으로 쓴다).
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/yona-projects/yona-cli/internal/textsafe"
	"golang.org/x/net/idna"
)

// apiPrefix는 서버의 외부 REST 공통 접두사다. 모든 REST 경로가 이 아래에 있다(`yona api <path>`
// 원시 호출만 경로를 그대로 보낸다).
const apiPrefix = "/-_-api/v1"

// projectPath는 프로젝트 하위 자원의 기준 경로
// `/-_-api/v1/owners/{owner}/projects/{projectName}`를 만든다. 서버는 번호가 아니라 소유자
// 로그인 ID와 프로젝트 이름으로 프로젝트를 가리키며, 이름에 경로 구분자가 들어가 경로가
// 깨지지 않도록 각 조각을 이스케이프한다.
func projectPath(owner, project string) string {
	return apiPrefix + "/owners/" + url.PathEscape(owner) + "/projects/" + url.PathEscape(project)
}

// Client는 하나의 yona 서버(BaseURL)에 하나의 토큰으로 접근하는 HTTP 클라이언트다.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

// Timeout은 평범한 요청을 기다리는 시간이다. 시험에서 줄인다.
var Timeout = 30 * time.Second

// NewClient는 baseURL 끝의 슬래시를 정리하고 기본 타임아웃을 가진 Client를 만든다.
func NewClient(baseURL, token string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Token:   token,
		HTTP:    &http.Client{Timeout: Timeout, CheckRedirect: checkRedirect},
	}
}

// checkRedirect는 같은 서버 안의 넘김만 따라간다.
//
//   - http.Client는 호스트 이름이 같으면 포트나 방식이 달라도 토큰을 보내고, 하위 도메인에도 보내며, 다른 헤더(`Yona-Token`
//     등)는 모든 호스트에 보낸다. 토큰을 빼고 따라가도 쓸모가 없고, 통합 로그인 화면이 200으로 답하면 그것을 백업 파일로
//     저장하게 된다. 그래서 읽는 요청도 다른 호스트나 포트, https에서 http로는 따라가지 않는다.
//   - http.Client는 301, 302, 303을 만나면 DELETE나 PATCH를 GET으로 바꿔 보낸다. 따라가면 아무것도 바뀌지 않았는데
//     성공으로 보이므로, 바꾸는 요청은 메서드를 그대로 두는 307과 308만 따라간다.
func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return fmt.Errorf("서버가 주소를 열 번 넘게 넘겼습니다")
	}
	first := via[0]
	reading := first.Method == http.MethodGet || first.Method == http.MethodHead
	downgraded := first.URL.Scheme == "https" && req.URL.Scheme != "https"
	if downgraded || !SameHost(req.URL, first.URL) || !sameService(first.URL, req.URL) || !reading && req.Method != first.Method {
		return redirected(req)
	}
	// 표기만 다른 같은 호스트에는 http.Client가 토큰을 빼므로 되돌린다.
	if token := first.Header.Get("Authorization"); token != "" {
		req.Header.Set("Authorization", token)
	}
	return nil
}

// SameHost는 두 주소의 호스트가 같으면 참이다. 대소문자, 끝의 점, 국제화 이름의 표기(`한글.example`과
// `xn--….example`)는 가리지 않는다.
func SameHost(a, b *url.URL) bool { return HostKey(a.Hostname()) == HostKey(b.Hostname()) }

// HostKey는 같은 호스트이면 같은 글자이다. 소문자의 ASCII 표기로 바꾸고 끝의 점을 뗀다.
func HostKey(host string) string {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if ascii, err := idna.Lookup.ToASCII(host); err == nil {
		return ascii
	}
	return host
}

// HostForms는 같은 호스트를 적는 두 방법(`xn--….example`과 `한글.example`)이다. 국제화 이름이 아니면 하나이다. git은 적은
// 그대로 견주므로 둘 다 알려 주어야 한다.
func HostForms(host string) []string {
	ascii := HostKey(host)
	if unicode, err := idna.Lookup.ToUnicode(ascii); err == nil && unicode != ascii {
		return []string{ascii, unicode}
	}
	return []string{ascii}
}

// sameService는 두 주소의 포트가 같거나, 기본 포트의 http에서 기본 포트의 https로 올라가는 것이면 참이다.
func sameService(from, to *url.URL) bool {
	return Port(from) == Port(to) || Port(from) == "80" && Port(to) == "443"
}

// Port는 주소의 포트다. 적지 않았으면 방식의 기본 포트다.
func Port(u *url.URL) string {
	switch {
	case u.Port() != "":
		return u.Port()
	case u.Scheme == "https":
		return "443"
	}
	return "80"
}

// refuseRedirect는 읽는 요청도 넘겨지면 오류로 끝낸다. 로그인이 저장할 주소를 확인할 때 쓴다.
func refuseRedirect(req *http.Request, _ []*http.Request) error { return redirected(req) }

// RedirectError는 따라가지 않은 넘김이다.
type RedirectError struct{ target string }

func (e *RedirectError) Error() string {
	return fmt.Sprintf("서버가 %s(으)로 넘겨 따라가지 않았습니다. 서버의 주소가 바뀌었으면 --server나 로그인한 서버의 주소를 고치세요. 바꾸는 요청이었으면 이미 처리되었을 수 있으니 결과를 확인하세요", e.target)
}

func redirected(req *http.Request) error {
	return &RedirectError{req.URL.Scheme + "://" + textsafe.VisibleName(req.URL.Host) + textsafe.Printable(req.URL.EscapedPath())}
}

// RefusingRedirects는 넘겨지면 오류로 끝나는 Client다.
func (c *Client) RefusingRedirects() *Client {
	return c.with(func(h *http.Client) { h.CheckRedirect = refuseRedirect })
}

// Patient는 끝날 때까지 기다리는 Client다. 백업, 병합, 포크, 이름 바꾸기, 프로젝트 삭제, 파일처럼 서버가 오래 일하는 요청에 쓴다. 도중에 끊으면 서버는
// 계속 하는데 실패로 보인다. 연결하지 못하는 서버는 http.DefaultTransport의 연결 시간 제한이 끊는다.
func (c *Client) Patient() *Client { return c.with(func(h *http.Client) { h.Timeout = 0 }) }

func (c *Client) with(change func(*http.Client)) *Client {
	copied, client := *c, *c.HTTP
	change(&client)
	copied.HTTP = &client
	return &copied
}

// APIError는 서버가 4xx/5xx를 반환했을 때의 오류다. Body에는 서버가 돌려준 원문(대개
// {"message": "..."} 꼴의 JSON, 경우에 따라 HTML 오류 페이지)을 그대로 담고, Error()는 JSON이면
// message만 보여 준다.
type APIError struct {
	Method     string
	Path       string
	StatusCode int
	Body       string
}

func (e *APIError) Error() string {
	body := strings.TrimSpace(e.Body)
	// 서버의 오류 본문은 {"message": "..."} 꼴이다. 사람이 읽을 이유만 보여 준다.
	var parsed struct {
		Message string `json:"message"`
	}
	if json.Unmarshal([]byte(body), &parsed) == nil && parsed.Message != "" {
		body = parsed.Message
	}
	body = textsafe.Printable(body)
	body = shorten(body)
	if body == "" {
		return fmt.Sprintf("%s %s: HTTP %d", e.Method, e.Path, e.StatusCode)
	}
	return fmt.Sprintf("%s %s: HTTP %d: %s", e.Method, e.Path, e.StatusCode, body)
}

func (c *Client) newRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	// 점뿐인 조각은 앞단의 프록시가 정리하면 다른 자원을 가리킨다(`members/..`은 팀 자체가 된다).
	plain, _, _ := strings.Cut(path, "?")
	for _, segment := range strings.Split(plain, "/") {
		name, err := url.PathUnescape(segment)
		if err != nil {
			continue
		}
		for _, part := range strings.FieldsFunc(name, func(r rune) bool { return r == '/' || r == '\\' }) {
			if part == "." || part == ".." {
				return nil, fmt.Errorf("이름에 점(%s)만 쓸 수 없습니다", part)
			}
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return nil, fmt.Errorf("요청을 만들 수 없습니다(%s %s): %w", method, path, err)
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "token "+c.Token)
	}
	return req, nil
}

// RawRequest는 상태 코드와 무관하게 응답 바이트를 그대로 돌려준다(예: yona api 원시 호출,
// 이진 파일 다운로드/업로드, JSON이 아닌 응답을 다루는 관리자 명령). 네트워크 오류만 error로
// 반환하고, 4xx/5xx는 정상적인 *http.Response로 취급한다 — 오류 여부 판단은 호출자의 몫이다.
func (c *Client) RawRequest(ctx context.Context, method, path string, body io.Reader, headers map[string]string) (*http.Response, []byte, error) {
	req, err := c.newRequest(ctx, method, path, body)
	if err != nil {
		return nil, nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	var connected atomic.Bool
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }}))
	resp, err := c.HTTP.Do(req)
	if err != nil {
		err = fmt.Errorf("%s %s 요청 실패: %w", method, path, err)
		if !connected.Load() {
			err = &UnsentError{err}
		}
		return nil, nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp, nil, fmt.Errorf("%s %s 응답을 읽을 수 없습니다: %w", method, path, err)
	}
	return resp, data, nil
}

// UnsentError는 서버에 아무것도 보내지 못한 요청의 오류다. 파일을 읽지 못했거나, 주소가 잘못되었거나, 연결(TLS까지)을 맺지
// 못했다. 서버의 데이터는 그대로이다.
type UnsentError struct{ err error }

func (e *UnsentError) Error() string { return e.err.Error() }
func (e *UnsentError) Unwrap() error { return e.err }

// shorten은 오류에 싣는 응답을 500자까지 줄인다. 앞단의 서버는 긴 HTML로 답하기도 한다.
func shorten(body string) string {
	if runes := []rune(body); len(runes) > 500 {
		return string(runes[:500]) + "..."
	}
	return body
}

// Failed는 성공(2xx)이 아닌 상태다. Location이 없는 3xx는 http.Client가 넘김으로 보지 않고 그대로 돌려주는데, 아무것도 처리되지
// 않은 것이므로 실패로 본다.
func Failed(status int) bool { return status < 200 || status > 299 }

// DoJSON은 JSON 본문(reqBody, nil 가능)을 보내고 JSON 응답을 out에 디코딩한다(out이 nil이면
// 디코딩하지 않음). 2xx가 아닌 응답은 *APIError로 반환한다.
func (c *Client) DoJSON(ctx context.Context, method, path string, reqBody interface{}, out interface{}) error {
	var reader io.Reader
	headers := map[string]string{"Accept": "application/json"}
	if reqBody != nil {
		encoded, err := json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("요청 본문을 직렬화할 수 없습니다: %w", err)
		}
		reader = bytes.NewReader(encoded)
		headers["Content-Type"] = "application/json"
	}

	resp, data, err := c.RawRequest(ctx, method, path, reader, headers)
	if err != nil {
		return err
	}
	if Failed(resp.StatusCode) {
		return &APIError{Method: method, Path: path, StatusCode: resp.StatusCode, Body: string(data)}
	}
	if out == nil {
		// 답을 읽지 않는 요청(삭제)에 서버는 204로 답한다. 앞단의 서버나 다른 서버가 아무것도 하지 않고 답한 200과 가린다
		if resp.StatusCode != http.StatusNoContent {
			return fmt.Errorf("%s %s에 서버가 HTTP %d로 답해 처리되었는지 알 수 없습니다. 서버의 주소와 앞단의 서버를 확인하세요", method, path, resp.StatusCode)
		}
		return nil
	}
	return decode(method, path, data, out)
}

// decode는 성공한 답을 out에 읽는다. 앞단의 서버나 다른 서버가 아무것도 하지 않고 200으로 답한 것을 성공으로 알리지 않도록,
// out이 있는데 비어 있거나 JSON이 아니거나 out의 항목이 하나도 없으면 오류다.
func decode(method, path string, data []byte, out interface{}) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return fmt.Errorf("%s %s 응답이 비어 있어 처리되었는지 알 수 없습니다. 서버의 주소와 앞단의 서버를 확인하세요", method, path)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s %s 응답 JSON을 해석할 수 없습니다: %w", method, path, err)
	}
	var keys map[string]json.RawMessage
	if known := FieldNames(reflect.TypeOf(out)); len(known) > 0 && json.Unmarshal(data, &keys) == nil {
		if !slices.ContainsFunc(known, func(name string) bool { _, ok := keys[name]; return ok }) {
			return fmt.Errorf("%s %s 응답에 있어야 할 항목이 없어 처리되었는지 알 수 없습니다. 서버의 주소와 앞단의 서버를 확인하세요", method, path)
		}
	}
	return nil
}

// FieldNames는 구조체가 읽는 JSON 항목의 이름이다. 구조체가 아니면 비어 있다.
func FieldNames(t reflect.Type) []string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}
	var names []string
	for i := range t.NumField() {
		field := t.Field(i)
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		switch {
		case name == "-":
		case field.Anonymous && name == "":
			names = append(names, FieldNames(field.Type)...)
		case name != "":
			names = append(names, name)
		}
	}
	return names
}

// DownloadRaw는 GET 요청의 원문 바이트를 그대로 반환한다(예: 사이트 백업 export). 넘겨지는 주소는 따라가지 않는다. 같은
// 호스트의 로그인 화면도 200으로 답하므로 따라가면 그것을 파일로 저장한다.
func (c *Client) DownloadRaw(ctx context.Context, path string) ([]byte, error) {
	resp, data, err := c.Patient().RefusingRedirects().RawRequest(ctx, http.MethodGet, path, nil, nil)
	if err != nil {
		return nil, err
	}
	if Failed(resp.StatusCode) {
		return nil, &APIError{Method: http.MethodGet, Path: path, StatusCode: resp.StatusCode, Body: string(data)}
	}
	return data, nil
}

// UploadMultipart는 multipart/form-data로 파일 하나를 업로드한다(응답 본문은 해석하지 않는다).
func (c *Client) UploadMultipart(ctx context.Context, path, fieldName, fileName string, content io.Reader) ([]byte, error) {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile(fieldName, fileName)
	if err != nil {
		return nil, fmt.Errorf("multipart 폼을 만들 수 없습니다: %w", err)
	}
	if _, err := io.Copy(part, content); err != nil {
		return nil, &UnsentError{fmt.Errorf("업로드할 파일을 읽을 수 없습니다: %w", err)}
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("multipart 폼을 마무리할 수 없습니다: %w", err)
	}

	headers := map[string]string{"Content-Type": writer.FormDataContentType(), "Accept": "application/json"}
	resp, data, err := c.Patient().RawRequest(ctx, http.MethodPost, path, &buf, headers)
	if err != nil {
		return nil, err
	}
	if Failed(resp.StatusCode) {
		return data, &APIError{Method: http.MethodPost, Path: path, StatusCode: resp.StatusCode, Body: string(data)}
	}
	return data, nil
}

// UploadMultipartJSON은 UploadMultipart로 올린 뒤 JSON 응답을 out에 디코딩한다.
func (c *Client) UploadMultipartJSON(ctx context.Context, path, fieldName, fileName string, content io.Reader, out interface{}) error {
	data, err := c.UploadMultipart(ctx, path, fieldName, fileName, content)
	if err != nil {
		return err
	}
	return decode(http.MethodPost, path, data, out)
}
