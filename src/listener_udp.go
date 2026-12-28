package main

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

type MagicPacket []byte

// Shared by all UDP listeners and by the delayed actions they start
var isActionInProgress atomic.Bool

func ListenUDP(port int) {
	logger.Infof("Now listening UDP packets on port [" + colorer.Green(strconv.Itoa(port)) + "]")
	var buf [1024]byte
	addr, err := net.ResolveUDPAddr("udp", ":"+strconv.Itoa(port))
	if err != nil {
		logger.Errorf("Error while resolving local address : %v", err)
	}
	sock, err := net.ListenUDP("udp", addr)
	if err != nil {
		if configuration.ExitIfAnyPortIsAlreadyUsed {
			logger.Errorf("Error while starting listening (will exit, per configuration) : %s", colorer.Red(err.Error()))
			exit <- true
			return
		} else {
			logger.Errorf("Error while starting listening (program will however continue) : %s", colorer.Red(err.Error()))
		}
	} else {
		for {
			rlen, remote, err := sock.ReadFromUDP(buf[:])
			if err != nil {
				logger.Errorf("Error while reading: %v", err.Error())
				continue
			}
			extractedMacAddress, err := extractMacAddress(rlen, buf)
			if err != nil {
				logger.Errorf("Error while extracting MAC address: %v", err.Error())
				continue
			}
			logger.Infof("Received a MAC address from IP [" + colorer.Green(remote.String()) + "], extracted mac [" + colorer.Green(extractedMacAddress.String()) + "]")
			if matchAddress(extractedMacAddress) {
				logger.Infof("(reversed) received MAC address matches a local address")
				if configuration.AvoidDualUDPSending.Active {
					// Specific behavior : let's try to avoid dual UDP sending
					if isActionInProgress.CompareAndSwap(false, true) {
						logger.Infof("Extra small delay before going to sleep (to avoid dual UDP sending), during [" + colorer.Green(configuration.AvoidDualUDPSending.Delay) + "]")
						go doActionWithDelay()
					} else {
						logger.Infof("Another command is already awaiting, rejecting this one due to dual UDP sending avoidance being activated")
					}
				} else {
					// Regular behavior, let's just execute command
					doAction()
				}
			}
		}
	}
}

func doActionWithDelay() {
	delay, _ := time.ParseDuration(configuration.AvoidDualUDPSending.Delay)
	time.Sleep(delay)
	// Released before the execution : only packets received during the delay are discarded
	isActionInProgress.Store(false)
	doAction()
}

func matchAddress(receivedAddress net.HardwareAddr) bool {
	receivedAddressAsString := receivedAddress.String()
	if len(receivedAddressAsString) > 0 { // corner case where we receive a UDP packet but not being a WOL/SOL one (so no address extractable from it)
		for _, value := range LocalNetworkMap() {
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
	// TODO check whole magic packet structure (FF FF FF FF FF FF <MAC>*6)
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

func doAction() {
	for idx := range configuration.Commands {
		Command := configuration.Commands[idx]
		if Command.IsDefault {
			ExecuteCommand(Command)
			break
		}
	}
}
