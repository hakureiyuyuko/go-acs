package cwmp

import "regexp"

// sensitiveParamRe 抓 SOAP 报文里「敏感参数名 + 紧随其后的 <Value>」。
//
// 只在 -log-soap 调试日志里用（见 redactSOAP）。TR-069 的参数值在 XML 里长这样：
//
//	<ParameterValueStruct>
//	  <Name>…WLANConfiguration.1.PreSharedKey.1.KeyPassphrase</Name>
//	  <Value xsi:type="xsd:string">明文密码</Value>
//	</ParameterValueStruct>
//
// 名字里带 password / passphrase / presharedkey / wepkey / secret / key 的，
// 不管出现在 SetParameterValues、GetParameterValuesResponse 还是 Inform 里，
// 都一视同仁把值换成 ***（宁可多盖一点，调试日志不值得留明文）。
var sensitiveParamRe = regexp.MustCompile(
	`(?is)(<Name>\s*[^<]*(?:password|passphrase|presharedkey|wepkey|secret|key)[^<]*</Name>\s*<Value[^>]*>)(.*?)(</Value>)`)

// redactSOAP 把报文里敏感参数的值打码，其余原样保留 —— 调试日志还能看结构、
// 看参数名、看其它值，只是看不到密码。
func redactSOAP(s string) string {
	return sensitiveParamRe.ReplaceAllString(s, "${1}***${3}")
}
