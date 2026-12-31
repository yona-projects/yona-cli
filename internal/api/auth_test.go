package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRequestDeviceCode_PostsFormAndDecodes(t *testing.T) {
	var gotPath, gotType, gotName, gotScope, gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotType, gotAuth = r.URL.Path, r.Header.Get("Content-Type"), r.Header.Get("Authorization")
		_ = r.ParseForm()
		gotName, gotScope = r.PostForm.Get("client_name"), r.PostForm.Get("scope")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"device_code":"dev123","user_code":"BCDF-GHJK","verification_uri":"https://y/users/device","verification_uri_complete":"https://y/users/device?user_code=BCDF-GHJK","expires_in":900,"interval":5}`))
	}))
	defer server.Close()

	code, err := RequestDeviceCode(context.Background(), server.URL, "yona-cli on laptop", "repo read:org")

	require.NoError(t, err)
	assert.Equal(t, "/-_-api/v1/oauth/device/code", gotPath)
	assert.Equal(t, "application/x-www-form-urlencoded", gotType)
	assert.Equal(t, "yona-cli on laptop", gotName)
	assert.Equal(t, "repo read:org", gotScope)
	assert.Empty(t, gotAuth, "기기 코드 요청은 토큰 없이 보낸다")
	assert.Equal(t, "dev123", code.DeviceCode)
	assert.Equal(t, "BCDF-GHJK", code.UserCode)
	assert.Equal(t, "https://y/users/device?user_code=BCDF-GHJK", code.VerificationURIComplete)
	assert.Equal(t, 900, code.ExpiresIn)
	assert.Equal(t, 5, code.Interval)
}

func TestRequestDeviceCode_ServerErrorIsReported(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_scope","error_description":"unknown scope"}`))
	}))
	defer server.Close()

	_, err := RequestDeviceCode(context.Background(), server.URL, "", "nothing")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid_scope")
}

// 서버가 pending → slow_down → 승인 순서로 답하면 간격을 늘려 가며 기다린 끝에 토큰을 돌려준다.
func TestPollDeviceToken_WaitsThroughPendingAndSlowDown(t *testing.T) {
	var calls int32
	var gotGrant, gotDevice string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		gotGrant, gotDevice = r.PostForm.Get("grant_type"), r.PostForm.Get("device_code")
		w.Header().Set("Content-Type", "application/json")
		switch atomic.AddInt32(&calls, 1) {
		case 1:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"authorization_pending"}`))
		case 2:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"slow_down"}`))
		default:
			_, _ = w.Write([]byte(`{"access_token":"yona_pat_abc","token_type":"bearer","scope":"repo read:org"}`))
		}
	}))
	defer server.Close()

	var sleeps []time.Duration
	token, err := PollDeviceToken(context.Background(), server.URL, &DeviceCode{DeviceCode: "dev123", ExpiresIn: 900, Interval: 5}, func(d time.Duration) { sleeps = append(sleeps, d) }, nil)

	require.NoError(t, err)
	assert.Equal(t, "urn:ietf:params:oauth:grant-type:device_code", gotGrant)
	assert.Equal(t, "dev123", gotDevice)
	assert.Equal(t, "yona_pat_abc", token.AccessToken)
	assert.Equal(t, "repo read:org", token.Scope)
	assert.Equal(t, []time.Duration{5 * time.Second, 5 * time.Second, 10 * time.Second}, sleeps, "첫 호출 전 간격, pending 뒤 간격, slow_down 뒤에는 5초 늘린 간격")
}

func TestPollDeviceToken_DeniedAndExpiredAreDistinctErrors(t *testing.T) {
	for _, tc := range []struct {
		code string
		want error
	}{{"access_denied", ErrDeviceAccessDenied}, {"expired_token", ErrDeviceExpired}} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"` + tc.code + `"}`))
		}))
		_, err := PollDeviceToken(context.Background(), server.URL, &DeviceCode{DeviceCode: "d", ExpiresIn: 900, Interval: 1}, func(time.Duration) {}, nil)
		server.Close()
		assert.ErrorIs(t, err, tc.want, tc.code)
	}
}

func TestPollDeviceToken_StopsWhenContextIsCancelled(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"authorization_pending"}`))
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := PollDeviceToken(ctx, server.URL, &DeviceCode{DeviceCode: "d", ExpiresIn: 900, Interval: 1}, func(time.Duration) {}, nil)

	assert.ErrorIs(t, err, context.Canceled)
}

