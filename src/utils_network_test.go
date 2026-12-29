package main

import (
	"net"
	"testing"
)

func TestBroadcastAddress(t *testing.T) {
	for cidr, want := range map[string]string{
		"192.168.8.5/24": "192.168.8.255",
		"10.1.2.3/8":     "10.255.255.255",
		"172.16.5.9/20":  "172.16.15.255",
		"10.0.0.1/30":    "10.0.0.3",
		"10.0.0.1/31":    "<nil>",
		"10.0.0.1/32":    "<nil>",
		"fd00::1/64":     "<nil>",
	} {
		ip, network, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatal(err)
		}
		network.IP = ip // as returned by net.Interface.Addrs()
		if got := broadcastAddress(network).String(); got != want {
			t.Errorf("%s: got %s, want %s", cidr, got, want)
		}
	}
}
