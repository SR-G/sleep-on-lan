package main

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/betamos/zeroconf"
)

// DISCOVERY_SERVICE_TYPE is the DNS-SD service searched by the clients (sleep-on-lan-companion)
const DISCOVERY_SERVICE_TYPE = "_sleep-on-lan._tcp"

const (
	MAX_ID_LENGTH = 32

	// A DNS label is limited to 63 bytes. The name of the announcement contains both the host name and the identifier
	maxAnnouncedHostname = 50
	maxAnnouncedOsName   = 50
	maxInstanceHostname  = 63 - MAX_ID_LENGTH - len(" ()")
)

// Also used in a DNS name
var validId = regexp.MustCompile(fmt.Sprintf(`^[A-Za-z0-9][A-Za-z0-9_-]{0,%d}$`, MAX_ID_LENGTH-1))

// Identity allows clients to recognize a host, even if its IP or its name changes
type Identity struct {
	Id       string
	Hostname string
	OsName   string // for display only ("Arch Linux", "Windows 11 Pro"...), empty if unknown
}

// localName is the name announced with mDNS, for which the self-signed authority is also valid
func (i Identity) localName() string { return "sol-" + i.Id + ".local" }

// newIdentity uses the configured identifier if there is a valid one, the identifier of the operating system otherwise,
// and at last the host name and a MAC address
func newIdentity(configuredId, machineId, hostname string, addresses []net.HardwareAddr) Identity {
	// Without the domain, which may depend on the current network
	name, _, _ := strings.Cut(hostname, ".")
	id := configuredId
	if !validId.MatchString(id) {
		if id = hashMachineId(machineId); id == "" {
			id = hashNetworkIdentity(name, addresses)
		}
	}
	return Identity{Id: id, Hostname: cmp.Or(name, "unknown")}
}

// hashMachineId returns an empty string if the identifier is not usable (a container may have none, for example).
// The identifier of the system must not be exposed on the network, hence the hash which is specific to this program (see machine-id(5))
func hashMachineId(machineId string) string {
	normalized := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(machineId), "-", ""))
	content, err := hex.DecodeString(normalized)
	if err != nil || len(content) != 16 || strings.Count(normalized, normalized[:1]) == len(normalized) {
		return ""
	}
	mac := hmac.New(sha256.New, content)
	mac.Write([]byte("sleep-on-lan"))
	return hex.EncodeToString(mac.Sum(nil))[:12]
}

// hashNetworkIdentity relies on the lowest MAC address assigned by a manufacturer : the other ones (docker, random WiFi addresses...) may change at any time.
// The host name is needed too, as some virtual network cards have the same address on all computers
func hashNetworkIdentity(name string, addresses []net.HardwareAddr) string {
	var lowest net.HardwareAddr
	for _, address := range addresses {
		// 0x01 = multicast, 0x02 = locally administered
		if len(address) != 6 || address[0]&0x03 != 0 || slices.Equal(address, make(net.HardwareAddr, 6)) {
			continue
		}
		if lowest == nil || slices.Compare(address, lowest) < 0 {
			lowest = address
		}
	}
	hash := sha256.Sum256([]byte(strings.ToLower(name) + "|" + lowest.String()))
	return hex.EncodeToString(hash[:])[:12]
}

func localIdentity(configuredId string) Identity {
	hostname, err := os.Hostname()
	if err != nil {
		logger.Warningf("Can't retrieve the host name : %v", err)
	}
	machineId, err := readMachineId()
	if err != nil {
		logger.Debugf("Can't read the identifier of the operating system : %v", err)
	}
	var addresses []net.HardwareAddr
	for _, inter := range GetInterfaces() {
		addresses = append(addresses, inter.HardwareAddr)
	}
	identity := newIdentity(configuredId, machineId, hostname, addresses)
	if identity.OsName, err = readOsName(); err != nil {
		logger.Debugf("Can't read the name of the operating system : %v", err)
	}
	return identity
}

// truncate keeps at most size bytes, without cutting a character
func truncate(value string, size int) string {
	if len(value) <= size {
		return value
	}
	return strings.ToValidUTF8(value[:size], "")
}

// newDiscoveryService describes what is announced. Everybody on the network can read it : no command and no credential
func (d *Daemon) newDiscoveryService(port int) *zeroconf.Service {
	// The identifier avoids conflicts between hosts having the same name, as the library does not handle them
	service := zeroconf.NewService(zeroconf.NewType(DISCOVERY_SERVICE_TYPE), fmt.Sprintf("%s (%s)", truncate(d.identity.Hostname, maxInstanceHostname), d.identity.Id), uint16(port))
	// Not the real host name, which may already be published by the system (avahi, Bonjour...)
	service.Hostname = d.identity.localName()
	service.Text = []string{
		"txtvers=1",
		"id=" + d.identity.Id,
		"name=" + truncate(d.identity.Hostname, maxAnnouncedHostname),
		"os=" + runtime.GOOS,
		"version=" + Version.GetVersion(),
		"auth=" + strings.Join(d.conf.Auth.modes(), ","),
	}
	if d.identity.OsName != "" {
		service.Text = append(service.Text, "osname="+truncate(d.identity.OsName, maxAnnouncedOsName))
	}
	if port := d.httpsPort.Load(); port != 0 {
		service.Text = append(service.Text, "https="+strconv.Itoa(int(port)))
		// Other certificates are verified in the usual way, and change when they are renewed
		if d.certificate.fingerprint != "" {
			service.Text = append(service.Text, "certsha256="+d.certificate.fingerprint)
		}
	}
	return service
}

