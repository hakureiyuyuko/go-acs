package web

import (
	"sort"
	"strconv"
	"strings"

	"github.com/hakureiyuyuko/go-acs/internal/store"
)

// WanBrief 是首页设备行里的 WAN 摘要（条数 / 已连接 / 业务类型）。
type WanBrief struct {
	Count     int
	Connected int
	Services  []string
}

// WanBriefOf 从首页取回的那一小撮参数里拼出 WAN 摘要。
func WanBriefOf(params []store.Param) WanBrief {
	links, _ := WanOverview(params)
	var b WanBrief
	seen := map[string]bool{}
	for _, l := range links {
		b.Count++
		if strings.EqualFold(strings.TrimSpace(l.Status), "Connected") {
			b.Connected++
		}
		if s := strings.ToUpper(strings.TrimSpace(l.Service)); s != "" && !seen[s] {
			seen[s] = true
			b.Services = append(b.Services, s)
		}
	}
	sort.Strings(b.Services)
	return b
}

// LanPortsOf 返回 LAN 口摘要（复用详情页那套解析）。
func LanPortsOf(params []store.Param) []LanEthPort {
	ports, _ := LanEthOverview(params)
	return ports
}

// DeviceMACOf 取设备 MAC：优先 LAN 口 1。
func DeviceMACOf(params []store.Param) string {
	for _, p := range params {
		if strings.HasSuffix(strings.ToLower(p.Name), ".lanethernetinterfaceconfig.1.macaddress") {
			return strings.TrimSpace(p.Value)
		}
	}
	return ""
}

// PONTypeOf 判断 PON 类型。
//
// 不能只看 StandardUsed：真机（V271-20，联通定制）上报 StandardUsed=GPON，但
// DownstreamMaxRate=10000 / UpstreamMaxRate=2488 —— 实际是 **XG-PON**（10G/2.5G）。
// 所以优先按速率判断，再退回 StandardUsed，最后才是对象名启发式。
func PONTypeOf(params []store.Param) string {
	down := atoiOr0(ParamSuffix(params, ".DownstreamMaxRate"))
	up := atoiOr0(ParamSuffix(params, ".UpstreamMaxRate"))
	switch {
	case down >= 10000 && up >= 10000:
		return "XGS-PON"
	case down >= 10000 && up >= 2000:
		return "XG-PON"
	case down >= 2000 && down < 10000:
		return "GPON"
	case down >= 1000 && up >= 1000:
		return "EPON"
	}
	if s := strings.TrimSpace(ParamSuffix(params, ".StandardUsed")); s != "" {
		return s
	}
	for _, p := range params {
		n := strings.ToLower(p.Name)
		if strings.Contains(n, "x_gponinterafceconfig") || strings.Contains(n, "wanedgeontponinterfaceconfig") {
			return "GPON"
		}
	}
	return ""
}

func atoiOr0(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}

// ParamSuffix 取第一个以 suffix 结尾的参数值（大小写不敏感）。
func ParamSuffix(params []store.Param, suffix string) string {
	suffix = strings.ToLower(suffix)
	for _, p := range params {
		if strings.HasSuffix(strings.ToLower(p.Name), suffix) {
			return strings.TrimSpace(p.Value)
		}
	}
	return ""
}

// isFttrSerialParam 判断是不是子机序列号参数（用于批量算归属）。
func isFttrSerialParam(name string) bool {
	low := strings.ToLower(name)
	return strings.Contains(low, ".x_hw_apdevice.") && strings.HasSuffix(low, ".serialnumber")
}

// fttrOwnedParams 只保留「归属本机」的子机参数（终端统计用）。
//
// 不归本机的子机（别的主机上报的、或没有序列号的空实例）整块剔除 —— 否则
// 首页的「无线终端」会把别人家的终端算进来。
func fttrOwnedParams(deviceID int64, params []store.Param, owners map[string]int64, serial map[int]string) []store.Param {
	out := make([]store.Param, 0, len(params))
	for _, p := range params {
		inst, ok := fttrParamInstance(p.Name)
		if !ok {
			out = append(out, p)
			continue
		}
		sn := serial[inst]
		if sn != "" && owners[sn] == deviceID {
			out = append(out, p)
		}
	}
	return out
}
