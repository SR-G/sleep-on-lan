package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
)

type MagicPacket []byte

const ZERO_MAC_ADDRESS = "00:00:00:00:00:00"

func (d *Daemon) listenUDP(ctx context.Context, port int) error {
	addr, err := net.ResolveUDPAddr("udp", ":"+strconv.Itoa(port))
	if err != nil {
		return err
	}
	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		return err
	}
	logger.Infof("Now listening UDP packets on port [" + colorer.Green(strconv.Itoa(port)) + "]")
	return d.serveUDP(ctx, conn, matchAddress)
}

// serveUDP reads packets until ctx is cancelled, and closes conn. Commands are executed in the background, in order to never delay the next read
func (d *Daemon) serveUDP(ctx context.Context, conn *net.UDPConn, isLocal func(net.HardwareAddr) bool) error {
	defer conn.Close()
	// Closing the socket is what unblocks the pending read
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()

	var buf [1024]byte
	for {
		rlen, remote, err := conn.ReadFromUDP(buf[:])
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if errors.Is(err, net.ErrClosed) {
				return err
			}
			logger.Errorf("Error while reading: %v", err)
			continue
		}
		extractedMacAddress, err := extractMacAddress(rlen, buf)
		if err != nil {
			logger.Errorf("Error while extracting MAC address: %v", err)
			continue
		}
		logger.Infof("Received a MAC address from IP [" + colorer.Green(remote.String()) + "], extracted mac [" + colorer.Green(extractedMacAddress.String()) + "]")
		if isLocal(extractedMacAddress) {
			logger.Infof("(reversed) received MAC address matches a local address")
			d.TriggerDefault(ctx, Origin{Source: SOURCE_UDP, Address: remote.String()})
		} else {
			logger.Infof("Extracted mac [%s] does not match any local address, packet ignored", colorer.Yellow(extractedMacAddress.String()))
		}
	}
}

func matchAddress(receivedAddress net.HardwareAddr) bool {
	return matchAddressAmong(receivedAddress, LocalNetworkMap())
}

func matchAddressAmong(receivedAddress net.HardwareAddr, localAddresses map[string]string) bool {
	receivedAddressAsString := receivedAddress.String()
	if receivedAddressAsString == ZERO_MAC_ADDRESS { // packet filled with zeros, which would match the Windows tunnel interfaces (00:00:00:00:00:00:00:e0)
		return false
	}
	if len(receivedAddressAsString) > 0 { // corner case where we receive a UDP packet but not being a WOL/SOL one (so no address extractable from it)
		for _, value := range localAddresses {
			if strings.HasPrefix(value, receivedAddressAsString) {
				return true
			}
			/*if bytes.Equal(receivedAddress, inter.HardwareAddr) {
				return true
			}*/
		}
	}

	return false
}

func extractMacAddress(rlen int, buf [1024]byte) (net.HardwareAddr, error) {
	var r = ""
	// TODO check whole magic packet structure (FF FF FF FF FF FF <MAC>*6) (to be challended/discussed)
	if rlen >= 12 {
		var sep = ""
		for i := 6; i < 12; i++ {
			val := int64(buf[i])                 // decimal value
			s := strconv.FormatInt(val, 16)      // convert to hexa (base 16)
			r = leftPad2Len(s, "0", 2) + sep + r // pad on two characters because some wake on lan tools are actually sending ":01:" as ":1:"
			sep = ":"
		}
	} else {
		return nil, fmt.Errorf("received buffer too small, size [%d]", rlen)
	}
	return net.ParseMAC(r)
}

func leftPad2Len(s string, padStr string, overallLen int) string {
	padCountInt := 1 + ((overallLen - len(padStr)) / len(padStr))
	var retStr = strings.Repeat(padStr, padCountInt) + s
	return retStr[(len(retStr) - overallLen):]
}