// announce publishes the HTTP listener on the local network (mDNS / DNS-SD) until ctx is cancelled.
// Discovery is optional : an error is logged but has no other consequence
func (d *Daemon) announce(ctx context.Context, port int) {
	if !d.conf.Discovery.Active || !d.announced.CompareAndSwap(false, true) {
		return
	}
	// Very short, only the time to open the ports
	d.httpsStarting.Wait()
	service := d.newDiscoveryService(port)
	open := func(network string) (*zeroconf.Client, error) {
		return zeroconf.New().Logger(slog.New(logger.handler)).Network(network).
			Interfaces(func() ([]net.Interface, error) { return announcedInterfaces(GetInterfaces(), LocalAddresses()), nil }).
			InterfaceAddrs(func(inter *net.Interface) ([]net.Addr, error) {
				return announcedAddresses(inter.Name, LocalAddresses()), nil
			}).
			Publish(service).Open()
	}
	client, err := open("udp")
	if err != nil {
		// Fails as a whole if IPv6 is disabled
		logger.Debugf("Can't announce the daemon with IPv6, now trying with IPv4 only : %v", err)
		client, err = open("udp4")
	}
	if err != nil {
		logger.Warningf("Daemon can't be announced on the local network (it will however continue) : %s", colorer.Yellow(err.Error()))
		return
	}
	defer client.Close()
	logger.Infof("Daemon announced on the local network as [%s], port [%s], addresses [%s]", colorer.Green(service.String()), colorer.Green(port), colorer.Green(describeAnnounced()))

	previousTime, previousNetwork := d.now(), describeNetwork(GetInterfaces(), LocalAddresses())
	for wait(ctx, RESUME_CHECK_PERIOD) == nil {
		now, network := d.now(), describeNetwork(GetInterfaces(), LocalAddresses())
		if network != previousNetwork || hasResumed(previousTime, now) {
			client.Reload()
			logger.Infof("Network changed or computer resumed, daemon announced again with addresses [%s]", colorer.Green(describeAnnounced()))
		}
		previousTime, previousNetwork = now, network
	}
}

// announcedInterfaces excludes the interfaces that other computers can't reach (docker, virtual machines, no link...),
// as clients may otherwise use their addresses. All of them are kept if there is nothing better
func announcedInterfaces(interfaces []net.Interface, addresses []LocalAddress) []net.Interface {
	var result []net.Interface
	for _, inter := range interfaces {
		if inter.Flags&net.FlagMulticast != 0 && slices.ContainsFunc(addresses, func(address LocalAddress) bool {
			return address.Interface == inter.Name && address.isReachable()
		}) {
			result = append(result, inter)
		}
	}
	if len(result) == 0 {
		return interfaces
	}
	return result
}

// announcedAddresses returns at most one IPv4 address, one IPv6 address and one link-local IPv6 address, the main ones if possible.
// With several ones, the library would ignore the first one, which is usually the main one
func announcedAddresses(name string, addresses []LocalAddress) []net.Addr {
	var ipv4, ipv6, linkLocal *LocalAddress
	for _, address := range addresses {
		if address.Interface != name {
			continue
		}
		selected := &ipv4
		if address.Network.Addr().Is6() {
			selected = &ipv6
			if address.Scope() == SCOPE_LINK_LOCAL {
				selected = &linkLocal
			}
		}
		// 169.254.x.x is only used if there is no other IPv4 address
		if *selected == nil || address.Main || (!(*selected).Main && (*selected).Scope() == SCOPE_LINK_LOCAL && address.Scope() != SCOPE_LINK_LOCAL) {
			*selected = &address
		}
	}
	var result []net.Addr
	for _, address := range []*LocalAddress{ipv4, ipv6, linkLocal} {
		if address != nil {
			ip := address.Network.Addr()
			result = append(result, &net.IPNet{IP: ip.AsSlice(), Mask: net.CIDRMask(address.Network.Bits(), ip.BitLen())})
		}
	}
	return result
}

// describeAnnounced returns the announced addresses, for the logs
func describeAnnounced() string {
	var result []string
	addresses := LocalAddresses()
	for _, inter := range announcedInterfaces(GetInterfaces(), addresses) {
		// Same ones as the library
		if inter.Flags&net.FlagUp == 0 || inter.Flags&net.FlagMulticast == 0 {
			continue
		}
		for _, address := range announcedAddresses(inter.Name, addresses) {
			result = append(result, address.(*net.IPNet).IP.String())
		}
	}
	return cmp.Or(strings.Join(result, ", "), "none")
}

// describeNetwork returns a text that changes with the announced interfaces or addresses. The other interfaces are ignored,
// as the ones of docker change each time a container starts or stops
func describeNetwork(interfaces []net.Interface, addresses []LocalAddress) string {
	var result strings.Builder
	for _, inter := range announcedInterfaces(interfaces, addresses) {
		fmt.Fprintln(&result, inter.Index, inter.Name, inter.Flags, announcedAddresses(inter.Name, addresses))
	}
	return result.String()
}
