package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/hakureiyuyuko/go-acs/internal/store"
)

// 一条 IP_Routed 的 WAN 连接（字段和真机 HN8145X6N 一致），外加一条 PPPoE 的。
func wanTestParams() []store.Param {
	ip := "InternetGatewayDevice.WANDevice.1.WANConnectionDevice.1.WANIPConnection.1."
	ppp := "InternetGatewayDevice.WANDevice.1.WANConnectionDevice.2.WANPPPConnection.1."
	mk := func(name, val, typ string, w bool) store.Param {
		return store.Param{Name: name, Value: val, ValueType: typ, Writable: w}
	}
	return []store.Param{
		mk(ip+"Enable", "1", "boolean", true),
		mk(ip+"Name", "1_INTERNET_R_VID_", "string", true),
		mk(ip+"X_HW_VLAN", "0", "unsignedInt", true),
		mk(ip+"ConnectionType", "IP_Routed", "string", true),
		mk(ip+"PossibleConnectionTypes", "IP_Routed,IP_Bridged", "string", false),
		mk(ip+"AddressingType", "DHCP", "string", true),
		mk(ip+"NATEnabled", "1", "boolean", true),
		mk(ip+"ExternalIPAddress", "192.168.50.21", "string", false), // 只读：不该出现在可下发表单里
		mk(ip+"SubnetMask", "255.255.252.0", "string", true),
		mk(ip+"DefaultGateway", "192.168.50.1", "string", true),
		mk(ip+"DNSServers", "192.168.50.1", "string", true),
		mk(ip+"MaxMTUSize", "1500", "unsignedInt", true),
		mk(ip+"X_HW_SERVICELIST", "INTERNET", "string", true),
		mk(ip+"X_HW_LANBIND.Lan1Enable", "0", "unsignedInt", true),
		mk(ip+"X_HW_LANBIND.SSID1Enable", "1", "unsignedInt", true),
		mk(ip+"X_HW_LANBIND.SSID5Enable", "1", "unsignedInt", true),

		mk(ppp+"Enable", "1", "boolean", true),
		mk(ppp+"Name", "2_IPTV_B_VID_3140", "string", true),
		mk(ppp+"X_HW_VLAN", "3140", "unsignedInt", true),
		mk(ppp+"Username", "user123", "string", true),
		mk(ppp+"Password", "", "string", true),
	}
}

func TestWanForm(t *testing.T) {
	params := wanTestParams()
	links, ok := WanOverview(params)
	if !ok || len(links) != 2 {
		t.Fatalf("应解析出 2 条连接，得到 %d（ok=%v）", len(links), ok)
	}

	var ip WanLink
	for _, l := range links {
		if l.Container == "WANIPConnection" {
			ip = l
		}
	}
	fields := WanForm(ip, params)
	byKey := map[string]WanFormField{}
	for _, f := range fields {
		byKey[f.Key] = f
	}
	for _, want := range []string{"enable", "name", "vlan", "conn_type", "addressing", "nat",
		"mask", "gateway", "dns", "mtu", "service", "bindings"} {
		if _, ok := byKey[want]; !ok {
			t.Errorf("IP 连接缺少字段 %q", want)
		}
	}
	if _, ok := byKey["username"]; ok {
		t.Error("IP 连接不该出现 PPPoE 用户名")
	}
	if f := byKey["ip"]; !f.ReadOnly {
		t.Error("ExternalIPAddress 在库里是只读，表单里也该只读")
	}
	if got := byKey["conn_type"].Options; len(got) != 2 || got[0].Value != "IP_Routed" || got[1].Value != "IP_Bridged" {
		t.Errorf("连接类型候选应来自 PossibleConnectionTypes，得到 %+v", got)
	}
	if got := byKey["addressing"].Options; len(got) != 2 || got[1].Value != "Static" {
		t.Errorf("寻址方式候选不对：%+v", got)
	}
	if byKey["vlan"].Type != "unsignedInt" {
		t.Errorf("VLAN 的 xsi:type 应是 unsignedInt，得到 %q", byKey["vlan"].Type)
	}
	if got := byKey["service"].Options; len(got) < 3 || got[0].Value != "INTERNET" {
		t.Errorf("服务类型候选不对：%+v", got)
	}
	bind := byKey["bindings"]
	if bind.Kind != "bindgroup" || len(bind.Bindings) != 3 {
		t.Fatalf("接口绑定应收到 3 项，得到 %+v", bind)
	}
	if bind.Bindings[2].Key != "SSID5" || !bind.Bindings[2].On {
		t.Errorf("绑定项解析不对：%+v", bind.Bindings)
	}

	// PPP 连接：有用户名/密码，没有 AddressingType
	var ppp WanLink
	for _, l := range links {
		if l.Container == "WANPPPConnection" {
			ppp = l
		}
	}
	pf := map[string]WanFormField{}
	for _, f := range WanForm(ppp, params) {
		pf[f.Key] = f
	}
	if pf["username"].Value != "user123" {
		t.Errorf("PPPoE 用户名 = %q", pf["username"].Value)
	}
	if pf["password"].Kind != "password" || pf["password"].Value != "" {
		t.Errorf("密码应是空的 password 字段：%+v", pf["password"])
	}
	if _, ok := pf["addressing"]; ok {
		t.Error("PPP 连接不该出现 AddressingType")
	}
}

