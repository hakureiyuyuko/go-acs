package store

import (
	"path/filepath"
	"testing"
)

// 子机归属按「子机 SSID 与主机 SSID 是否同步」判断，
// 两台主机都上报同一台子机时，只有 SSID 对得上的那台才是主人。
func TestFttrOwnershipBySSID(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "acs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a, _, _ := st.UpsertDevice(&Device{OUI: "A", ProductClass: "P", SerialNumber: "HOST-A"})
	b, _, _ := st.UpsertDevice(&Device{OUI: "A", ProductClass: "P", SerialNumber: "HOST-B"})

	host := func(dev int64, ssid string) Param {
		return Param{Name: "InternetGatewayDevice.LANDevice.1.WLANConfiguration.1.SSID", Value: ssid}
	}
	sub := func(dev int64, inst, sn, ssid string) []Param {
		p := "InternetGatewayDevice.X_HW_APDevice." + inst + "."
		ps := []Param{
			{Name: p + "SerialNumber", Value: sn},
			{Name: p + "DeviceType", Value: "K251-20"},
		}
		if ssid != "" {
			ps = append(ps, Param{Name: p + "WLANConfiguration.1.SSID", Value: ssid})
		}
		return ps
	}

	// A 的 SSID = ASUS；B 的 SSID = WirelessNet；子机 SSID = ASUS → 归 A
	if err := st.UpsertParams(a, []Param{host(a, "ASUS")}, "test"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertParams(b, []Param{host(b, "WirelessNet")}, "test"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertParams(a, sub(a, "2", "SUB-1", "ASUS"), "test"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertParams(b, sub(b, "2", "SUB-1", "ASUS"), "test"); err != nil {
		t.Fatal(err)
	}
	owners, err := st.FttrOwnership([]string{"SUB-1"})
	if err != nil {
		t.Fatal(err)
	}
	if owners["SUB-1"] != a {
		t.Errorf("SUB-1 应归 SSID 匹配的 %d，得到 %d", a, owners["SUB-1"])
	}

	// 子机没有 SSID（拿不到同步信息）→ 退回最早纳管
	if err := st.UpsertParams(b, sub(b, "4", "SUB-2", ""), "test"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertParams(a, sub(a, "4", "SUB-2", ""), "test"); err != nil {
		t.Fatal(err)
	}
	owners, err = st.FttrOwnership([]string{"SUB-2"})
	if err != nil {
		t.Fatal(err)
	}
	if owners["SUB-2"] != a {
		t.Errorf("没有 SSID 时应归最早纳管的 %d，得到 %d", a, owners["SUB-2"])
	}
}
