package cwmp

import (
	"testing"

	"github.com/hakureiyuyuko/go-acs/internal/store"
)

// 设备会整个删掉对象实例（真机：关掉 MLO 后 WLANConfiguration.2/.3 直接消失）。
// 枚举之后要把本地残留参数清掉，否则面板永远显示旧值（Enable=1、SSID 还在）。
func TestPruneMissingInstances(t *testing.T) {
	const prefix = "InternetGatewayDevice.LANDevice.1.WLANConfiguration."

	seed := func(t *testing.T, st *store.Store, id int64, names ...string) {
		t.Helper()
		ps := make([]store.Param, 0, len(names))
		for _, n := range names {
			ps = append(ps, store.Param{Name: n, Value: "1"})
		}
		if err := st.UpsertParams(id, ps, "test"); err != nil {
			t.Fatal(err)
		}
	}

	names := func(t *testing.T, st *store.Store, id int64) map[string]bool {
		t.Helper()
		ps, err := st.ListParams(id)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, p := range ps {
			out[p.Name] = true
		}
		return out
	}

	t.Run("设备上消失的实例被清掉，活着的保留", func(t *testing.T) {
		srv, st, id := newTestServer(t, Config{})
		seed(t, st, id, prefix+"1.Enable", prefix+"1.SSID", prefix+"2.Enable", prefix+"2.SSID", prefix+"3.SSID")
		// 设备这次只报了实例 1 和 5
		srv.pruneMissingInstances(id, prefix, []ParamInfo{
			{Name: prefix + "1.SSID"},
			{Name: prefix + "5.Channel"},
		})
		got := names(t, st, id)
		if !got[prefix+"1.Enable"] || !got[prefix+"1.SSID"] {
			t.Errorf("活着的实例 1 被误删了: %v", got)
		}
		if got[prefix+"2.Enable"] || got[prefix+"2.SSID"] || got[prefix+"3.SSID"] {
			t.Errorf("消失的实例 2/3 没被清掉: %v", got)
		}
	})

	t.Run("枚举为空时什么都不删（设备可能不支持/超时）", func(t *testing.T) {
		srv, st, id := newTestServer(t, Config{})
		seed(t, st, id, prefix+"1.Enable", prefix+"2.Enable")
		srv.pruneMissingInstances(id, prefix, nil)
		if got := names(t, st, id); len(got) != 2 {
			t.Errorf("不该删任何东西，剩 %d 条: %v", len(got), got)
		}
	})

	t.Run("一个数字实例都没解析出来时不动", func(t *testing.T) {
		srv, st, id := newTestServer(t, Config{})
		seed(t, st, id, prefix+"1.Enable", prefix+"2.Enable")
		// 只有对象节点本身，没有 <实例号>.* 的名字
		srv.pruneMissingInstances(id, prefix, []ParamInfo{{Name: prefix}})
		if got := names(t, st, id); len(got) != 2 {
			t.Errorf("不该删任何东西，剩 %d 条: %v", len(got), got)
		}
	})

	t.Run("数据模型根不动（删错就是整库）", func(t *testing.T) {
		srv, st, id := newTestServer(t, Config{})
		seed(t, st, id,
			"InternetGatewayDevice.WANDevice.1.Enable",
			"InternetGatewayDevice.LANDevice.1.Enable")
		srv.pruneMissingInstances(id, "InternetGatewayDevice.", []ParamInfo{
			{Name: "InternetGatewayDevice.WANDevice.1.Enable"},
		})
		if got := names(t, st, id); len(got) != 2 {
			t.Errorf("根路径不该触发清理，剩 %d 条: %v", len(got), got)
		}
	})

	t.Run("大小写拼法不同也能对上", func(t *testing.T) {
		srv, st, id := newTestServer(t, Config{})
		odd := "InternetGateWayDevice.LANDevice.1.WLANConfiguration."
		seed(t, st, id, odd+"1.Enable", odd+"2.Enable")
		// 这次枚举用的是正确拼法；lower() 比对要对得上
		srv.pruneMissingInstances(id, prefix, []ParamInfo{{Name: prefix + "1.SSID"}})
		if got := names(t, st, id); got[odd+"2.Enable"] || !got[odd+"1.Enable"] {
			t.Errorf("大小写不一致时清理结果不对: %v", got)
		}
	})

	t.Run("子光猫上的 SSID 实例消失也会清理（FTTR 是整棵子树枚举的）", func(t *testing.T) {
		srv, st, id := newTestServer(t, Config{})
		ap := "InternetGatewayDevice.X_HW_APDevice.1.WLANConfiguration."
		seed(t, st, id, ap+"1.SSID", ap+"2.SSID", ap+"3.SSID", ap+"4.SSID")
		// FTTR 刷新枚举整棵 X_HW_APDevice.，子机 1 上只剩 WLAN 实例 1/2
		srv.pruneMissingInstances(id, "InternetGatewayDevice.X_HW_APDevice.", []ParamInfo{
			{Name: ap + "1.SSID"},
			{Name: ap + "2.SSID"},
			{Name: "InternetGatewayDevice.X_HW_APDevice.1.Manufacturer"},
		})
		got := names(t, st, id)
		if got[ap+"3.SSID"] || got[ap+"4.SSID"] {
			t.Errorf("子机上消失的 SSID 实例没被清掉: %v", got)
		}
		if !got[ap+"1.SSID"] || !got[ap+"2.SSID"] {
			t.Errorf("子机上活着的 SSID 被误删了: %v", got)
		}
	})
}
