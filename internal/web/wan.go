package web

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hakureiyuyuko/go-acs/internal/store"
)

// WanLink 是一条 WAN 连接（TR-098 的 WANIPConnection / WANPPPConnection，
// 或 TR-181 的 PPP.Interface）。
type WanLink struct {
	Instance   int
	Path       string // 完整实例前缀，界面上当标题兜底用
	Container  string // WANIPConnection / WANPPPConnection / Interface
	Name       string
	Status     string
	Enabled    string
	IP         string
	Mask       string
	Gateway    string
	MAC        string
	Addressing string
	NAT        string
	Service    string
	VLAN       string
	Uptime     string
	Updated    time.Time
}

// wanLinkRe 抠出「实例前缀 + 字段名」。
//
// 两种结构都要认：
//   - TR-098：InternetGatewayDevice.WANDevice.1.WANConnectionDevice.1.WANIPConnection.1.<字段>
//   - TR-181：Device.PPP.Interface.1.<字段>（字段名里还带点，如 IPCP.LocalIPAddress）
var (
	wanRe098  = regexp.MustCompile(`(?i)^(.*WANConnectionDevice\.\d+\.(WANIPConnection|WANPPPConnection)\.\d+)\.(.+)$`)
	wanRe181  = regexp.MustCompile(`(?i)^(Device\.PPP\.Interface\.\d+)\.(.+)$`)
	wanInstRe = regexp.MustCompile(`(\d+)$`)
)