func TestWanVLANInName(t *testing.T) {
	cases := []struct {
		name string
		vlan int
		want string
	}{
		{"1_INTERNET_R_VID_", 41, "1_INTERNET_R_VID_41"},
		{"1_INTERNET_R_VID_14", 41, "1_INTERNET_R_VID_41"},
		{"2_IPTV_B_VID_3140", 0, "2_IPTV_B_VID_"},
		{"自定义名字", 41, "自定义名字"}, // 不是 VID 格式就原样
	}
	for _, c := range cases {
		if got := wanVLANInName(c.name, c.vlan); got != c.want {
			t.Errorf("wanVLANInName(%q, %d) = %q，应为 %q", c.name, c.vlan, got, c.want)
		}
	}
}

// 「编辑 WAN」：详情页有按钮与弹窗，提交只下发改过的字段，VLAN 改了会同步连接名。
func TestHandleWanSave(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "acs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id, _, err := st.UpsertDevice(&store.Device{OUI: "001122", ProductClass: "HN8145X6N", SerialNumber: "WAN-1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertParams(id, wanTestParams(), "getvalues"); err != nil {
		t.Fatal(err)
	}
	ctrl := &stubCtrl{}
	mux := http.NewServeMux()
	if err := Register(mux, st, ctrl, Options{}); err != nil {
		t.Fatal(err)
	}

	// 1) 详情页要有「编辑 WAN」按钮和弹窗里的字段
	page := httptest.NewRecorder()
	mux.ServeHTTP(page, httptest.NewRequest("GET", "/devices/"+strconv.FormatInt(id, 10), nil))
	body := page.Body.String()
	for _, want := range []string{"编辑 WAN", `id="wan-edit"`, `name="c0_vlan"`, `name="c0_name"`, `name="c1_password"`,
		`name="c0_bind_SSID5"`, `name="kind"`, `name="service"`, "新增 WAN", "删除 WAN"} {
		if !strings.Contains(body, want) {
			t.Errorf("详情页缺少 %q", want)
		}
	}

	post := func(form url.Values) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/devices/"+strconv.FormatInt(id, 10)+"/wan",
			strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		mux.ServeHTTP(w, req)
		return w
	}
	loc := func(w *httptest.ResponseRecorder) string {
		return urlUnescape(w.Header().Get("Location"))
	}
	rawLoc := func(w *httptest.ResponseRecorder) string {
		return w.Header().Get("Location")
	}

	// 2) 只改 VLAN：应下发 X_HW_VLAN 并同步把连接名末尾的 _VID_ 改成 41
	ctrl.sets = nil
	w := post(url.Values{"conn_0": {"1"}, "c0_vlan": {"41"}})
	if w.Code != http.StatusSeeOther || strings.Contains(rawLoc(w), "err=1") {
		t.Fatalf("保存应成功跳转，得到 %d %q", w.Code, loc(w))
	}
	if len(ctrl.sets) != 2 {
		t.Fatalf("应下发 VLAN + 连接名 2 个参数，得到 %+v", ctrl.sets)
	}
	got := map[string]string{}
	for _, p := range ctrl.sets {
		got[p.Name] = p.Value
	}
	base := "InternetGatewayDevice.WANDevice.1.WANConnectionDevice.1.WANIPConnection.1."
	if got[base+"X_HW_VLAN"] != "41" {
		t.Errorf("VLAN 没下发：%+v", ctrl.sets)
	}
	if got[base+"Name"] != "1_INTERNET_R_VID_41" {
		t.Errorf("连接名没跟着 VLAN 改：%q", got[base+"Name"])
	}

	// 3) 什么都不改：不下发
	ctrl.sets = nil
	w = post(url.Values{
		"conn_1": {"1"}, "c1_username": {"user123"},
	})
	if len(ctrl.sets) != 0 {
		t.Errorf("值没变不该下发，得到 %+v", ctrl.sets)
	}
	if !strings.Contains(loc(w), "没有检测到改动") {
		t.Errorf("应提示没有改动：%q", loc(w))
	}

	// 4) 非法 VLAN / 非法连接类型：拦下来并给错误
	for _, tc := range []url.Values{
		{"conn_0": {"1"}, "c0_vlan": {"5000"}},
		{"conn_0": {"1"}, "c0_conn_type": {"something-else"}},
	} {
		ctrl.sets = nil
		w = post(tc)
		if !strings.Contains(rawLoc(w), "err=1") {
			t.Errorf("非法输入应报错：%v → %q", tc, w.Header().Get("Location"))
		}
		if len(ctrl.sets) != 0 {
			t.Errorf("非法输入不该下发：%+v", ctrl.sets)
		}
	}

	// 5) 只读字段（ExternalIPAddress）即使提了也不下发
	ctrl.sets = nil
	w = post(url.Values{"conn_0": {"1"}, "c0_ip": {"10.0.0.9"}})
	if len(ctrl.sets) != 0 {
		t.Errorf("只读字段不该下发，得到 %+v", ctrl.sets)
	}
}

