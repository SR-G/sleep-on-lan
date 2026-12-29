package main

import (
	"strconv"
	"strings"
)

// First build of Windows 11
const WINDOWS_11_BUILD = 22000

// parseOsRelease returns the name of a linux distribution, with its version if there is one ("Arch Linux", "Ubuntu 24.04"...), see os-release(5)
func parseOsRelease(content string) string {
	values := make(map[string]string)
	for line := range strings.Lines(content) {
		if key, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			values[key] = strings.Trim(value, `"'`)
		}
	}
	if values["NAME"] == "" {
		return values["PRETTY_NAME"]
	}
	return strings.TrimSpace(values["NAME"] + " " + values["VERSION_ID"])
}

// windowsName corrects the name found in the registry, which is still "Windows 10 ..." on Windows 11
func windowsName(productName, build string) string {
	if edition, ok := strings.CutPrefix(productName, "Windows 10"); ok {
		if number, err := strconv.Atoi(build); err == nil && number >= WINDOWS_11_BUILD {
			return "Windows 11" + edition
		}
	}
	return productName
}

// macOSName only keeps the major version ("macOS 15")
func macOSName(version string) string {
	major, _, _ := strings.Cut(strings.TrimSpace(version), ".")
	return strings.TrimSpace("macOS " + major)
}
