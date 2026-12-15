package cwmp

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// CWMP 会话 cookie 要带 HttpOnly（浏览器 JS 不该读到）；Secure 只在 TLS 上加
// —— 多数 CPE 走裸 HTTP，写死 Secure 可能被严格的设备丢掉。
func TestSessionCookieFlags(t *testing.T) {
	srv, _, _ := newTestServer(t, Config{
		SessionTimeout: time.Minute,
		LockWait:       time.Second,
		MaxBodyBytes:   1 << 20,
	})

	post := func(useTLS bool) *http.Cookie {
		req := httptest.NewRequest(http.MethodPost, "/acs", strings.NewReader(sampleInform))
		req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
		req.RemoteAddr = "192.168.50.22:12345"
		req.Header.Set("User-Agent", "HW_WAP_CWMP_V02")
		if useTLS {
			req.TLS = &tls.ConnectionState{}
		}
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("Inform 应回 200，得到 %d：%s", w.Code, w.Body.String())
		}
		for _, c := range w.Result().Cookies() {
			if c.Name == sessionCookieName {
				return c
			}
		}
		t.Fatal("Inform 响应里没下发 session cookie")
		return nil
	}

	plain := post(false)
	if !plain.HttpOnly {
		t.Error("session cookie 应带 HttpOnly")
	}
	if plain.Secure {
		t.Error("裸 HTTP 不应带 Secure（否则部分 CPE 会丢 cookie）")
	}

	withTLS := post(true)
	if !withTLS.HttpOnly || !withTLS.Secure {
		t.Errorf("HTTPS 下应同时带 HttpOnly 与 Secure：HttpOnly=%v Secure=%v", withTLS.HttpOnly, withTLS.Secure)
	}
}
