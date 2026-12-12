package cwmp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/hakureiyuyuko/go-acs/internal/store"
)

// SyncDeviceTime 按配置校准一台设备的 NTP / 时区设置。
//
// TR-069 不能直接写「当前时间」：Time.CurrentLocalTime 是只读的。能下发的只有
// 启用开关、NTP 服务器、时区（以及部分设备的 NTPReload）。设备拿到这些后会自己去同步，
// 所以这里做的是「定时确认配置在位」而不是「推一个时间戳」。
//
// 设备还没采过 Time 子树时，先入队一次枚举（下一次再下发），不瞎写参数。
func (s *Server) SyncDeviceTime(deviceID int64) error {
	d, err := s.store.GetDevice(deviceID)
	if err != nil {
		return err
	}
	root := d.DataModelRoot
	if root == "" {
		root = "InternetGatewayDevice."
	}
	prefix := root + "Time."
	low := strings.ToLower(prefix)
	params, err := s.store.ListParams(deviceID)
	if err != nil {
		return err
	}
	var timeParams []store.Param
	for _, p := range params {
		if strings.HasPrefix(strings.ToLower(p.Name), low) {
			timeParams = append(timeParams, p)
		}
	}
	// 只有对象节点（设备不支持 / 还没采过）→ 先枚举一次
	if len(timeParams) <= 1 {
		payload, _ := json.Marshal(gpnPayload{Path: prefix, ThenFetch: true})
		_, err := s.store.EnqueueTask(&store.Task{
			DeviceID: deviceID, Kind: TaskGetParameterNames, Payload: string(payload),
		})
		if err == nil {
			s.log.Info("时间校准：设备还没有 Time 参数，先枚举一次", "device_id", deviceID)
		}
		return err
	}

	vals := s.buildTimeSyncValues(prefix, timeParams)
	if len(vals) == 0 {
		return nil
	}
	if _, err := s.EnqueueSetParameters(deviceID, vals); err != nil {
		return err
	}
	s.log.Info("时间校准：已入队 NTP/时区配置", "device_id", deviceID, "params", len(vals))
	return nil
}

// buildTimeSyncValues 只挑「设备确实有、可写、且值确实要变」的字段。
func (s *Server) buildTimeSyncValues(prefix string, params []store.Param) []ParamValue {
	byName := make(map[string]store.Param, len(params))
	for _, p := range params {
		byName[strings.ToLower(p.Name)] = p
	}
	var out []ParamValue
	add := func(leaf, want string) {
		p, ok := byName[strings.ToLower(prefix+leaf)]
		if !ok || !p.Writable {
			return
		}
		if strings.TrimSpace(p.Value) == strings.TrimSpace(want) {
			return
		}
		out = append(out, ParamValue{Name: p.Name, Value: want, Type: p.ValueType})
	}

	// 启用 NTP（时间同步的总开关）
	add("Enable", "1")

	// 时区（配置了才改）
	if z := strings.TrimSpace(s.cfg.TimeSyncZone); z != "" {
		add("LocalTimeZone", z)
		if n := strings.TrimSpace(s.cfg.TimeSyncZoneName); n != "" {
			add("LocalTimeZoneName", n)
		}
	}

	// NTP 服务器（配置了才改，最多 5 个，按设备已有的槽位下发）
	for i, srv := range s.cfg.TimeSyncNTP {
		if i >= 5 {
			break
		}
		add(fmt.Sprintf("NTPServer%d", i+1), strings.TrimSpace(srv))
	}
	return out
}

// SyncTimes 给所有在线设备做一轮时间校准。
func (s *Server) SyncTimes(ctx context.Context) {
	devices, err := s.store.ListDevices()
	if err != nil {
		s.log.Warn("时间校准：读取设备列表失败", "err", err)
		return
	}
	n := 0
	for _, d := range devices {
		if ctx.Err() != nil {
			return
		}
		if !d.Online {
			continue
		}
		if err := s.SyncDeviceTime(d.ID); err != nil {
			s.log.Warn("时间校准失败", "device_id", d.ID, "err", err)
			continue
		}
		n++
	}
	if n > 0 {
		s.log.Info("时间校准：本轮已检查", "devices", n)
	}
}

// StartTimeSync 起后台定时器。
func (s *Server) StartTimeSync(ctx context.Context) {
	if s.cfg.TimeSyncInterval <= 0 {
		return
	}
	go func() {
		// 启动先跑一轮（设备此时一般都在线），之后按间隔
		s.SyncTimes(ctx)
		t := time.NewTicker(s.cfg.TimeSyncInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.SyncTimes(ctx)
			}
		}
	}()
}
