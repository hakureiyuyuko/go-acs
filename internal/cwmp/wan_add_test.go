package cwmp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hakureiyuyuko/go-acs/internal/store"
)

// 删除路径的白名单：只允许整块 WANConnectionDevice 或单条 WANIP/PPPConnection，
// 其它路径（尤其整棵 WANDevice）一律拒绝。
func TestWanDeletePathRe(t *testing.T) {
	ok := []string{
		"wandevice.1.wanconnectiondevice.1.",
		"wandevice.1.wanconnectiondevice.2.wanipconnection.1.",
		"wandevice.1.wanconnectiondevice.3.wanpppconnection.4.",
	}
	for _, p := range ok {
		if !wanDeletePathRe.MatchString(p) {
			t.Errorf("应允许删除 %q", p)
		}
	}
	bad := []string{
		"wandevice.1.",
		"wandevice.1.wanconnectiondevice.",
		"wandevice.1.wanconnectiondevice.2",
		"wandevice.1.wanconnectiondevice.2.wanipconnection.",
		"wandevice.1.wanconnectiondevice.2.wanipconnection.1.something.",
		"landevice.1.",
	}
	for _, p := range bad {
		if wanDeletePathRe.MatchString(p) {
			t.Errorf("不该允许删除 %q", p)
		}
	}
}

// CreateWAN 的第一步应该入队一条带 wan_plan 的 AddObject，参数里带上 VLAN / 服务类型 / 绑定。
func TestCreateWANEnqueuesChain(t *testing.T) {
	srv, st, id := newTestServer(t, Config{})
	// newTestServer 建出来的设备没有数据模型根；补上（Upsert 同一个身份会走更新分支）
	if _, _, err := st.UpsertDevice(&store.Device{
		OUI: "001122", ProductClass: "R", SerialNumber: "S1",
		DataModelRoot: "InternetGatewayDevice.",
	}); err != nil {
		t.Fatal(err)
	}

	err := srv.CreateWAN(id, store.WANPlan{
		Kind:       "ip_routed",
		Service:    "INTERNET",
		VLAN:       41,
		Addressing: "DHCP",
		NAT:        true,
		Bindings:   map[string]bool{"Lan1": true, "SSID5": true, "Lan2": false},
	})
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := st.ListTasks(id, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) == 0 || tasks[0].Kind != TaskAddObject {
		t.Fatalf("应入队 AddObject，得到 %+v", tasks)
	}
	var p addObjectPayload
	if err := json.Unmarshal([]byte(tasks[0].Payload), &p); err != nil {
		t.Fatal(err)
	}
	if p.Wan == nil || p.Wan.Step != 1 {
		t.Fatalf("载荷里应有 wan_plan step=1：%+v", p)
	}
	if p.ObjectName != "InternetGatewayDevice.WANDevice.1.WANConnectionDevice." {
		t.Errorf("ObjectName = %q", p.ObjectName)
	}
	vals := map[string]string{}
	for _, v := range p.Wan.Values {
		vals[v.Name] = v.Value
	}
	if vals["X_HW_VLAN"] != "41" || vals["X_HW_SERVICELIST"] != "INTERNET" {
		t.Errorf("VLAN/服务类型没带上：%+v", vals)
	}
	if vals["AddressingType"] != "DHCP" || vals["NATEnabled"] != "1" {
		t.Errorf("寻址/NAT 没带上：%+v", vals)
	}
	if vals["Name"] != "{cd}_INTERNET_R_VID_41" {
		t.Errorf("自动连接名不对：%q", vals["Name"])
	}
	if vals["X_HW_LANBIND.Lan1Enable"] != "1" || vals["X_HW_LANBIND.SSID5Enable"] != "1" {
		t.Errorf("绑定没带上：%+v", vals)
	}
	if vals["X_HW_LANBIND.Lan2Enable"] != "0" {
		t.Errorf("未勾选的绑定也要显式给 0：%+v", vals)
	}
}