// 「接口绑定」勾选变化要单独下发（X_HW_LANBIND.*），服务类型同理。
func TestHandleWanSaveBindingsAndService(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "acs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id, _, _ := st.UpsertDevice(&store.Device{OUI: "001122", ProductClass: "HN8145X6N", SerialNumber: "WAN-2"})
	if err := st.UpsertParams(id, wanTestParams(), "getvalues"); err != nil {
		t.Fatal(err)
	}
	ctrl := &stubCtrl{}
	mux := http.NewServeMux()
	if err := Register(mux, st, ctrl, Options{}); err != nil {
		t.Fatal(err)
	}
	post := func(form url.Values) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/devices/"+strconv.FormatInt(id, 10)+"/wan",
			strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		mux.ServeHTTP(w, req)
		return w
	}
	base := "InternetGatewayDevice.WANDevice.1.WANConnectionDevice.1.WANIPConnection.1."

	// SSID5 原来是 1，这次不勾 → 下发 0；服务类型 INTERNET → IPTV
	ctrl.sets = nil
	w := post(url.Values{
		"conn_0":          {"1"},
		"h_c0_bind_SSID5": {"1"}, // 渲染过，但复选框没勾
		"c0_service":      {"IPTV"},
	})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("应 303，得到 %d", w.Code)
	}
	got := map[string]string{}
	for _, p := range ctrl.sets {
		got[p.Name] = p.Value
	}
	if got[base+"X_HW_LANBIND.SSID5Enable"] != "0" {
		t.Errorf("SSID5 解绑没下发：%+v", ctrl.sets)
	}
	if got[base+"X_HW_SERVICELIST"] != "IPTV" {
		t.Errorf("服务类型没下发：%+v", ctrl.sets)
	}
	if len(ctrl.sets) != 2 {
		t.Errorf("不该多发别的参数：%+v", ctrl.sets)
	}
}

