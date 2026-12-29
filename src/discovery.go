package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net"
	"os"
	"runtime"
	"slices"
	"strings"

	"github.com/betamos/zeroconf"
)

// DISCOVERY_SERVICE_TYPE is the DNS-SD service searched by the clients (sleep-on-lan-companion)
const DISCOVERY_SERVICE_TYPE = "_sleep-on-lan._tcp"

// A DNS label is limited to 63 bytes, and also contains the beginning of the identifier
const maxAnnouncedHostname = 50

// Identity allows clients to recognize a host, even if its IP changes
type Identity struct {
	Id       string
	Hostname string
}

// newIdentity computes a stable identifier, as nothing is stored on disk.
// It relies on the lowest MAC address assigned by a manufacturer : the other ones (docker, random WiFi addresses...) may change at any time.
// The host name is needed too, as some virtual network cards have the same address on all computers
func newIdentity(hostname string, addresses []net.HardwareAddr) Identity {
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
	// Without the domain, which may depend on the current network
	name, _, _ := strings.Cut(hostname, ".")
	hash := sha256.Sum256([]byte(strings.ToLower(name) + "|" + lowest.String()))
	return Identity{Id: hex.EncodeToString(hash[:])[:12], Hostname: cmp.Or(name, "unknown")}
}

func localIdentity() Identity {
	hostname, err := os.Hostname()
	if err != nil {
		logger.Warningf("Can't retrieve the host name : %v", err)
	}
	var addresses []net.HardwareAddr
	for _, inter := range GetInterfaces() {
		addresses = append(addresses, inter.HardwareAddr)
	}
	return newIdentity(hostname, addresses)
}

// newDiscoveryService describes what is announced. Everybody on the network can read it : no command and no credential
func (d *Daemon) newDiscoveryService(port int) *zeroconf.Service {
	name := d.identity.Hostname
	if len(name) > maxAnnouncedHostname {
		name = strings.ToValidUTF8(name[:maxAnnouncedHostname], "")
	}
	// The identifier avoids conflicts between hosts having the same name, as the library does not handle them
	service := zeroconf.NewService(zeroconf.NewType(DISCOVERY_SERVICE_TYPE), fmt.Sprintf("%s (%s)", name, d.identity.Id[:6]), uint16(port))
	// Not the real host name, which may already be published by the system (avahi, Bonjour...)
	service.Hostname = "sol-" + d.identity.Id + ".local"
	service.Text = []string{
		"txtvers=1",
		"id=" + d.identity.Id,
		"name=" + name,
		"os=" + runtime.GOOS,
		"version=" + Version.GetVersion(),
		"auth=" + d.conf.Auth.modes(),
	}
	return service
}

// announce publishes the HTTP listener on the local network (mDNS / DNS-SD) until ctx is cancelled.
// Discovery is optional : an error is logged but has no other consequence
func (d *Daemon) announce(ctx context.Context, port int) {
	if !d.conf.Discovery.Active || !d.announced.CompareAndSwap(false, true) {
		return
	}
	service := d.newDiscoveryService(port)
	open := func(network string) (*zeroconf.Client, error) {
		return zeroconf.New().Logger(slog.New(logger.handler)).Network(network).Publish(service).Open()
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
	logger.Infof("Daemon announced on the local network as [%s], port [%s]", colorer.Green(service.String()), colorer.Green(port))

	previousTime, previousNetwork := d.now(), describeNetwork()
	for wait(ctx, RESUME_CHECK_PERIOD) == nil {
		now, network := d.now(), describeNetwork()
		if network != previousNetwork || hasResumed(previousTime, now) {
			logger.Debugf("Network changed or computer resumed, announcing the daemon again")
			client.Reload()
		}
		previousTime, previousNetwork = now, network
	}
}

// describeNetwork returns a text that changes with the state or the addresses of the interfaces
func describeNetwork() string {
	var result strings.Builder
	for _, inter := range GetInterfaces() {
		addresses, _ := inter.Addrs()
		fmt.Fprintln(&result, inter.Index, inter.Name, inter.Flags, addresses)
	}
	return result.String()
}
