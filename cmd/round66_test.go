package cmd

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 서버는 요청한 범위를 하나도 줄 수 없으면 빈 범위를 답한다. 그때도 알려야 한다. 범위를 답하지 않으면 요청한 대로 받은 것이다.
func TestLogin_TellsWhenNoScopeIsGranted(t *testing.T) {
	for scope, told := range map[string]bool{`,"scope":""`: true, "": false} {
		isolateConfigDir(t)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case strings.HasSuffix(r.URL.Path, "/code"):
				w.Write([]byte(`{"device_code":"d","user_code":"U","verification_uri":"http://h/x","verification_uri_complete":"http://h/x","expires_in":60,"interval":1}`))
			case r.Method == http.MethodPost:
				w.Write([]byte(`{"access_token":"abcdefgh1","token_type":"bearer"` + scope + `}`))
			default:
				w.Write([]byte(`{"loginId":"u"}`))
			}
		}))
		_, errOut, err := runCLISplit(t, "auth", "login", "--server", server.URL, "--scopes", "site_admin")
		server.Close()
		require.NoError(t, err)
		assert.Equal(t, told, strings.Contains(errOut, "받지 못한"), "%q: %s", scope, errOut)
	}
}

func TestErrors_MaskOAuthTokens(t *testing.T) {
	isolateConfigDir(t)
	for _, token := range []string{"yona_oat_ab-SECRET", "yona_ort_ab-SECRET", "yona_pat_SECRET"} {
		_, err := runCLI(t, "", "issue", "view", token, "-R", "a/b")
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "SECRET")
	}
}

func TestAPI_SendsHostHeader(t *testing.T) {
	isolateConfigDir(t)
	var host string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { host = r.Host; w.Write([]byte("{}")) }))
	defer server.Close()
	_, err := runCLI(t, "", "api", "/x", "-H", "host: yona.example.com", "--server", server.URL, "--token", "t")
	require.NoError(t, err)
	assert.Equal(t, "yona.example.com", host)
}
