package main

import (
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func parseMACs(t *testing.T, values ...string) []net.HardwareAddr {
	t.Helper()
	var result []net.HardwareAddr
	for _, value := range values {
		mac, err := net.ParseMAC(value)
		if err != nil {
			t.Fatal(err)
		}
		result = append(result, mac)
	}
	return result
}

const TEST_MACHINE_ID = "0123456789abcdef0123456789abcdef"

func TestIdentity(t *testing.T) {
	macs := parseMACs(t, "00:11:22:33:44:55")
	reference := newIdentity("", TEST_MACHINE_ID, "nas", macs)
	if !validId.MatchString(reference.Id) || len(reference.Id) != 12 || strings.Contains(TEST_MACHINE_ID, reference.Id) || reference.Hostname != "nas" {
		t.Fatalf("got %+v", reference)
	}
	fallback := newIdentity("", "", "nas", macs)
	for _, test := range []struct {
		name                string
		configured, machine string
		hostname            string
		want                string
	}{
		{"renamed host", "", TEST_MACHINE_ID, "pc", reference.Id},
		{"windows format", "", "01234567-89AB-CDEF-0123-456789ABCDEF\n", "nas", reference.Id},
		{"configured", "Living_room-1", TEST_MACHINE_ID, "nas", "Living_room-1"},
		{"invalid configured one", "living room", TEST_MACHINE_ID, "nas", reference.Id},
		{"system not initialized", "", "uninitialized\n", "nas", fallback.Id},
		{"empty system identifier", "", strings.Repeat("0", 32), "nas", fallback.Id},
	} {
		t.Run(test.name, func(t *testing.T) {
			// Network cards must only be used by the fallback
			if got := newIdentity(test.configured, test.machine, test.hostname, macs); got.Id != test.want {
				t.Errorf("got %s, want %s", got.Id, test.want)
			}
		})
	}
	if other := newIdentity("", strings.Repeat("ab", 16), "nas", macs); other.Id == reference.Id || fallback.Id == reference.Id {
		t.Error("same identifier for different hosts")
	}
	if got := newIdentity("", "", "", nil); got.Id == "" || got.Hostname == "" {
		t.Errorf("got %+v without anything", got)
	}
}

func TestConfiguredIdentifier(t *testing.T) {
	for id, valid := range map[string]bool{
		"": true, "a": true, "0123456789ab": true, "Living_room-1": true, strings.Repeat("a", MAX_ID_LENGTH): true,
		strings.Repeat("a", MAX_ID_LENGTH+1): false, "living room": false, "a.b": false, "-a": false, "é": false, "a\n": false,
	} {
		conf := testConfiguration()
		conf.Id = id
		problems, _ := conf.Validate()
		if strings.Contains(strings.Join(problems, "\n"), "invalid identifier") == valid {
			t.Errorf("%q: got problems %q", id, problems)
		}
		if got := NewDaemon(conf, newFakeRunner()).identity.Id; (got == id) != (valid && id != "") {
			t.Errorf("%q: got identifier %s", id, got)
		}
	}
}

func TestNetworkIdentity(t *testing.T) {
	const physical, other, docker = "00:11:22:33:44:55", "a0:11:22:33:44:55", "02:42:00:00:00:01"
	reference := newIdentity("", "", "nas", parseMACs(t, physical))
	tests := []struct {
		name     string
		hostname string
		macs     []string
		same     bool
	}{
		{"order, local and empty addresses ignored", "nas", []string{docker, other, physical, "00:00:00:00:00:00"}, true},
		{"domain and case ignored", "NAS.local", []string{physical}, true},
		{"same virtual card on another host", "pc", []string{physical}, false},
		{"other card", "nas", []string{other}, false},
		{"no usable address", "nas", []string{docker}, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := newIdentity("", "", test.hostname, parseMACs(t, test.macs...))
			if (got.Id == reference.Id) != test.same {
				t.Errorf("got id %s, reference is %s", got.Id, reference.Id)
			}
		})
	}
}

func TestDiscoveryService(t *testing.T) {
	basic := AuthConfiguration{Login: "john", Password: "s3cret"}
	for _, test := range []struct {
		auth AuthConfiguration
		want string
	}{
		{AuthConfiguration{}, "auth=none"},
		{basic, "auth=basic"},
		{AuthConfiguration{Key: "k3y"}, "auth=key"},
		{AuthConfiguration{Login: basic.Login, Password: basic.Password, Key: "k3y"}, "auth=basic,key"},
	} {
		conf := testConfiguration()
		conf.Auth = test.auth
		d := NewDaemon(conf, newFakeRunner())
		d.identity = newIdentity(strings.Repeat("a", MAX_ID_LENGTH), "", strings.Repeat("é", 40), nil)
		service := d.newDiscoveryService(1234)
		if !strings.Contains(service.Name, d.identity.Id) {
			t.Errorf("identifier truncated in %s", service.Name)
		}
		if !slices.Contains(service.Text, test.want) || !slices.Contains(service.Text, "id="+d.identity.Id) {
			t.Errorf("got %q, want %s", service.Text, test.want)
		}
		if service.Port != 1234 || len(service.Name) > 63 || service.Validate() != nil {
			t.Errorf("invalid service %+v", service)
		}
		for _, secret := range []string{"john", "s3cret", "k3y", "halt"} {
			if strings.Contains(strings.Join(service.Text, " "), secret) {
				t.Errorf("%s found in %q", secret, service.Text)
			}
		}
	}
}

