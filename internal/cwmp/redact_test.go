package cwmp

import (
	"strings"
	"testing"
)

func TestRedactSOAP(t *testing.T) {
	in := `<?xml version="1.0" encoding="UTF-8"?>
<soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">
<soap:Body><cwmp:SetParameterValues>
<ParameterList>
<ParameterValueStruct>
<Name>InternetGatewayDevice.LANDevice.1.WLANConfiguration.1.SSID</Name>
<Value xsi:type="xsd:string">MyHome</Value>
</ParameterValueStruct>
<ParameterValueStruct>
<Name>InternetGatewayDevice.LANDevice.1.WLANConfiguration.1.PreSharedKey.1.KeyPassphrase</Name>
<Value xsi:type="xsd:string">wifi-secret-123</Value>
</ParameterValueStruct>
<ParameterValueStruct>
<Name>InternetGatewayDevice.WANDevice.1.WANConnectionDevice.1.WANIPConnection.1.Password</Name>
<Value xsi:type="xsd:string">pppoe-pass</Value>
</ParameterValueStruct>
<ParameterValueStruct>
<Name>InternetGatewayDevice.ManagementServer.ConnectionRequestPassword</Name>
<Value xsi:type="xsd:string">cpe-pass</Value>
</ParameterValueStruct>
</ParameterList>
</cwmp:SetParameterValues></soap:Body></soap:Envelope>`

	out := redactSOAP(in)
	for _, secret := range []string{"wifi-secret-123", "pppoe-pass", "cpe-pass"} {
		if strings.Contains(out, secret) {
			t.Errorf("敏感值 %q 没被打码:\n%s", secret, out)
		}
	}
	if strings.Contains(out, "<Value xsi:type=\"xsd:string\">MyHome</Value>") == false {
		t.Error("非敏感参数（SSID）不该被打码")
	}
	for _, keep := range []string{"KeyPassphrase", "ConnectionRequestPassword", "***</Value>"} {
		if !strings.Contains(out, keep) {
			t.Errorf("应保留 %q:\n%s", keep, out)
		}
	}

	// 没有敏感参数时原样返回
	plain := `<soap:Envelope><soap:Body><Name>InternetGatewayDevice.DeviceInfo.UpTime</Name><Value>3600</Value></soap:Body></soap:Envelope>`
	if got := redactSOAP(plain); got != plain {
		t.Errorf("无敏感参数时应原样返回，得到 %q", got)
	}
}
