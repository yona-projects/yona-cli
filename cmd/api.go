package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yona-projects/yona-cli/internal/api"
	"github.com/yona-projects/yona-cli/internal/config"
)

// yona-wiki P3-02 Step10 — gh api와 동일한 컨셉의 저수준 원시 HTTP 호출 명령. 아직 CLI가 감싸지
// 않은 엔드포인트를 스크립팅/디버깅 용도로 직접 두드릴 수 있게 한다.
func newAPICmd(ctx *cmdContext) *cobra.Command {
	var method string
	var fields []string
	var headers []string
	var inputFile string

	cmd := &cobra.Command{
		Use:   "api <path>",
		Short: "yona 서버 REST API를 원시 HTTP 요청으로 직접 호출한다 (디버깅/스크립팅용)",
		Long: "gh api와 동일한 컨셉이다. 경로는 앞에 /를 붙인다. 예:\n" +
			`  yona api /-_-api/v1/owners/acme/projects` + "\n" +
			`  yona api -X PATCH -f title=hello -f body=world /-_-api/v1/owners/acme/projects/widgets/issues/1`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := args[0]
			if gitBashPath.MatchString(path) {
				return fmt.Errorf("경로가 Windows의 경로로 바뀌었습니다(%s). Git Bash이면 앞에 MSYS_NO_PATHCONV=1을 붙이거나, https://로 시작하는 서버의 전체 주소를 주세요", path)
			}
			if full, err := url.Parse(path); err == nil && full.Host != "" && (full.Scheme == "http" || full.Scheme == "https") {
				server, err := config.ResolveServer(*ctx.server)
				if err != nil {
					return err
				}
				if path, err = pathOnServer(full, server); err != nil {
					return err
				}
			}
			if !strings.HasPrefix(path, "/") {
				path = "/" + path
			}

			client, err := ctx.newClient()
			if err != nil {
				return err
			}

			reqHeaders := map[string]string{}
			for _, h := range headers {
				k, v, ok := strings.Cut(h, ":")
				if !ok || strings.TrimSpace(k) == "" {
					return fmt.Errorf(`--header 값은 "Key: Value" 형식이어야 합니다 (입력값: %q)`, h)
				}
				name := http.CanonicalHeaderKey(strings.TrimSpace(k))
				if _, given := reqHeaders[name]; given {
					return fmt.Errorf("--header %s을(를) 두 번 주었습니다. 값이 여럿이면 한 줄에 적으세요", name)
				}
				reqHeaders[name] = strings.TrimSpace(v)
			}

			body, err := buildAPIRequestBody(fields, inputFile, cmd)
			if err != nil {
				return err
			}
			if body != nil {
				if _, ok := reqHeaders["Content-Type"]; !ok {
					reqHeaders["Content-Type"] = "application/json"
				}
			}

			method = strings.ToUpper(method)
			if method == "" {
				method = http.MethodGet
				if body != nil {
					method = http.MethodPost
				}
			}
			if body != nil && (method == http.MethodGet || method == http.MethodHead) {
				return fmt.Errorf("%s 요청은 본문을 보내지 않습니다. --field나 --input을 빼거나 -X로 다른 메서드를 주세요", method)
			}
			client = client.Patient()
			if method == http.MethodGet || method == http.MethodHead {
				// 같은 호스트의 로그인 화면도 200으로 답한다. 따라가면 그것을 결과로 보이고 성공으로 끝난다
				client = client.RefusingRedirects()
			}
			name, query, asked := strings.Cut(path, "?")
			if path = encodeRest(name); asked {
				path += "?" + encodeRest(query)
			}
			resp, data, err := client.RawRequest(cmd.Context(), method, path, body, reqHeaders)
			if err != nil {
				return err
			}

			if err := writeRaw(cmd, data); err != nil {
				return err
			}
			if api.Failed(resp.StatusCode) {
				return fmt.Errorf("HTTP %d", resp.StatusCode)
			}
			return nil
		},
	}

	cmd.Flags().StringVarP(&method, "method", "X", "", "HTTP 메서드 (생략 시 --field나 --input이 있으면 POST, 없으면 GET)")
	cmd.Flags().StringArrayVarP(&fields, "field", "f", nil, `JSON 요청 본문 필드, "key=value" 형식 (여러 번 지정 가능. 값은 언제나 문자열이다. 참, 거짓이나 숫자는 --input으로 보낸다)`)
	cmd.Flags().StringArrayVarP(&headers, "header", "H", nil, `추가 HTTP 헤더, "Key: Value" 형식 (이름마다 한 번씩 여러 번 지정 가능)`)
	cmd.Flags().StringVar(&inputFile, "input", "", `요청 본문을 파일에서 그대로 읽는다("-"는 표준입력). --field와 함께 쓸 수 없다`)
	return cmd
}