func TestDescribeNetwork(t *testing.T) {
	const up = net.FlagUp | net.FlagBroadcast | net.FlagMulticast
	const running = up | net.FlagRunning
	describe := func(ethernetFlags net.Flags, ethernet, main string, others ...string) string {
		mainIPs := []netip.Addr{netip.MustParseAddr(main)}
		inter := net.Interface{Index: 2, Name: "enp5s0", Flags: ethernetFlags}
		wifi := net.Interface{Index: 3, Name: "wlo1", Flags: running}
		interfaces := []net.Interface{inter, wifi}
		addresses := append(newLocalAddresses(inter, parseNetworks(t, ethernet), mainIPs), newLocalAddresses(wifi, parseNetworks(t, "192.168.9.5/24"), mainIPs)...)
		for idx, name := range others {
			other := net.Interface{Index: 10 + idx, Name: name, Flags: running}
			interfaces = append(interfaces, other)
			addresses = append(addresses, newLocalAddresses(other, parseNetworks(t, "172.17.0.1/16"), mainIPs)...)
		}
		return describeNetwork(interfaces, addresses)
	}
	reference := describe(running, "192.168.8.5/24", "192.168.8.5")
	if got := describe(running, "192.168.8.5/24", "192.168.8.5", "docker0", "veth12ab34c"); got != reference {
		t.Errorf("containers must be ignored : got %q, want %q", got, reference)
	}
	for name, got := range map[string]string{
		"new address": describe(running, "192.168.8.6/24", "192.168.9.5"),
		"unplugged":   describe(up, "192.168.8.5/24", "192.168.9.5"),
	} {
		if got == reference {
			t.Errorf("%s : change not detected in %q", name, got)
		}
	}
}

func TestAnnouncedInterfaces(t *testing.T) {
	const up = net.FlagUp | net.FlagBroadcast | net.FlagMulticast
	const running = up | net.FlagRunning
	type card struct {
		name  string
		flags net.Flags
		cidr  string
	}
	loopback := card{"lo", net.FlagUp | net.FlagLoopback | net.FlagRunning, "127.0.0.1/8"}
	docker := card{"docker0", running, "172.17.0.1/16"}
	ethernet := card{"enp5s0", running, "192.168.8.5/24"}
	for _, test := range []struct {
		name  string
		main  string
		cards []card
		want  []string
	}{
		{"docker without container", "192.168.8.5", []card{loopback, {"docker0", up, "172.17.0.1/16"}, ethernet}, []string{"enp5s0"}},
		{"docker with a container", "192.168.8.5", []card{loopback, docker, ethernet}, []string{"enp5s0"}},
		{"two networks", "192.168.8.5", []card{ethernet, {"wlo1", running, "192.168.9.5/24"}}, []string{"enp5s0", "wlo1"}},
		{"unplugged", "192.168.9.5", []card{{"enp5s0", up, "192.168.8.5/24"}, {"wlo1", running, "192.168.9.5/24"}}, []string{"wlo1"}},
		{"virtual switch used as main interface", "192.168.8.5", []card{docker, {"vEthernet (External)", running, "192.168.8.5/24"}}, []string{"vEthernet (External)"}},
		{"main VPN without multicast", "10.8.0.2", []card{ethernet, {"tun0", net.FlagUp | net.FlagRunning | net.FlagPointToPoint, "10.8.0.2/24"}}, []string{"enp5s0"}},
		{"no default route", "", []card{docker, ethernet}, []string{"enp5s0"}},
		{"nothing better", "", []card{loopback, docker}, []string{"lo", "docker0"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var mainIPs []netip.Addr
			if test.main != "" {
				mainIPs = append(mainIPs, netip.MustParseAddr(test.main))
			}
			var interfaces []net.Interface
			var addresses []LocalAddress
			for _, card := range test.cards {
				inter := net.Interface{Name: card.name, Flags: card.flags}
				interfaces = append(interfaces, inter)
				addresses = append(addresses, newLocalAddresses(inter, parseNetworks(t, card.cidr), mainIPs)...)
			}
			var got []string
			for _, inter := range announcedInterfaces(interfaces, addresses) {
				got = append(got, inter.Name)
			}
			if !slices.Equal(got, test.want) {
				t.Errorf("got %q, want %q", got, test.want)
			}
		})
	}
}

func parseNetworks(t *testing.T, cidrs ...string) []net.Addr {
	t.Helper()
	var result []net.Addr
	for _, cidr := range cidrs {
		ip, network, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatal(err)
		}
		network.IP = ip // as returned by net.Interface.Addrs()
		result = append(result, network)
	}
	return result
}

func TestAnnouncedAddresses(t *testing.T) {
	for _, test := range []struct {
		main  string
		cidrs []string
		want  string
	}{
		{"192.168.8.5", []string{"192.168.8.5/24", "192.168.8.6/24", "fd00::1/64", "fe80::1/64"}, "192.168.8.5/24 fd00::1/64 fe80::1/64"},
		{"192.168.8.6", []string{"192.168.8.5/24", "192.168.8.6/24", "192.168.8.7/24"}, "192.168.8.6/24"},
		{"10.0.0.1", []string{"169.254.1.1/16", "192.168.8.5/24"}, "192.168.8.5/24"},
		{"10.0.0.1", []string{"169.254.1.1/16"}, "169.254.1.1/16"},
		{"10.0.0.1", nil, ""},
	} {
		addresses := newLocalAddresses(net.Interface{Name: "eth0"}, parseNetworks(t, test.cidrs...), []netip.Addr{netip.MustParseAddr(test.main)})
		addresses = append(addresses, newLocalAddresses(net.Interface{Name: "other"}, parseNetworks(t, "10.0.0.1/8"), nil)...)
		var got []string
		for _, address := range announcedAddresses("eth0", addresses) {
			got = append(got, address.String())
		}
		if strings.Join(got, " ") != test.want {
			t.Errorf("%q: got %q, want %s", test.cidrs, got, test.want)
		}
	}
}
