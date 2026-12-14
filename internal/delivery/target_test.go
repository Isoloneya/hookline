package delivery

import (
	"net"
	"testing"
)

func TestIsBlockedIP(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "0.0.0.0", "0.1.2.3",
		"100.64.0.1", "100.100.100.200", "192.0.0.8", "198.18.0.1", "240.0.0.1", "255.255.255.255",
		"::1", "fe80::1", "fc00::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1", "::ffff:100.64.0.1",
		"64:ff9b::7f00:1", "2002:7f00:1::1", "ff02::1",
	}
	for _, text := range blocked {
		if !IsBlockedIP(net.ParseIP(text)) {
			t.Errorf("%s must be blocked", text)
		}
	}
	allowed := []string{"8.8.8.8", "1.1.1.1", "93.184.216.34", "2606:4700:4700::1111", "::ffff:8.8.8.8"}
	for _, text := range allowed {
		if IsBlockedIP(net.ParseIP(text)) {
			t.Errorf("%s must be allowed", text)
		}
	}
}
