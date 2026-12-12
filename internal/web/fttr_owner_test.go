package web

import (
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/hakureiyuyuko/go-acs/internal/store"
)

// 两台主机上报同一台子机：只在最早纳管的那台下面显示。
func TestFttrOwnerDedupAcrossDevices(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "acs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	mk := func(sn string) int64 {
		id, _, err := st.UpsertDevice(&store.Device{OUI: "001122", ProductClass: "R", SerialNumber: sn,
			DataModelRoot: "InternetGatewayDevice."})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	a := mk("HOST-A")
	b := mk("HOST-B")
	// 主机 A 的 SSID 与子机一致（同步），主机 B 的是另一套
	host := func(dev int64, ssid string) []store.Param {
		return []store.Param{{Name: "InternetGatewayDevice.LANDevice.1.WLANConfiguration.1.SSID", Value: ssid}}
	}
	if err := st.UpsertParams(a, append(host(a, "ASUS_AC18U"), store.Param{
		Name: "InternetGatewayDevice.LANDevice.1.WLANConfiguration.1.TotalAssociations", Value: "0"}), "test"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertParams(b, append(host(b, "WirelessNet"), store.Param{
		Name: "InternetGatewayDevice.LANDevice.1.WLANConfiguration.1.TotalAssociations", Value: "0"}), "test"); err != nil {
		t.Fatal(err)
	}
	sub := func(dev int64) []store.Param {
		p := "InternetGatewayDevice.X_HW_APDevice.4."
		return []store.Param{
			{Name: p + "SerialNumber", Value: "SUB-XYZ"},
			{Name: p + "DeviceType", Value: "K251-20"},
			{Name: p + "ApOnlineFlag", Value: "1"},
			{Name: p + "WLANConfiguration.1.SSID", Value: "ASUS_AC18U"},
			{Name: p + "WLANConfiguration.1.Channel", Value: "6"},
		}
	}
	if err := st.UpsertParams(a, sub(a), "test"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertParams(b, sub(b), "test"); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	if err := Register(mux, st, &stubCtrl{}, Options{}); err != nil {
		t.Fatal(err)
	}
	fttrSection := func(page string) string {
		i := strings.Index(page, "FTTR")
		if i < 0 {
			return ""
		}
		j := strings.Index(page[i:], "<h2>")
		if j < 0 {
			return page[i:]
		}
		return page[i : i+j]
	}
	pageA := doGet(t, mux, "/devices/"+strconv.FormatInt(a, 10)).Body.String()
	pageB := doGet(t, mux, "/devices/"+strconv.FormatInt(b, 10)).Body.String()
	if !strings.Contains(fttrSection(pageA), "SUB-XYZ") {
		t.Error("SSID 同步的主机应该显示这台子机")
	}
	if strings.Contains(fttrSection(pageB), "SUB-XYZ") {
		t.Error("SSID 对不上的主机不应显示这台子机")
	}
}
