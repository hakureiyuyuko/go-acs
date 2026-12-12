package cwmp

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// 同一个网关后面多台同型号光猫：源 IP 和 UA 完全相同，Inform 时都还没有 cookie。
// 会话必须按设备身份分开，否则两台设备的任务/响应会串在一起。
func TestAcquireInformSeparatesSameIPUA(t *testing.T) {
	m := newSessionManager(time.Minute)
	mk := func(port, ua string) *http.Request {
		r := httptest.NewRequest("POST", "/acs", nil)
		r.RemoteAddr = "192.168.50.1:" + port
		r.Header.Set("User-Agent", ua)
		return r
	}
	a := m.acquireInform(mk("1111", "HW_WAP_CWMP_V02"), "00259E|V271-20|48575443C53350B0")
	b := m.acquireInform(mk("2222", "HW_WAP_CWMP_V02"), "00259E|HN8546X6N|48575443DB90DEAF")
	if a == b {
		t.Fatal("两台设备复用了同一个会话")
	}
	if a.Key == b.Key {
		t.Fatalf("会话 key 不该相同：%q", a.Key)
	}
	// 同一台设备（即使换了连接端口）再次 Inform 应复用旧会话
	c := m.acquireInform(mk("3333", "HW_WAP_CWMP_V02"), "00259E|V271-20|48575443C53350B0")
	if c != a {
		t.Error("同一设备再次 Inform 应复用同一会话")
	}
}