func isHex(c byte) bool { return strings.IndexByte("0123456789abcdefABCDEF", c) >= 0 }

// encodeRest는 서버(Tomcat)가 주소에서 받지 않는 글자와 #, 뒤에 16진수가 없는 %를 %로 적는다. 이미 %로 적은 글자와 구분 기호는
// 그대로 둔다.
func encodeRest(query string) string {
	var b strings.Builder
	for i := 0; i < len(query); i++ {
		c := query[i]
		escaped := c == '%' && i+2 < len(query) && isHex(query[i+1]) && isHex(query[i+2])
		if !escaped && (c <= ' ' || c >= 0x7f || strings.IndexByte("%#\"<>[]\\^`{|}", c) >= 0) {
			fmt.Fprintf(&b, "%%%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func buildAPIRequestBody(fields []string, inputFile string, cmd *cobra.Command) (io.Reader, error) {
	if inputFile != "" && len(fields) > 0 {
		return nil, fmt.Errorf("--input과 --field는 함께 쓸 수 없습니다")
	}
	if inputFile != "" {
		if inputFile == "-" {
			data, err := io.ReadAll(cmd.InOrStdin())
			if err != nil {
				return nil, fmt.Errorf("표준입력을 읽을 수 없습니다: %w", err)
			}
			return bytes.NewReader(data), nil
		}
		data, err := os.ReadFile(inputFile)
		if err != nil {
			return nil, fmt.Errorf("입력 파일을 읽을 수 없습니다(%s): %w", inputFile, err)
		}
		return bytes.NewReader(data), nil
	}
	if len(fields) == 0 {
		return nil, nil
	}

	obj := map[string]string{}
	for _, f := range fields {
		k, v, ok := strings.Cut(f, "=")
		if !ok || strings.TrimSpace(k) == "" {
			return nil, fmt.Errorf(`--field 값은 "key=value" 형식이어야 합니다 (입력값: %q)`, f)
		}
		if _, repeated := obj[k]; repeated {
			return nil, fmt.Errorf("--field %s을(를) 두 번 주었습니다. 목록은 --input으로 보내세요", k)
		}
		obj[k] = v
	}
	encoded, err := json.Marshal(obj)
	if err != nil {
		return nil, fmt.Errorf("--field 값을 JSON으로 만들 수 없습니다: %w", err)
	}
	return bytes.NewReader(encoded), nil
}

// gitBashPath는 Git Bash가 `/`로 시작하는 인자를 바꾼 Windows의 경로이다(`C:/Program Files/Git/...`).
var gitBashPath = regexp.MustCompile(`^[A-Za-z]:[/\\]`)

// pathOnServer는 full이 server의 주소이면 서버의 하위 경로를 뺀 나머지이다. 주소의 표기가 달라도 같은 서버이면 된다.
func pathOnServer(full *url.URL, server string) (string, error) {
	path := full.EscapedPath()
	if full.RawQuery != "" {
		path += "?" + full.RawQuery
	}
	base, err := url.Parse(server)
	if err == nil && config.CleanAddress(full.Scheme+"://"+full.Host) == base.Scheme+"://"+base.Host {
		root := strings.TrimSuffix(base.EscapedPath(), "/")
		if full.EscapedPath() == root {
			return "/" + strings.TrimPrefix(path, root), nil
		}
		if rest, inside := strings.CutPrefix(path, root+"/"); inside {
			return "/" + rest, nil
		}
	}
	return "", fmt.Errorf("%s://%s은(는) 지금 서버(%s)의 주소가 아닙니다. 다른 서버이면 --server로 정하거나 /-_-api/v1/user 같은 경로만 주세요", full.Scheme, full.Host, server)
}