// 「新增 WAN」：把表单变成 WANPlan 交给控制层；非法值要拦。
func TestHandleWanAdd(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "acs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id, _, _ := st.UpsertDevice(&store.Device{OUI: "001122", ProductClass: "HN8145X6N", SerialNumber: "WAN-3"})
	ctrl := &stubCtrl{}
	mux := http.NewServeMux()
	if err := Register(mux, st, ctrl, Options{}); err != nil {
		t.Fatal(err)
	}
	post := func(form url.Values) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/devices/"+strconv.FormatInt(id, 10)+"/wan/add",
			strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		mux.ServeHTTP(w, req)
		return w
	}

	w := post(url.Values{
		"kind": {"ppp_routed"}, "service": {"INTERNET"}, "vlan": {"41"},
		"addressing": {"DHCP"}, "username": {"user1"}, "password": {"pw1"},
		"nat": {"1"}, "bind_Lan1": {"1"}, "bind_SSID5": {"1"},
	})
	if w.Code != http.StatusSeeOther || strings.Contains(w.Header().Get("Location"), "err=1") {
		t.Fatalf("新增应成功：%d %q", w.Code, w.Header().Get("Location"))
	}
	if ctrl.wanPlan == nil {
		t.Fatal("控制层没收到计划")
	}
	p := *ctrl.wanPlan
	if p.Kind != "ppp_routed" || p.Service != "INTERNET" || p.VLAN != 41 {
		t.Errorf("计划不对：%+v", p)
	}
	if !p.Bindings["Lan1"] || !p.Bindings["SSID5"] || p.Bindings["Lan2"] {
		t.Errorf("绑定解析不对：%+v", p.Bindings)
	}
	if p.Username != "user1" || p.Password != "pw1" || !p.NAT {
		t.Errorf("账号/NAT 不对：%+v", p)
	}

	// 非法 VLAN
	ctrl.wanPlan = nil
	w = post(url.Values{"kind": {"ip_routed"}, "vlan": {"5000"}})
	if !strings.Contains(w.Header().Get("Location"), "err=1") {
		t.Errorf("非法 VLAN 应报错：%q", w.Header().Get("Location"))
	}
	if ctrl.wanPlan != nil {
		t.Error("非法输入不该调用控制层")
	}

	// 非法连接类型
	w = post(url.Values{"kind": {"bogus"}, "vlan": {"0"}})
	if !strings.Contains(w.Header().Get("Location"), "err=1") {
		t.Errorf("非法类型应报错：%q", w.Header().Get("Location"))
	}
}

// 「删除 WAN」：路径交给控制层（真正的白名单校验在 cwmp 里再做一遍）。
func TestHandleWanDelete(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "acs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id, _, _ := st.UpsertDevice(&store.Device{OUI: "001122", ProductClass: "HN8145X6N", SerialNumber: "WAN-4"})
	ctrl := &stubCtrl{}
	mux := http.NewServeMux()
	if err := Register(mux, st, ctrl, Options{}); err != nil {
		t.Fatal(err)
	}
	post := func(form url.Values) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/devices/"+strconv.FormatInt(id, 10)+"/wan/delete",
			strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		mux.ServeHTTP(w, req)
		return w
	}
	path := "InternetGatewayDevice.WANDevice.1.WANConnectionDevice.2."
	w := post(url.Values{"path": {path}})
	if w.Code != http.StatusSeeOther || strings.Contains(w.Header().Get("Location"), "err=1") {
		t.Fatalf("删除应成功：%d %q", w.Code, w.Header().Get("Location"))
	}
	if ctrl.wanDelete != path {
		t.Errorf("控制层收到的路径 = %q", ctrl.wanDelete)
	}

	// 不带结尾的点也要能删（前端旧版本就传成这样）
	ctrl.wanDelete = ""
	w = post(url.Values{"path": {strings.TrimSuffix(path, ".")}})
	if w.Code != http.StatusSeeOther || strings.Contains(w.Header().Get("Location"), "err=1") {
		t.Fatalf("不带结尾点也应成功：%d %q", w.Code, w.Header().Get("Location"))
	}
	if ctrl.wanDelete != path {
		t.Errorf("路径应被补成 %q，实际 %q", path, ctrl.wanDelete)
	}

	w = post(url.Values{})
	if !strings.Contains(strings.ToLower(w.Header().Get("Location")), "err=1") {
		t.Errorf("缺 path 应报错：%q", w.Header().Get("Location"))
	}
}