func TestGetCurrentUser_CallsUserEndpointWithToken(t *testing.T) {
	var gotPath, gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"loginId":"jiho","name":"Ji-ho","email":"j@example.com","siteAdmin":true,"scopes":["repo"]}`))
	}))
	defer server.Close()

	user, err := NewClient(server.URL, "yona_pat_abc").GetCurrentUser(context.Background())

	require.NoError(t, err)
	assert.Equal(t, "/-_-api/v1/user", gotPath)
	assert.Equal(t, "token yona_pat_abc", gotAuth)
	assert.Equal(t, "jiho", user.LoginID)
	assert.True(t, user.SiteAdmin)
	assert.Equal(t, []string{"repo"}, user.Scopes)
}

// 앞단의 서버가 잠깐 거절해도 코드는 그대로 쓸 수 있다.
func TestPollDeviceToken_RetriesTemporaryRefusal(t *testing.T) {
	replies := []int{http.StatusTooManyRequests, http.StatusRequestTimeout, http.StatusInternalServerError}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if len(replies) > 0 {
			w.WriteHeader(replies[0])
			_, _ = w.Write([]byte(`{"status":500,"error":"Internal Server Error"}`))
			replies = replies[1:]
			return
		}
		_, _ = w.Write([]byte(`{"access_token":"tok"}`))
	}))
	defer server.Close()
	token, err := PollDeviceToken(context.Background(), server.URL, &DeviceCode{DeviceCode: "d", Interval: 1, ExpiresIn: 900}, func(time.Duration) {}, nil)
	if assert.NoError(t, err) {
		assert.Equal(t, "tok", token.AccessToken)
	}
}

// 응답이 오래 걸려도 코드가 만료된 뒤까지 기다리지 않는다.
func TestPollDeviceToken_CountsRequestTimeTowardExpiry(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(300 * time.Millisecond)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer server.Close()
	start := time.Now()
	_, err := PollDeviceToken(context.Background(), server.URL, &DeviceCode{DeviceCode: "d", Interval: 1, ExpiresIn: 2}, nil, nil)
	assert.ErrorIs(t, err, ErrDeviceExpired)
	assert.Less(t, time.Since(start), 3*time.Second)
}

// 만료될 때까지 실패하기만 했으면 그 까닭도 알리고, 처음 다시 물을 때 한 번 알린다.
func TestPollDeviceToken_ReportsWhyItKeptFailing(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }))
	defer server.Close()
	var notices []error
	_, err := PollDeviceToken(context.Background(), server.URL, &DeviceCode{DeviceCode: "d", Interval: 1, ExpiresIn: 60}, func(time.Duration) {}, func(err error) { notices = append(notices, err) })
	assert.ErrorIs(t, err, ErrDeviceExpired)
	assert.ErrorContains(t, err, "HTTP 500")
	assert.ErrorContains(t, err, "이미 발급되었을 수")
	if assert.Len(t, notices, 1) {
		assert.ErrorContains(t, notices[0], "HTTP 500")
	}
}

// 서버가 아직 승인되지 않았다고 답했으면 토큰은 발급되지 않은 것이다.
func TestPollDeviceToken_ForgetsFailureAfterAnswer(t *testing.T) {
	polls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if polls++; polls == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"authorization_pending"}`))
	}))
	defer server.Close()
	_, err := PollDeviceToken(context.Background(), server.URL, &DeviceCode{DeviceCode: "d", Interval: 5, ExpiresIn: 60}, func(time.Duration) {}, nil)
	assert.Equal(t, ErrDeviceExpired, err)
}

func TestDeviceErrors_AreShort(t *testing.T) {
	err := describeDeviceError("/x", 502, []byte(strings.Repeat("가", 5000)))
	assert.Less(t, len([]rune(err.Error())), 700)
	assert.ErrorContains(t, err, "HTTP 502")
}

// 다른 서버의 긴 화면을 그대로 싣지 않고, 토큰이 들어 있을 수 있는 답은 싣지 않는다.
func TestDeviceLogin_DoesNotPrintUnexpectedBodies(t *testing.T) {
	page := "<html>" + strings.Repeat("가", 5000) + "SECRET"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(page)) }))
	defer server.Close()
	_, err := RequestDeviceCode(context.Background(), server.URL, "c", "")
	if assert.Error(t, err) {
		assert.Less(t, len([]rune(err.Error())), 700)
	}
	page = `{"accessToken":"SECRET"}`
	_, err = PollDeviceToken(context.Background(), server.URL, &DeviceCode{DeviceCode: "d", Interval: 1, ExpiresIn: 60}, func(time.Duration) {}, nil)
	if assert.Error(t, err) {
		assert.NotContains(t, err.Error(), "SECRET")
	}
}
