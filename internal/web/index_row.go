package web

import (
	"sort"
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

// PONTypeOf 从私有对象名判断 PON 类型（华为的 Gpon 对象名拼写是 Gpon/GPON）。
func PONTypeOf(params []store.Param) string {
	for _, p := range params {
		n := strings.ToLower(p.Name)
		if strings.Contains(n, "x_gponinterafceconfig") || strings.Contains(n, "wanedgeontponinterfaceconfig") {
			return "GPON"
		}
	}
	return ""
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
