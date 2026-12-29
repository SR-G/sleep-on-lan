package main

import (
	"encoding/json"
	"net"
	"net/netip"
	"strings"
	"testing"
)

func TestInterfaceKind(t *testing.T) {
	const up = net.FlagUp | net.FlagBroadcast | net.FlagMulticast
	for _, test := range []struct {
		name  string
		flags net.Flags
		want  string
	}{
		{"lo", net.FlagUp | net.FlagLoopback, KIND_LOOPBACK},
		{"Loopback Pseudo-Interface 1", net.FlagUp | net.FlagLoopback, KIND_LOOPBACK},
		{"docker0", up, KIND_DOCKER},
		{"docker_gwbridge", up, KIND_DOCKER},
		{"br-1de0bf2941e5", up, KIND_DOCKER},
		{"br-lan", up, KIND_STANDARD},
		{"br0", up, KIND_STANDARD},
		{"veth12ab34c", up, KIND_VIRTUAL},
		{"virbr0", up, KIND_VIRTUAL},
		{"vEthernet (WSL)", up, KIND_VIRTUAL},
		{"VMware Network Adapter VMnet8", up, KIND_VIRTUAL},
		{"bridge100", up, KIND_VIRTUAL},
		{"wg0", up, KIND_VPN},
		{"utun3", up, KIND_VPN},
		{"company", net.FlagUp | net.FlagPointToPoint, KIND_VPN},
		{"enp5s0", up, KIND_STANDARD},
		{"wlo1", up, KIND_STANDARD},
		{"en0", up, KIND_STANDARD},
		{"Ethernet", up, KIND_STANDARD},
		{"Wi-Fi", up, KIND_STANDARD},
	} {
		if got := interfaceKind(test.name, test.flags); got != test.want {
			t.Errorf("%s: got %s, want %s", test.name, got, test.want)
		}
	}
}

func TestLocalAddresses(t *testing.T) {
	inter := net.Interface{Name: "enp5s0", Flags: net.FlagUp | net.FlagRunning, HardwareAddr: parseMACs(t, "00:11:22:33:44:55")[0]}
	mainIPs := []netip.Addr{netip.MustParseAddr("192.168.8.5")}
	for _, test := range []struct{ cidr, version, scope string }{
		{"192.168.8.5/24", "ipv4", SCOPE_PRIVATE},
		{"172.17.0.1/16", "ipv4", SCOPE_PRIVATE},
		{"100.100.1.2/32", "ipv4", SCOPE_PRIVATE},
		{"169.254.1.2/16", "ipv4", SCOPE_LINK_LOCAL},
		{"127.0.0.1/8", "ipv4", SCOPE_LOOPBACK},
		{"8.8.8.8/24", "ipv4", SCOPE_PUBLIC},
		{"::1/128", "ipv6", SCOPE_LOOPBACK},
		{"fe80::1/64", "ipv6", SCOPE_LINK_LOCAL},
		{"fd00::1/64", "ipv6", SCOPE_PRIVATE},
		{"2a01::1/64", "ipv6", SCOPE_PUBLIC},
	} {
		ip, network, err := net.ParseCIDR(test.cidr)
		if err != nil {
			t.Fatal(err)
		}
		network.IP = ip // as returned by net.Interface.Addrs()
		got := newLocalAddresses(inter, []net.Addr{network}, mainIPs)
		if len(got) != 1 {
			t.Fatalf("%s: got %+v", test.cidr, got)
		}
		address := got[0]
		if address.Network.String() != test.cidr || address.Version() != test.version || address.Scope() != test.scope {
			t.Errorf("%s: got %s, %s, %s", test.cidr, address.Network, address.Version(), address.Scope())
		}
		if address.Main != (test.cidr == "192.168.8.5/24") || !address.Running || address.Interface != "enp5s0" || address.MacAddress != "00:11:22:33:44:55" {
			t.Errorf("%s: got %+v", test.cidr, address)
		}
	}
	inter.Flags = net.FlagUp
	if got := newLocalAddresses(inter, []net.Addr{&net.IPNet{IP: net.IPv4(10, 0, 0, 1), Mask: net.CIDRMask(8, 32)}}, nil); got[0].Running || got[0].Main {
		t.Errorf("got %+v without link", got)
	}
}

func TestIndexDescribesAddresses(t *testing.T) {
	d := NewDaemon(testConfiguration(), newFakeRunner())
	var result RestResult
	if err := json.Unmarshal(request(t.Context(), d, "/?format=JSON", nil).Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	for _, host := range result.Hosts.Hosts {
		if host.Ip == "127.0.0.1/8" && (host.Version != "ipv4" || host.Scope != SCOPE_LOOPBACK || host.Kind != KIND_LOOPBACK || host.Interface == "") {
			t.Errorf("got %+v", host)
		}
	}
	if body := request(t.Context(), d, "/", nil).Body.String(); len(result.Hosts.Hosts) > 0 && !strings.Contains(body, ` kind="`) {
		t.Errorf("got %s", body)
	}
}
