package cwmp

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/hakureiyuyuko/go-acs/internal/store"
)

// CreateWAN 新建一条 WAN 连接。
//
// 真机（HN8145X6N）实测可行的三步：
//
//	AddObject  WANDevice.1.WANConnectionDevice.                  → 实例 N
//	AddObject  ...WANConnectionDevice.N.WANIPConnection.|PPP...  → 实例 M
//	SetParameterValues  ...WANConnectionDevice.N.WAN..Connection.M.<字段>
//
// 这台设备建完之后会**立刻开始拨号**（ConnectionStatus=Connecting），
// 所以第三步要把 VLAN / 服务类型 / 绑定一次性配好，别留半成品。
//
// 链路里每一步都插在「同一个会话」里执行（dispatchNextTask 会紧接着发），
// 不依赖设备下一次周期上报。
func (s *Server) CreateWAN(deviceID int64, plan store.WANPlan) error {
	if plan.VLAN < 0 || plan.VLAN > 4094 {
		return fmt.Errorf("VLAN 必须是 0–4094")
	}
	d, err := s.store.GetDevice(deviceID)
	if err != nil {
		return err
	}
	if !isTR098(d.DataModelRoot) {
		return fmt.Errorf("这台设备不是 TR-098 数据模型，暂不支持新建 WAN")
	}

	kind := "IP"
	if plan.IsPPP() {
		kind = "PPP"
	}
	service := strings.ToUpper(strings.TrimSpace(plan.Service))
	if service == "" {
		service = "INTERNET"
	}
	name := strings.TrimSpace(plan.Name)
	if name == "" {
		// 华为惯例：<实例>_<服务>_<R|B>_VID_<vlan>
		mode := "R"
		if strings.HasSuffix(plan.Kind, "bridged") {
			mode = "B"
		}
		vlan := ""
		if plan.VLAN > 0 {
			vlan = strconv.Itoa(plan.VLAN)
		}
		name = "{cd}_" + service + "_" + mode + "_VID_" + vlan
	}

	vals := []ParamValue{
		{Name: "Name", Value: name, Type: "string"},
		{Name: "ConnectionType", Value: plan.ConnectionType(), Type: "string"},
		{Name: "Enable", Value: "1", Type: "boolean"},
		{Name: "X_HW_VLAN", Value: strconv.Itoa(plan.VLAN), Type: "unsignedInt"},
		{Name: "X_HW_SERVICELIST", Value: service, Type: "string"},
		{Name: "NATEnabled", Value: boolVal(plan.NAT), Type: "boolean"},
	}
	if plan.IsPPP() {
		if u := strings.TrimSpace(plan.Username); u != "" {
			vals = append(vals, ParamValue{Name: "Username", Value: u, Type: "string"})
		}
		if p := strings.TrimSpace(plan.Password); p != "" {
			vals = append(vals, ParamValue{Name: "Password", Value: p, Type: "string"})
		}
	} else {
		addr := strings.TrimSpace(plan.Addressing)
		if addr == "" {
			addr = "DHCP"
		}
		vals = append(vals, ParamValue{Name: "AddressingType", Value: addr, Type: "string"})
	}
	for key, on := range plan.Bindings {
		if strings.TrimSpace(key) == "" {
			continue
		}
		vals = append(vals, ParamValue{
			Name:  "X_HW_LANBIND." + key + "Enable",
			Value: boolVal(on),
			Type:  "unsignedInt",
		})
	}

	payload, _ := json.Marshal(addObjectPayload{
		ObjectName: d.DataModelRoot + "WANDevice.1.WANConnectionDevice.",
		Wan:        &wanAddPlan{Kind: kind, Step: 1, Values: vals},
	})
	id, err := s.store.EnqueueTask(&store.Task{
		DeviceID: deviceID,
		Kind:     TaskAddObject,
		Payload:  string(payload),
	})
	if err != nil {
		return err
	}
	s.log.Info("新建 WAN：开始创建", "device_id", deviceID, "kind", plan.Kind,
		"service", service, "vlan", plan.VLAN, "task_id", id)
	if s.cfg.TaskWakeInterval > 0 {
		// 派发器会主动叫醒设备；这里不用额外做什么。
	}
	_ = id
	return nil
}

// DeleteWAN 删除一条 WAN 连接（整块 WANConnectionDevice 实例）。
func (s *Server) DeleteWAN(deviceID int64, objectName string) error {
	d, err := s.store.GetDevice(deviceID)
	if err != nil {
		return err
	}
	if !isTR098(d.DataModelRoot) {
		return fmt.Errorf("这台设备不是 TR-098 数据模型")
	}
	obj := strings.TrimSpace(objectName)
	if obj != "" && !strings.HasSuffix(obj, ".") {
		obj += "." // 容错：调用方可能没带结尾的点
	}
	low := strings.ToLower(obj)
	lowRoot := strings.ToLower(d.DataModelRoot)
	if !strings.HasPrefix(low, lowRoot) || !strings.HasSuffix(low, ".") {
		return fmt.Errorf("只能删除本设备 WANDevice.1 下的连接")
	}
	// 两种粒度都允许：
	//   ...WANConnectionDevice.<n>.                        整块连接设备
	//   ...WANConnectionDevice.<n>.WANIPConnection.<m>.    单条连接（界面上的「删除」用这个）
	// 其它一律拒绝，防止误删整棵子树。
	rest := low[len(lowRoot):]
	if !wanDeletePathRe.MatchString(rest) {
		return fmt.Errorf("对象路径不合法")
	}
	payload, _ := json.Marshal(deleteObjectPayload{ObjectName: obj})
	id, err := s.store.EnqueueTask(&store.Task{
		DeviceID: deviceID,
		Kind:     TaskDeleteObject,
		Payload:  string(payload),
	})
	if err != nil {
		return err
	}
	s.log.Info("删除 WAN：已入队", "device_id", deviceID, "object", obj, "task_id", id)
	_ = id
	return nil
}

