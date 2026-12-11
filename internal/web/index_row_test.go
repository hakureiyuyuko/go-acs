package web

import (
	"testing"

	"github.com/hakureiyuyuko/go-acs/internal/store"
)

// 首页设备行的摘要：WAN 条数/业务、LAN 口、MAC、PON 类型。
func TestIndexRowHelpers(t *testing.T) {
	b := "InternetGatewayDevice."
	ps := []store.Param{
		{Name: b + "WANDevice.1.WANConnectionDevice.1.WANIPConnection.1.X_HW_SERVICELIST", Value: "INTERNET"},
		{Name: b + "WANDevice.1.WANConnectionDevice.1.WANIPConnection.1.Name", Value: "1_INTERNET_R_VID_"},
		{Name: b + "WANDevice.1.WANConnectionDevice.1.WANIPConnection.1.ConnectionStatus", Value: "Connected"},
		{Name: b + "WANDevice.1.WANConnectionDevice.2.WANIPConnection.1.X_HW_SERVICELIST", Value: "TR069"},
		{Name: b + "WANDevice.1.WANConnectionDevice.2.WANIPConnection.1.Name", Value: "2_TR069_R_VID_"},
		{Name: b + "WANDevice.1.WANConnectionDevice.2.WANIPConnection.1.ConnectionStatus", Value: "Connected"},
		{Name: b + "LANDevice.1.LANEthernetInterfaceConfig.1.Name", Value: "eth0:1"},
		{Name: b + "LANDevice.1.LANEthernetInterfaceConfig.1.Status", Value: "Up"},
		{Name: b + "LANDevice.1.LANEthernetInterfaceConfig.1.MACAddress", Value: "AA:BB:CC:DD:EE:FF"},
		{Name: b + "WANDevice.1.X_GponInterafceConfig.RXPower", Value: "-15"},
		{Name: b + "DeviceInfo.UpTime", Value: "3600"},
	}

	w := WanBriefOf(ps)
	if w.Count != 2 || w.Connected != 2 {
		t.Errorf("WAN 摘要 = %+v", w)
	}
	if len(w.Services) != 2 || w.Services[0] != "INTERNET" || w.Services[1] != "TR069" {
		t.Errorf("业务类型 = %v", w.Services)
	}
	if got := DeviceMACOf(ps); got != "AA:BB:CC:DD:EE:FF" {
		t.Errorf("MAC = %q", got)
	}
	if got := PONTypeOf(ps); got != "GPON" {
		t.Errorf("PON = %q", got)
	}
	if got := ParamSuffix(ps, ".DeviceInfo.UpTime"); got != "3600" {
		t.Errorf("UpTime = %q", got)
	}
	ports := LanPortsOf(ps)
	if len(ports) != 1 || !ports[0].Up || ports[0].Name != "eth0:1" {
		t.Errorf("LAN 口 = %+v", ports)
	}
}

// PON 类型按速率判断：真机上报 StandardUsed=GPON 但实际是 XG-PON（10G/2.5G）。
func TestPONTypeOf(t *testing.T) {
	b := "InternetGatewayDevice.WANDevice.1.X_CU_WANEdgeONTPONInterfaceConfig."
	mk := func(down, up, std string) []store.Param {
		ps := []store.Param{}
		if down != "" {
			ps = append(ps, store.Param{Name: b + "DownstreamMaxRate", Value: down})
		}
		if up != "" {
			ps = append(ps, store.Param{Name: b + "UpstreamMaxRate", Value: up})
		}
		if std != "" {
			ps = append(ps, store.Param{Name: b + "StandardUsed", Value: std})
		}
		return ps
	}
	cases := []struct {
		name string
		ps   []store.Param
		want string
	}{
		{"10G/2.5G 且标准写 GPON → XG-PON", mk("10000", "2488", "GPON"), "XG-PON"},
		{"10G/10G → XGS-PON", mk("10000", "10000", ""), "XGS-PON"},
		{"2.5G/1.25G → GPON", mk("2488", "1244", ""), "GPON"},
		{"1000/1000 → EPON", mk("1000", "1000", ""), "EPON"},
		{"只有 StandardUsed", mk("", "", "GPON"), "GPON"},
		{"只有对象名", []store.Param{{Name: b + "Status", Value: "Up"}}, "GPON"},
	}
	for _, c := range cases {
		if got := PONTypeOf(c.ps); got != c.want {
			t.Errorf("%s：得到 %q，期望 %q", c.name, got, c.want)
		}
	}
}
