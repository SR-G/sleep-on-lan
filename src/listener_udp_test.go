package main

import "testing"

func TestMatchAddress(t *testing.T) {
	localAddresses := map[string]string{
		"127.0.0.1/8":    "", // loopback
		"192.168.1.2/24": "aa:bb:cc:dd:ee:01",
		"2001::1/64":     "00:00:00:00:00:00:00:e0", // Windows tunnel interface
	}
	reversed := []byte{0x01, 0xee, 0xdd, 0xcc, 0xbb, 0xaa}
	for name, test := range map[string]struct {
		packet []byte
		want   bool
	}{
		"reversed MAC":                {append([]byte{255, 255, 255, 255, 255, 255}, reversed...), true},
		"reversed MAC, without 0xFF":  {append(make([]byte, 6), reversed...), true}, // the matching is deliberately loose
		"MAC in the normal order":     {[]byte{255, 255, 255, 255, 255, 255, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0x01}, false},
		"filled with zeros":           {make([]byte, 32), false},
		"0xFF header, then all zeros": {append([]byte{255, 255, 255, 255, 255, 255}, make([]byte, 96)...), false},
		"too short":                   {make([]byte, 5), false},
		"empty":                       {nil, false},
	} {
		var buf [1024]byte
		length := copy(buf[:], test.packet)
		mac, _ := extractMacAddress(length, buf) // nil on error
		if got := matchAddressAmong(mac, localAddresses); got != test.want {
			t.Errorf("%s: got %t, want %t", name, got, test.want)
		}
	}
}
