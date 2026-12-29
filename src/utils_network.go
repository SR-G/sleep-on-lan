package main

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
)

func ExternalIP() (string, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "", err
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue // interface down
		}
		if iface.Flags&net.FlagLoopback != 0 {
			continue // loopback interface
		}
		addrs, err := iface.Addrs()
		if err != nil {
			return "", err
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			ip = ip.To4()
			if ip == nil {
				continue // not an ipv4 address
			}
			return ip.String(), nil
		}
	}
	return "", errors.New("are you connected to the network?")
}

// Use the net library to return all Interfaces
// and capture any errors.
func GetInterfaces() []net.Interface {
	interfaces, err := net.Interfaces()
	if err != nil {
		logger.Errorf("Unable to get interfaces : " + err.Error())
	}
	return interfaces
}

// Use the net library to get Interface by Index number
// and capture any errors.
func GetInterfaceByIndex(index int) (*net.Interface, error) {
	iface, err := net.InterfaceByIndex(index)
	if err != nil {
		return nil, errors.New("Unable to get interface by index : " + err.Error())
	}
	return iface, nil
}

// Use the net library to get Interface by Name
// and capture any errors
func GetInterfaceByName(name string) *net.Interface {
	iface, err := net.InterfaceByName(name)
	if err != nil {
		panic("Unable to get interface by name")
	}
	return iface
}

// Using the net library we will loop over all interfaces
// looking for the interface with matching mac_address.
func GetInterfaceByHardwareAddress(mac string) (net.Interface, error) {
	interfaces := GetInterfaces()
	for _, iface := range interfaces {
		if strings.EqualFold(mac, iface.HardwareAddr.String()) {
			return iface, nil
		}
	}
	panic("Unable to find interface with Hardware Address.")
}

// Use a MAC address to form a magic packet
// macAddr form 12:34:56:78:9a:bc
func EncodeMagicPacket(macAddr string) (MagicPacket, error) {
	macBytes, err := net.ParseMAC(macAddr)
	if err != nil {
		return nil, err
	}
	// ParseMAC also accepts longer addresses (EUI-64, InfiniBand)
	if len(macBytes) != 6 {
		return nil, fmt.Errorf("invalid MAC address [%s], 6 bytes are expected", macAddr)
	}

	b := []uint8{255, 255, 255, 255, 255, 255}
	for i := 0; i < 16; i++ {
		b = append(b, macBytes...)
	}

	return MagicPacket(b), nil
}

// broadcastAddress returns the broadcast address of an IPv4 network, or nil if there is none (IPv6, /31 and /32)
func broadcastAddress(network *net.IPNet) net.IP {
	ip := network.IP.To4()
	ones, bits := network.Mask.Size()
	if ip == nil || bits != 32 || ones > 30 {
		return nil
	}
	result := make(net.IP, len(ip))
	for i := range ip {
		result[i] = ip[i] | ^network.Mask[i]
	}
	return result
}

// localBroadcastAddresses returns the broadcast addresses of all the active local networks
func localBroadcastAddresses() []string {
	var result []string
	for _, inter := range GetInterfaces() {
		if inter.Flags&net.FlagUp == 0 || inter.Flags&net.FlagBroadcast == 0 || inter.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, _ := inter.Addrs()
		for _, addr := range addresses {
			if network, ok := addr.(*net.IPNet); ok {
				if broadcast := broadcastAddress(network); broadcast != nil && !slices.Contains(result, broadcast.String()) {
					result = append(result, broadcast.String())
				}
			}
		}
	}
	return result
}

// wakeOnLan sends a magic packet to the given broadcast address or, if empty, on all local networks.
// In that case, an error is only returned if nothing could be sent
func wakeOnLan(mac string, broadcastIP string) error {
	magicPacket, err := EncodeMagicPacket(mac)
	if err != nil {
		return err
	}
	if broadcastIP != "" {
		return magicPacket.Wake(broadcastIP)
	}
	addresses := localBroadcastAddresses()
	if len(addresses) == 0 {
		return errors.New("no local network with a broadcast address")
	}
	var errs []error
	for _, address := range addresses {
		if err := magicPacket.Wake(address); err != nil {
			logger.Warningf("Magic packet not sent to [%s] : %v", colorer.Yellow(address), err)
			errs = append(errs, err)
		}
	}
	if len(errs) == len(addresses) {
		return errors.Join(errs...)
	}
	return nil
}

func LocalNetworkMap() map[string]string {
	result := make(map[string]string)
	for _, inter := range GetInterfaces() {
		addresses, _ := inter.Addrs()
		for _, addr := range addresses {
			result[addr.String()] = inter.HardwareAddr.String()
		}
		// logger.Infof(inter.Name , " : ", inter.HardwareAddr, ", ")
		// logger.Infof(inter.Addrs())
	}
	return result
}

// Send a Magic Packet to an broadcast class IP address via UDP
func (p MagicPacket) Wake(bcastAddr string) error {
	a, err := net.ResolveUDPAddr("udp", bcastAddr+":9")
	if err != nil {
		return err
	}

	c, err := net.DialUDP("udp", nil, a)
	if err != nil {
		return err
	}

	defer c.Close()

	// A UDP packet is either fully written, or an error is returned
	_, err = c.Write(p)
	return err
}
