package main

import (
	"cmp"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strings"
)

// Nature of a network interface. Values are exposed by the HTTP listener
const (
	KIND_LOOPBACK = "loopback"
	KIND_DOCKER   = "docker"
	KIND_VPN      = "vpn"
	KIND_VIRTUAL  = "virtual"  // virtual machines, other containers...
	KIND_STANDARD = "standard" // nothing special recognized : usually a real network card
)

// Reachability of an IP address. Values are exposed by the HTTP listener
const (
	SCOPE_LOOPBACK   = "loopback"
	SCOPE_LINK_LOCAL = "link-local"
	SCOPE_PRIVATE    = "private"
	SCOPE_PUBLIC     = "public"
)

// The system does not tell what created an interface, only its name is significant
var (
	// Networks created by docker are named after their identifier, whereas "br-lan" or "br0" are usually bridges of the user
	dockerInterface  = regexp.MustCompile(`^(docker.*|br-[0-9a-f]{12})$`)
	vpnInterface     = regexp.MustCompile(`^(tun|tap|utun|wg|ppp|ipsec|tailscale|zt|nordlynx|proton|wireguard|openvpn)`)
	virtualInterface = regexp.MustCompile(`^(veth|virbr|vnet|vmnet|vboxnet|lxc|lxdbr|incusbr|podman|cni|flannel|cali|dummy|bridge1\d\d$|vethernet|vmware|virtualbox)`)
)

// 100.64.0.0/10 (RFC 6598), used by internet providers and some VPN : not reachable from the internet
var sharedAddresses = netip.MustParsePrefix("100.64.0.0/10")

// LocalAddress is an IP address of this host, with what is known about it
type LocalAddress struct {
	Network    netip.Prefix // IP address and size of its network
	Interface  string
	MacAddress string
	Kind       string
	Running    bool // the interface has a link, whereas an "up" one may have no cable or no container
	Main       bool // used by default to reach other networks. At most one by IP version
}

// Version returns "ipv4" or "ipv6"
func (a LocalAddress) Version() string {
	if a.Network.Addr().Is4() {
		return "ipv4"
	}
	return "ipv6"
}

func (a LocalAddress) Scope() string {
	ip := a.Network.Addr()
	switch {
	case ip.IsLoopback():
		return SCOPE_LOOPBACK
	case ip.IsLinkLocalUnicast():
		return SCOPE_LINK_LOCAL
	case ip.IsPrivate() || sharedAddresses.Contains(ip):
		return SCOPE_PRIVATE
	}
	return SCOPE_PUBLIC
}

// isReachable tells whether other computers may use this address : not the ones of docker, virtual machines, interfaces without link...
func (a LocalAddress) isReachable() bool {
	return a.Running && (a.Kind == KIND_STANDARD || a.Main)
}

func interfaceKind(name string, flags net.Flags) string {
	name = strings.ToLower(name)
	switch {
	case flags&net.FlagLoopback != 0:
		return KIND_LOOPBACK
	case dockerInterface.MatchString(name):
		return KIND_DOCKER
	case virtualInterface.MatchString(name):
		return KIND_VIRTUAL
	case vpnInterface.MatchString(name) || flags&net.FlagPointToPoint != 0:
		return KIND_VPN
	}
	return KIND_STANDARD
}

// newLocalAddresses describes the addresses of one interface. mainIPs are the results of findMainIPs
func newLocalAddresses(inter net.Interface, addresses []net.Addr, mainIPs []netip.Addr) []LocalAddress {
	var result []LocalAddress
	for _, address := range addresses {
		network, ok := address.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(network.IP)
		if !ok {
			continue
		}
		ip = ip.Unmap()
		ones, _ := network.Mask.Size()
		result = append(result, LocalAddress{
			Network:    netip.PrefixFrom(ip, ones),
			Interface:  inter.Name,
			MacAddress: inter.HardwareAddr.String(),
			Kind:       interfaceKind(inter.Name, inter.Flags),
			Running:    inter.Flags&net.FlagRunning != 0,
			Main:       slices.Contains(mainIPs, ip),
		})
	}
	return result
}

// findMainIPs returns the addresses that the system uses to reach other networks : none without a default route,
// and the one of the VPN if there is one that receives all the traffic
func findMainIPs() []netip.Addr {
	var result []netip.Addr
	// Addresses reserved for documentation. Nothing is sent : "connecting" an UDP socket only selects the route
	for _, target := range []string{"192.0.2.1:9", "[2001:db8::1]:9"} {
		connection, err := net.Dial("udp", target)
		if err != nil {
			continue
		}
		if local, ok := connection.LocalAddr().(*net.UDPAddr); ok {
			result = append(result, local.AddrPort().Addr().Unmap().WithZone(""))
		}
		connection.Close()
	}
	return result
}

// LocalAddresses returns all the IP addresses of this host, always in the same order
func LocalAddresses() []LocalAddress {
	var result []LocalAddress
	mainIPs := findMainIPs()
	for _, inter := range GetInterfaces() {
		addresses, err := inter.Addrs()
		if err != nil {
			logger.Warningf("Can't read the addresses of the interface [%s] : %v", colorer.Yellow(inter.Name), err)
			continue
		}
		result = append(result, newLocalAddresses(inter, addresses, mainIPs)...)
	}
	slices.SortStableFunc(result, func(a, b LocalAddress) int { return cmp.Compare(a.Network.String(), b.Network.String()) })
	return result
}