// WanOverview 从设备已采集的参数里解析 WAN 连接列表。
//
// ok=false 表示**这台设备没有 WAN 连接信息**，界面整块不渲染。
func WanOverview(params []store.Param) ([]WanLink, bool) {
	byKey := map[string]*WanLink{}

	for _, p := range params {
		var prefix, field, container string
		if m := wanRe098.FindStringSubmatch(p.Name); m != nil {
			prefix, container, field = m[1], m[2], m[3]
		} else if m := wanRe181.FindStringSubmatch(p.Name); m != nil {
			prefix, container, field = m[1], "Interface", m[2]
		} else {
			continue
		}

		link := byKey[prefix]
		if link == nil {
			inst := 0
			if m := wanInstRe.FindStringSubmatch(prefix); m != nil {
				inst, _ = strconv.Atoi(m[1])
			}
			link = &WanLink{Path: prefix, Container: container, Instance: inst}
			byKey[prefix] = link
		}
		if p.UpdatedAt.After(link.Updated) {
			link.Updated = p.UpdatedAt
		}

		v := strings.TrimSpace(p.Value)
		switch {
		case strings.HasSuffix(strings.ToLower(field), "connectionstatus"),
			strings.HasSuffix(strings.ToLower(field), "status"):
			link.Status = v
		case strings.HasSuffix(strings.ToLower(field), "externalipaddress"),
			strings.HasSuffix(strings.ToLower(field), "ipcp.localipaddress"):
			link.IP = v
		case strings.HasSuffix(strings.ToLower(field), "subnetmask"):
			link.Mask = v
		case strings.HasSuffix(strings.ToLower(field), "defaultgateway"),
			strings.HasSuffix(strings.ToLower(field), "ipcp.remoteipaddress"):
			link.Gateway = v
		case strings.HasSuffix(strings.ToLower(field), "macaddress"):
			link.MAC = v
		case strings.HasSuffix(strings.ToLower(field), "addressingtype"):
			link.Addressing = v
		case strings.HasSuffix(strings.ToLower(field), "natenabled"):
			if v == "1" {
				link.NAT = "NAT"
			} else {
				link.NAT = "-"
			}
		case strings.HasSuffix(strings.ToLower(field), "servicelist"),
			strings.HasSuffix(strings.ToLower(field), "x_hw_service"):
			link.Service = v
		case strings.HasSuffix(strings.ToLower(field), "x_hw_vlan"):
			link.VLAN = v
		case strings.HasSuffix(strings.ToLower(field), "uptime"):
			link.Uptime = v
		case strings.HasSuffix(strings.ToLower(field), "enable"):
			link.Enabled = v
		case strings.EqualFold(field, "Name"):
			link.Name = v
		}
	}

	if len(byKey) == 0 {
		return nil, false
	}
	// byKey 的 key 是字符串，map 遍历无序，得排一下才稳定
	out := make([]WanLink, 0, len(byKey))
	for _, v := range byKey {
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, true
}

// WanLabel 给一条连接起个能看懂的标题：优先用设备自报的 Name，
// 没有就退回实例路径（真机上有的设备 Name 是空的）。
func (w WanLink) WanLabel() string {
	if strings.TrimSpace(w.Name) != "" {
		return w.Name
	}
	return w.Path
}

// WanKind 把容器名翻成人话。
func (w WanLink) WanKind() string {
	switch {
	case strings.Contains(w.Path, "WANPPPConnection"):
		return "PPP"
	case strings.Contains(w.Path, "WANIPConnection"):
		return "IP"
	case strings.Contains(w.Path, "PPP.Interface"):
		return "PPP"
	}
	return w.Container
}

// diagInterfaceOptions 给出诊断表单里「承载接口」的候选值。
//
// 备选就是这台设备上已经采集到的每条 WAN 连接 —— 包括 TR069 那条管理连接（
// 用它可以去诊断管理网/内网）。表单是个可编辑的输入框 + datalist：既推荐常用的，
// 也允许手填没采集到的写法（不同厂商接受的对象不一样，不强限）。
func diagInterfaceOptions(links []WanLink) []kv {
	out := make([]kv, 0, len(links))
	for _, l := range links {
		desc := l.WanKind()
		if l.IP != "" {
			desc += " " + l.IP
		}
		if l.Service != "" {
			desc += " " + l.Service
		}
		if l.Status != "" {
			desc += " " + l.Status
		}
		out = append(out, kv{K: l.Path, V: l.WanLabel() + "（" + desc + "）"})
	}
	return out
}

// wanConnCount 统计状态为 Connected 的条数（给标题小字用）。
func wanConnCount(links []WanLink) int {
	n := 0
	for _, l := range links {
		if strings.EqualFold(l.Status, "Connected") {
			n++
		}
	}
	return n
}

// WanFormField 是「编辑 WAN」弹窗里的一个字段（与 WifiFormField 同构）。
type WanFormField struct {
	Key      string
	Label    string
	Kind     string // text | number | password | bool | select | bindgroup
	Param    string // 实际要写入的完整参数名
	Value    string
	Type     string // xsi:type（写回去要带对）
	Options  []WifiOption
	ReadOnly bool
	Hint     string
	// Bindings 仅在 Kind == "bindgroup" 时使用（华为 X_HW_LANBIND 的 LAN 口 / SSID 绑定）。
	Bindings []WanBinding
}

// WanBinding 是接口绑定的一个复选框。
type WanBinding struct {
	Key   string // Lan1 / SSID1 …
	Label string
	Param string
	Type  string
	On    bool
}

// wanFieldDef 描述「表单字段 → 设备参数叶子名」。
//
// 只列 WAN 连接里真正有意义、且真机上确认可写的字段：
// 那些 X_HW_DHCPOPTION*/6RD/DMZ 之类的私有开关不在这一版开放（见实现笔记）。
var wanFieldDefs = []struct {
	key, label, kind, leaf, hint string
}{
	{"enable", "启用", "bool", ".Enable", ""},
	{"name", "连接名称", "text", ".Name", "华为把 VLAN 编在名字末尾（如 _VID_14），改 VLAN 时这里会自动同步"},
	{"vlan", "VLAN 标签", "number", ".X_HW_VLAN", "0 = 不打 VLAN 标签；改完可能需要设备重新拨号"},
	{"conn_type", "连接类型", "select", ".ConnectionType", ""},
	{"service", "服务类型", "select", ".X_HW_SERVICELIST", "INTERNET / TR069 / IPTV …；华为的连接名里也带这个业务类型"},
	{"addressing", "寻址方式", "select", ".AddressingType", "选「静态」才需要填下面的 IP / 网关"},
	{"nat", "启用 NAT", "bool", ".NATEnabled", ""},
	{"username", "PPPoE 用户名", "text", ".Username", ""},
	{"password", "PPPoE 密码", "password", ".Password", "为空表示不修改"},
	{"ip", "IP 地址", "text", ".ExternalIPAddress", "DHCP 下由服务器分配，填了也不生效"},
	{"mask", "子网掩码", "text", ".SubnetMask", ""},
	{"gateway", "默认网关", "text", ".DefaultGateway", ""},
	{"dns", "DNS 服务器", "text", ".DNSServers", "多个地址用逗号分隔"},
	{"mtu", "MTU", "number", ".MaxMTUSize", ""},
}

// WanForm 为一条 WAN 连接生成编辑表单。
//
// 和 WifiForm 一个规矩：**设备没报的字段就不出**（不猜、不编默认值）。
// 可写性看参数表里的 writable 标志；设备完全不上报可写信息时按可写处理。
func WanForm(link WanLink, params []store.Param) []WanFormField {
	prefix := link.Path
	lowPrefix := strings.ToLower(prefix + ".")
	sub := make([]store.Param, 0, 64)
	for _, p := range params {
		if strings.HasPrefix(strings.ToLower(p.Name), lowPrefix) {
			sub = append(sub, p)
		}
	}
	if len(sub) == 0 {
		return nil
	}
	writableKnown := hasWritableInfo(sub)

	find := func(leaf string) (store.Param, bool) {
		want := strings.ToLower(prefix + leaf)
		for _, p := range sub {
			if strings.ToLower(p.Name) == want {
				return p, true
			}
		}
		return store.Param{}, false
	}

	out := make([]WanFormField, 0, len(wanFieldDefs))
	for _, def := range wanFieldDefs {
		p, ok := find(def.leaf)
		if !ok {
			continue
		}
		f := WanFormField{
			Key:      def.key,
			Label:    def.label,
			Kind:     def.kind,
			Param:    p.Name,
			Value:    p.Value,
			Type:     p.ValueType,
			Hint:     def.hint,
			ReadOnly: !p.Writable && writableKnown,
		}
		if def.key == "password" {
			// 密码不往页面里回填（很多设备本来就读不到明文）
			f.Value = ""
		}
		switch def.key {
		case "conn_type":
			if src, ok := find(".PossibleConnectionTypes"); ok {
				for _, v := range strings.Split(src.Value, ",") {
					if v = strings.TrimSpace(v); v != "" {
						f.Options = append(f.Options, WifiOption{Value: v, Label: v})
					}
				}
			}
			if len(f.Options) == 0 {
				f.Options = []WifiOption{
					{Value: "IP_Routed", Label: "IP_Routed"},
					{Value: "IP_Bridged", Label: "IP_Bridged"},
				}
			}
		case "addressing":
			f.Options = []WifiOption{
				{Value: "DHCP", Label: "DHCP"},
				{Value: "Static", Label: "静态"},
			}
		case "service":
			seen := false
			for _, v := range wanServiceOptions {
				f.Options = append(f.Options, WifiOption{Value: v, Label: v})
				if v == f.Value {
					seen = true
				}
			}
			if f.Value != "" && !seen {
				f.Options = append(f.Options, WifiOption{Value: f.Value, Label: f.Value})
			}
		}
		out = append(out, f)
	}

	// 接口绑定（华为私有）：把 X_HW_LANBIND.{Lan1..4,SSID1..8}Enable 收成一行
	if bf, ok := wanBindingsField(sub, prefix); ok {
		out = append(out, bf)
	}
	return out
}

// wanBindingsField 把 X_HW_LANBIND 下的 12 个开关收成一个 bindgroup 字段。
// 设备没报这些参数时返回 ok=false（不显示这一行）。
func wanBindingsField(sub []store.Param, prefix string) (WanFormField, bool) {
	f := WanFormField{Key: "bindings", Label: "接口绑定", Kind: "bindgroup", Param: prefix + ".X_HW_LANBIND."}
	for _, b := range wanBindingKeys {
		want := strings.ToLower(prefix + ".X_HW_LANBIND." + b.Key + "Enable")
		for _, p := range sub {
			if strings.ToLower(p.Name) == want {
				f.Bindings = append(f.Bindings, WanBinding{
					Key: b.Key, Label: b.Label, Param: p.Name, Type: p.ValueType, On: strings.TrimSpace(p.Value) == "1",
				})
				break
			}
		}
	}
	if len(f.Bindings) == 0 {
		return WanFormField{}, false
	}
	return f, true
}

// wanVLANInName 把连接名末尾的 _VID_<n> 换掉（vlan=0 时留空）。
//
// 华为的连接名形如 `1_INTERNET_R_VID_41` / `2_TR069_R_VID_`，和 X_HW_VLAN
// 必须一致；只改 VID 不改名字，设备上会出现“名不副实”。名字不符合这个格式就原样返回。
func wanVLANInName(name string, vlan int) string {
	re := regexp.MustCompile(`(?i)_VID_(\d*)$`)
	if !re.MatchString(name) {
		return name
	}
	suffix := "_VID_"
	if vlan > 0 {
		suffix = "_VID_" + strconv.Itoa(vlan)
	}
	return re.ReplaceAllString(name, suffix)
}

// WanFormView 是详情页「编辑 WAN」弹窗里的一块（一条连接 + 它的字段）。
type WanFormView struct {
	Link   WanLink
	Fields []WanFormField
}
