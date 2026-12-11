package store

// WANPlan 是「新建一条 WAN 连接」的意图描述。
//
// 放在 store 包里纯粹是因为 web 与 cwmp 都要用它，而 web 刻意不反向依赖 cwmp；
// 它本身不落库，只是跨层传参。
type WANPlan struct {
	// Kind：ip_routed / ip_bridged / ppp_routed / ppp_bridged。
	// 前两种建 WANIPConnection，后两种建 WANPPPConnection。
	Kind string
	// Service：X_HW_SERVICELIST，如 INTERNET / TR069 / IPTV / VOIP。
	Service string
	// VLAN：X_HW_VLAN，0 = 不打标签。
	VLAN int
	// Name：连接名；留空时按华为惯例自动生成 <机身实例>_<服务>_<R|B>_VID_<vlan>。
	Name string
	// Addressing：DHCP / Static（仅 IP 连接用）。
	Addressing string
	// Username / Password：仅 PPP 连接用。
	Username string
	Password string
	// NAT：仅 IP 连接用。
	NAT bool
	// Bindings：X_HW_LANBIND 下的 Lan1..Lan4 / SSID1..SSID8 → 是否绑定。
	Bindings map[string]bool
}

// IsPPP 表示这条计划要建 WANPPPConnection。
func (p WANPlan) IsPPP() bool {
	return p.Kind == "ppp_routed" || p.Kind == "ppp_bridged"
}

// ConnectionType 映射到 TR-069 的 ConnectionType 取值。
func (p WANPlan) ConnectionType() string {
	switch p.Kind {
	case "ip_bridged":
		return "IP_Bridged"
	case "ppp_routed":
		return "PPPoE_Routed"
	case "ppp_bridged":
		return "PPPoE_Bridged"
	default:
		return "IP_Routed"
	}
}