// PPPoE 计划：建 WANPPPConnection，带用户名/密码，不带 AddressingType。
func TestCreateWANPPP(t *testing.T) {
	srv, st, id := newTestServer(t, Config{})
	if _, _, err := st.UpsertDevice(&store.Device{
		OUI: "001122", ProductClass: "R", SerialNumber: "S1",
		DataModelRoot: "InternetGatewayDevice.",
	}); err != nil {
		t.Fatal(err)
	}
	err := srv.CreateWAN(id, store.WANPlan{
		Kind: "ppp_routed", Service: "INTERNET", VLAN: 0,
		Username: "u1", Password: "p1",
	})
	if err != nil {
		t.Fatal(err)
	}
	tasks, _ := st.ListTasks(id, 5)
	var p addObjectPayload
	_ = json.Unmarshal([]byte(tasks[0].Payload), &p)
	if p.Wan == nil || p.Wan.Kind != "PPP" {
		t.Fatalf("应建 PPP：%+v", p.Wan)
	}
	vals := map[string]string{}
	for _, v := range p.Wan.Values {
		vals[v.Name] = v.Value
	}
	if vals["Username"] != "u1" || vals["Password"] != "p1" {
		t.Errorf("账号密码没带上：%+v", vals)
	}
	if _, ok := vals["AddressingType"]; ok {
		t.Error("PPP 不该有 AddressingType")
	}
	if vals["ConnectionType"] != "PPPoE_Routed" {
		t.Errorf("ConnectionType = %q", vals["ConnectionType"])
	}
}

// DeleteWAN 要容错「调用方没带结尾的点」。
func TestDeleteWANNormalizesPath(t *testing.T) {
	srv, st, id := newTestServer(t, Config{})
	if _, _, err := st.UpsertDevice(&store.Device{
		OUI: "001122", ProductClass: "R", SerialNumber: "S1",
		DataModelRoot: "InternetGatewayDevice.",
	}); err != nil {
		t.Fatal(err)
	}
	err := srv.DeleteWAN(id, "InternetGatewayDevice.WANDevice.1.WANConnectionDevice.2.WANIPConnection.1")
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := st.ListTasks(id, 5)
	if err != nil || len(tasks) == 0 {
		t.Fatalf("应入队删除任务：%v %+v", err, tasks)
	}
	if tasks[0].Kind != TaskDeleteObject {
		t.Fatalf("任务类型 = %s", tasks[0].Kind)
	}
	var p deleteObjectPayload
	if err := json.Unmarshal([]byte(tasks[0].Payload), &p); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(p.ObjectName, ".") {
		t.Errorf("ObjectName 应补上结尾的点：%q", p.ObjectName)
	}
	if err := srv.DeleteWAN(id, "InternetGatewayDevice.WANDevice.1."); err == nil {
		t.Error("整棵 WANDevice 必须被拒绝")
	}
}

// 设备只支持删父实例时，要从单条连接路径还原出 WANConnectionDevice 实例。
func TestWanParentInstance(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"InternetGatewayDevice.WANDevice.1.WANConnectionDevice.3.WANIPConnection.1.", "InternetGatewayDevice.WANDevice.1.WANConnectionDevice.3.", true},
		{"InternetGatewayDevice.WANDevice.1.WANConnectionDevice.3.WANIPConnection.1", "InternetGatewayDevice.WANDevice.1.WANConnectionDevice.3.", true},
		{"InternetGatewayDevice.WANDevice.1.WANConnectionDevice.2.WANPPPConnection.4.", "InternetGatewayDevice.WANDevice.1.WANConnectionDevice.2.", true},
		{"InternetGatewayDevice.WANDevice.1.WANConnectionDevice.3.", "", false},
		{"InternetGatewayDevice.WANDevice.1.", "", false},
	}
	for _, c := range cases {
		got, ok := wanParentInstance(c.in)
		if ok != c.ok || got != c.want {
			t.Errorf("wanParentInstance(%q) = %q,%v；期望 %q,%v", c.in, got, ok, c.want, c.ok)
		}
	}
}
