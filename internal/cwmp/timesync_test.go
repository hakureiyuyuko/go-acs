package cwmp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hakureiyuyuko/go-acs/internal/store"
)

// 时间校准只下发「设备有、可写、且值要变」的 Time 字段。
func TestTimeSyncValues(t *testing.T) {
	b := "InternetGatewayDevice.Time."
	params := []store.Param{
		{Name: b + "Enable", Value: "0", ValueType: "boolean", Writable: true},
		{Name: b + "LocalTimeZone", Value: "+00:00", ValueType: "string", Writable: true},
		{Name: b + "LocalTimeZoneName", Value: "GMT", ValueType: "string", Writable: true},
		{Name: b + "NTPServer1", Value: "old.example", ValueType: "string", Writable: true},
		{Name: b + "NTPServer2", Value: "time.windows.com", ValueType: "string", Writable: true},
		{Name: b + "CurrentLocalTime", Value: "2026-12-12T00:00:00Z", Writable: false},
	}
	srv := &Server{cfg: Config{TimeSyncNTP: []string{"ntp.aliyun.com", "time.windows.com"}, TimeSyncZone: "+08:00"}}
	vals := srv.buildTimeSyncValues(b, params)
	got := map[string]string{}
	for _, v := range vals {
		got[v.Name] = v.Value
	}
	if got[b+"Enable"] != "1" {
		t.Errorf("应启用 NTP：%+v", got)
	}
	if got[b+"LocalTimeZone"] != "+08:00" {
		t.Errorf("时区没下发：%+v", got)
	}
	if got[b+"NTPServer1"] != "ntp.aliyun.com" {
		t.Errorf("服务器 1 没下发：%+v", got)
	}
	if _, ok := got[b+"NTPServer2"]; ok {
		t.Error("值没变化的服务器不该重写")
	}
	if _, ok := got[b+"CurrentLocalTime"]; ok {
		t.Error("只读字段不该下发")
	}
}

// 设备还没有 Time 参数时，先枚举一次，不瞎写。
func TestSyncDeviceTimeEnumeratesFirst(t *testing.T) {
	srv, st, id := newTestServer(t, Config{})
	if _, _, err := st.UpsertDevice(&store.Device{
		OUI: "001122", ProductClass: "R", SerialNumber: "S1",
		DataModelRoot: "InternetGatewayDevice.",
	}); err != nil {
		t.Fatal(err)
	}
	if err := srv.SyncDeviceTime(id); err != nil {
		t.Fatal(err)
	}
	tasks, _ := st.ListTasks(id, 5)
	if len(tasks) != 1 || tasks[0].Kind != TaskGetParameterNames {
		t.Fatalf("应先枚举 Time 子树：%+v", tasks)
	}
	var p gpnPayload
	if err := json.Unmarshal([]byte(tasks[0].Payload), &p); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(p.Path, "Time.") || !p.ThenFetch {
		t.Errorf("枚举路径不对：%+v", p)
	}
}

// 已有参数时下发 SetParameterValues。
func TestSyncDeviceTimeEnqueuesSet(t *testing.T) {
	srv, st, id := newTestServer(t, Config{})
	if _, _, err := st.UpsertDevice(&store.Device{
		OUI: "001122", ProductClass: "R", SerialNumber: "S1",
		DataModelRoot: "InternetGatewayDevice.",
	}); err != nil {
		t.Fatal(err)
	}
	b := "InternetGatewayDevice.Time."
	if err := st.UpsertParams(id, []store.Param{
		{Name: b + "Enable", Value: "0", ValueType: "boolean", Writable: true},
		{Name: b + "NTPServer1", Value: "x", ValueType: "string", Writable: true},
	}, "test"); err != nil {
		t.Fatal(err)
	}
	if err := srv.SyncDeviceTime(id); err != nil {
		t.Fatal(err)
	}
	tasks, _ := st.ListTasks(id, 5)
	if len(tasks) != 1 || tasks[0].Kind != TaskSetParameterValues {
		t.Fatalf("应下发 SetParameterValues：%+v", tasks)
	}
}