// continueWanAdd 在 AddObject 成功后接着推进「新建 WAN」的下一步。
// 返回 true 表示已经排了后续任务（调用方直接 dispatchNextTask 即可）。
func (s *Server) continueWanAdd(sess *Session, plan *wanAddPlan, inst int) bool {
	d, err := s.store.GetDevice(sess.DeviceID)
	if err != nil {
		return false
	}
	connObj := "WANIPConnection."
	if plan.Kind == "PPP" {
		connObj = "WANPPPConnection."
	}

	switch plan.Step {
	case 1:
		next := &wanAddPlan{Kind: plan.Kind, Step: 2, CD: inst, Values: plan.Values}
		payload, _ := json.Marshal(addObjectPayload{
			ObjectName: fmt.Sprintf("%sWANDevice.1.WANConnectionDevice.%d.%s", d.DataModelRoot, inst, connObj),
			Wan:        next,
		})
		if _, err := s.store.EnqueueTask(&store.Task{
			DeviceID: sess.DeviceID, Kind: TaskAddObject, Payload: string(payload),
		}); err != nil {
			s.log.Warn("新建 WAN：排下一步失败", "device_id", sess.DeviceID, "err", err)
			return false
		}
		s.log.Info("新建 WAN：WANConnectionDevice 已建好，接着建连接对象",
			"device_id", sess.DeviceID, "instance", inst)
		return true

	case 2:
		base := fmt.Sprintf("%sWANDevice.1.WANConnectionDevice.%d.%s%d.",
			d.DataModelRoot, plan.CD, connObj, inst)
		vals := make([]ParamValue, 0, len(plan.Values))
		for _, v := range plan.Values {
			vals = append(vals, ParamValue{
				Name:  base + v.Name,
				Value: strings.ReplaceAll(v.Value, "{cd}", strconv.Itoa(plan.CD)),
				Type:  v.Type,
			})
		}
		spv, _ := json.Marshal(spvPayload{Values: vals})
		if _, err := s.store.EnqueueTask(&store.Task{
			DeviceID: sess.DeviceID, Kind: TaskSetParameterValues, Payload: string(spv),
		}); err != nil {
			s.log.Warn("新建 WAN：下发参数失败", "device_id", sess.DeviceID, "err", err)
			return false
		}
		// 顺手把这棵新连接枚举回来，界面刷新就能看到（也顺便把本地参数补齐）
		gpn, _ := json.Marshal(gpnPayload{Path: base, ThenFetch: true})
		if _, err := s.store.EnqueueTask(&store.Task{
			DeviceID: sess.DeviceID, Kind: TaskGetParameterNames, Payload: string(gpn),
		}); err != nil {
			s.log.Warn("新建 WAN：排回读失败", "device_id", sess.DeviceID, "err", err)
		}
		s.log.Info("新建 WAN：连接对象已建好，开始下发参数",
			"device_id", sess.DeviceID, "cd", plan.CD, "conn", inst)
		return true
	}
	return false
}

func isTR098(root string) bool {
	return strings.HasPrefix(strings.ToLower(root), "internetgatewaydevice.")
}

var wanConnPathRe = regexp.MustCompile(`(?i)^(.*\.wanconnectiondevice\.\d+)\.wan(?:ip|ppp)connection\.\d+\.$`)

// wanParentInstance 从「单条连接」路径还原出父级 WANConnectionDevice 实例路径。
// 设备只支持删父实例时用它回退。
func wanParentInstance(objectName string) (string, bool) {
	if !strings.HasSuffix(objectName, ".") {
		objectName += "."
	}
	m := wanConnPathRe.FindStringSubmatch(objectName)
	if m == nil {
		return "", false
	}
	return m[1] + ".", true
}

// isWANInstancePath 判断是不是「整块 WANConnectionDevice 实例」的路径。
var wanInstancePathRe = regexp.MustCompile(`(?i)^.*\.wanconnectiondevice\.\d+\.$`)

func isWANInstancePath(objectName string) bool {
	return wanInstancePathRe.MatchString(objectName)
}

var wanDeletePathRe = regexp.MustCompile(`^wandevice\.1\.wanconnectiondevice\.\d+\.(?:wan(?:ip|ppp)connection\.\d+\.)?$`)

func boolVal(b bool) string {
	if b {
		return "1"
	}
	return "0"
}
