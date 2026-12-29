package main

import (
	"slices"
	"strings"
	"testing"
)

func TestParseOsRelease(t *testing.T) {
	for content, want := range map[string]string{
		"NAME=\"Arch Linux\"\nPRETTY_NAME=\"Arch Linux\"\nID=arch\nBUILD_ID=rolling\n":                "Arch Linux",
		"PRETTY_NAME=\"Ubuntu 24.04.2 LTS\"\nNAME=\"Ubuntu\"\nVERSION_ID=\"24.04\"\nID_LIKE=debian\n": "Ubuntu 24.04",
		"# comment\n\nNAME=Fedora\r\nVERSION_ID=41":                                                   "Fedora 41",
		"PRETTY_NAME='Something'\n":                                                                   "Something",
		"":                                                                                            "",
	} {
		if got := parseOsRelease(content); got != want {
			t.Errorf("%q: got %q, want %q", content, got, want)
		}
	}
}

func TestWindowsName(t *testing.T) {
	for _, test := range []struct{ productName, build, want string }{
		{"Windows 10 Pro", "19045", "Windows 10 Pro"},
		{"Windows 10 Pro", "22000", "Windows 11 Pro"},
		{"Windows 10 Home", "", "Windows 10 Home"},
		{"Windows Server 2025 Standard", "26100", "Windows Server 2025 Standard"},
	} {
		if got := windowsName(test.productName, test.build); got != test.want {
			t.Errorf("%s, build %s: got %q, want %q", test.productName, test.build, got, test.want)
		}
	}
}

func TestMacOSName(t *testing.T) {
	for version, want := range map[string]string{"15.2\n": "macOS 15", "26": "macOS 26", "": "macOS"} {
		if got := macOSName(version); got != want {
			t.Errorf("%q: got %q, want %q", version, got, want)
		}
	}
}

func TestOsNameIsExposed(t *testing.T) {
	d := NewDaemon(testConfiguration(), instantRunner{})
	d.identity.OsName = "Arch Linux"
	if text := d.newDiscoveryService(1234).Text; !slices.Contains(text, "osname=Arch Linux") {
		t.Errorf("got %q", text)
	}
	if body := request(t.Context(), d, "/", nil).Body.String(); !strings.Contains(body, "<os-name>Arch Linux</os-name>") {
		t.Errorf("got %s", body)
	}
	d.identity.OsName = ""
	if text := strings.Join(d.newDiscoveryService(1234).Text, " "); strings.Contains(text, "osname") {
		t.Errorf("got %q without any name", text)
	}
	if body := request(t.Context(), d, "/", nil).Body.String(); strings.Contains(body, "os-name") {
		t.Errorf("got %s without any name", body)
	}
}
