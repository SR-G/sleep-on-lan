package main

import (
	"net"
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

func TestIdentity(t *testing.T) {
	const physical, other, docker = "00:11:22:33:44:55", "a0:11:22:33:44:55", "02:42:00:00:00:01"
	reference := newIdentity("nas", parseMACs(t, physical))
	if len(reference.Id) != 12 || reference.Hostname != "nas" {
		t.Fatalf("got %+v", reference)
	}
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
			got := newIdentity(test.hostname, parseMACs(t, test.macs...))
			if (got.Id == reference.Id) != test.same {
				t.Errorf("got id %s, reference is %s", got.Id, reference.Id)
			}
		})
	}
	if newIdentity("nas", nil) != newIdentity("nas", parseMACs(t, docker)) {
		t.Error("local address taken in account")
	}
	if got := newIdentity("", nil); got.Id == "" || got.Hostname == "" {
		t.Errorf("got %+v without host name", got)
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
		d.identity = newIdentity(strings.Repeat("é", 40), nil)
		service := d.newDiscoveryService(1234)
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
