package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

var testIdentity = Identity{Id: "abc", Hostname: "host"}

func writeSelfSigned(t *testing.T, name string, now time.Time) []byte {
	t.Helper()
	content, err := createSelfSigned(testIdentity, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, content, 0600); err != nil {
		t.Fatal(err)
	}
	return content
}

func TestSelfSignedCertificateIsKept(t *testing.T) {
	directory, now := t.TempDir(), time.Now()
	created, err := selfSignedCertificate(directory, testIdentity, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"host", "host.local", "sol-abc.local", "localhost", "127.0.0.1", "::1"} {
		if err := created.current.Leaf.VerifyHostname(name); err != nil {
			t.Error(err)
		}
	}
	entries, _ := os.ReadDir(directory)
	if len(entries) != 1 {
		t.Errorf("got files %v", entries)
	}
	if info, err := os.Stat(filepath.Join(directory, selfSignedFileName)); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0600) {
		t.Errorf("got %v, error %v", info, err)
	}

	read, err := selfSignedCertificate(directory, testIdentity, now.AddDate(selfSignedYears-1, 0, 0))
	if err != nil || read.fingerprint != created.fingerprint || len(read.fingerprint) != 64 {
		t.Errorf("got %+v, error %v, want fingerprint %s", read, err, created.fingerprint)
	}
	later := now.AddDate(selfSignedYears, 0, 1)
	renewed, err := selfSignedCertificate(directory, testIdentity, later)
	if err != nil || renewed.fingerprint == created.fingerprint || !later.Before(renewed.authority.Leaf.NotAfter) {
		t.Errorf("expired certificate not replaced : %+v, error %v", renewed, err)
	}
}

func TestInvalidSelfSignedCertificateIsNotReplaced(t *testing.T) {
	name := filepath.Join(t.TempDir(), selfSignedFileName)
	if err := os.WriteFile(name, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := selfSignedCertificate(filepath.Dir(name), testIdentity, time.Now()); err == nil {
		t.Error("no error returned")
	}
	if content, _ := os.ReadFile(name); string(content) != "invalid" {
		t.Errorf("file replaced by %q", content)
	}
}

func TestSelfSignedCertificateInMemory(t *testing.T) {
	// A missing folder can't be written, even by root
	for _, directory := range []string{"", filepath.Join(t.TempDir(), "missing")} {
		source, err := selfSignedCertificate(directory, testIdentity, time.Now())
		if err != nil || source.fingerprint == "" {
			t.Errorf("[%s]: got %+v, error %v", directory, source, err)
		}
	}
}

func TestUnusualHostnames(t *testing.T) {
	for _, hostname := range []string{"", "été", "my host", "unknown"} {
		if _, err := selfSignedCertificate("", Identity{Id: "a_b", Hostname: hostname}, time.Now()); err != nil {
			t.Errorf("[%s]: %v", hostname, err)
		}
	}
}

func TestConfiguredCertificateIsReloaded(t *testing.T) {
	directory := t.TempDir()
	name := filepath.Join(directory, "own.pem")
	first := writeSelfSigned(t, name, time.Now())
	// Relative to the folder of the configuration file
	conf := Configuration{TLS: TLSConfiguration{CertFile: "own.pem", KeyFile: "own.pem"}, directory: directory}
	source, err := loadCertificate(conf, testIdentity)
	if err != nil {
		t.Fatal(err)
	}
	if source.fingerprint != "" {
		t.Error("fingerprint of a configured certificate")
	}
	check := func(step string, want []byte) {
		t.Helper()
		expected, err := tls.X509KeyPair(want, want)
		if err != nil {
			t.Fatal(err)
		}
		got, err := source.get(nil)
		if err != nil || !bytes.Equal(got.Certificate[0], expected.Certificate[0]) {
			t.Errorf("%s: unexpected certificate, error %v", step, err)
		}
	}
	// Explicit times, as the clock of the file system may not be precise enough
	touch := func(offset time.Duration) {
		t.Helper()
		if err := os.Chtimes(name, time.Time{}, time.Now().Add(offset)); err != nil {
			t.Fatal(err)
		}
	}
	check("initial", first)

	second := writeSelfSigned(t, name, time.Now())
	touch(time.Minute)
	check("renewed", second)

	if err := os.WriteFile(name, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	touch(2 * time.Minute)
	check("invalid", second)

	os.Remove(name)
	check("removed", second)

	third := writeSelfSigned(t, name, time.Now())
	touch(3 * time.Minute)
	check("valid again", third)
}

func TestInvalidConfiguredCertificate(t *testing.T) {
	directory := t.TempDir()
	writeSelfSigned(t, filepath.Join(directory, "own.pem"), time.Now())
	for _, files := range []TLSConfiguration{
		{CertFile: "own.pem"},
		{KeyFile: "own.pem"},
		{CertFile: "own.pem", KeyFile: "missing.pem"},
	} {
		if _, err := loadCertificate(Configuration{TLS: files, directory: directory}, testIdentity); err == nil {
			t.Errorf("%+v: no error returned", files)
		}
	}
	if _, err := os.Stat(filepath.Join(directory, selfSignedFileName)); err == nil {
		t.Error("self-signed certificate created")
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

// getStatus waits for the listener to be started
func getStatus(t *testing.T, client *http.Client, url, key string) int {
	t.Helper()
	for range 100 {
		r, _ := http.NewRequest(http.MethodGet, url, nil)
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		response, err := client.Do(r)
		if err == nil {
			io.Copy(io.Discard, response.Body)
			response.Body.Close()
			return response.StatusCode
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no answer from %s", url)
	return 0
}

// runDaemon starts the daemon until the end of the test
func runDaemon(t *testing.T, conf Configuration) {
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- NewDaemon(conf, instantRunner{}).Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
}

func TestHTTPSListener(t *testing.T) {
	conf := testConfiguration()
	conf.directory = t.TempDir()
	conf.Auth.Key = "KEY"
	port := freePort(t)
	conf.listenersConfiguration = []ListenerConfiguration{{active: true, nature: LISTENER_HTTPS, port: port}}
	runDaemon(t, conf)

	insecure := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, DisableKeepAlives: true}}
	url := fmt.Sprintf("https://127.0.0.1:%d/noop", port)
	if got := getStatus(t, insecure, url, ""); got != http.StatusUnauthorized {
		t.Errorf("got %d without the key", got)
	}

	// The stored authority is enough to verify the daemon
	content, err := os.ReadFile(filepath.Join(conf.directory, selfSignedFileName))
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(content)
	verified := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}, DisableKeepAlives: true}}
	if got := getStatus(t, verified, url, "KEY"); got != http.StatusOK {
		t.Errorf("got %d with the key", got)
	}
}

func TestHTTPWithoutCertificate(t *testing.T) {
	conf := testConfiguration()
	conf.TLS.CertFile = "missing"
	port := freePort(t)
	conf.listenersConfiguration = []ListenerConfiguration{
		{active: true, nature: LISTENER_HTTPS, port: freePort(t)},
		{active: true, nature: LISTENER_HTTP, port: port},
	}
	runDaemon(t, conf)
	if got := getStatus(t, http.DefaultClient, fmt.Sprintf("http://127.0.0.1:%d/noop", port), ""); got != http.StatusOK {
		t.Errorf("got %d", got)
	}

	conf.ExitIfAnyPortIsAlreadyUsed = true
	conf.listenersConfiguration = conf.listenersConfiguration[:1]
	if err := NewDaemon(conf, instantRunner{}).Run(t.Context()); err == nil {
		t.Error("no error returned")
	}
}

func TestHTTPSIsAnnounced(t *testing.T) {
	conf := testConfiguration()
	for _, test := range []struct {
		certificate       *certificateSource
		open              bool
		port, fingerprint bool
	}{
		{nil, false, false, false},
		{&certificateSource{fingerprint: "f00"}, false, false, false}, // port already used
		{&certificateSource{}, true, true, false},
		{&certificateSource{fingerprint: "f00"}, true, true, true},
	} {
		d := NewDaemon(conf, instantRunner{})
		d.certificate = test.certificate
		if test.open {
			d.httpsPort.Store(8443)
		}
		service := d.newDiscoveryService(1)
		if slices.Contains(service.Text, "https=8443") != test.port || slices.Contains(service.Text, "certsha256=f00") != test.fingerprint || service.Port != 1 {
			t.Errorf("%+v: got %q, port %d", test, service.Text, service.Port)
		}
	}
}

// The first HTTPS listener can't be started : only the port of the second one must be announced
func TestHTTPSPortIsOnlyKnownOnceOpen(t *testing.T) {
	used, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer used.Close()
	usedPort, otherPort := used.Addr().(*net.TCPAddr).Port, freePort(t)
	for _, test := range []struct {
		ports []int
		want  int
	}{
		{[]int{usedPort}, 0},
		{[]int{usedPort, otherPort}, otherPort},
	} {
		conf := testConfiguration()
		for _, port := range test.ports {
			conf.listenersConfiguration = append(conf.listenersConfiguration, ListenerConfiguration{active: true, nature: LISTENER_HTTPS, port: port})
		}
		d := NewDaemon(conf, instantRunner{})
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		if err := d.Run(ctx); err != nil {
			t.Error(err)
		}
		cancel()
		// Would block if a listener that has failed was still expected
		d.httpsStarting.Wait()
		if got := int(d.httpsPort.Load()); got != test.want {
			t.Errorf("%v: got port %d, want %d", test.ports, got, test.want)
		}
	}
}

func TestCertificateAddresses(t *testing.T) {
	address := func(cidr, kind string, running, main bool) LocalAddress {
		return LocalAddress{Network: netip.MustParsePrefix(cidr), Kind: kind, Running: running, Main: main}
	}
	got := certificateAddresses([]LocalAddress{
		address("127.0.0.1/8", KIND_LOOPBACK, true, false),
		address("172.17.0.1/16", KIND_DOCKER, true, false),
		address("192.168.8.5/24", KIND_STANDARD, true, true),
		address("192.168.9.5/24", KIND_STANDARD, false, false),
		address("169.254.1.1/16", KIND_STANDARD, true, false),
		address("fe80::1/64", KIND_STANDARD, true, false),
		address("fd00::5/64", KIND_STANDARD, true, false),
		address("10.0.0.5/24", KIND_VIRTUAL, true, true),
	})
	want := []netip.Addr{netip.MustParseAddr("192.168.8.5"), netip.MustParseAddr("fd00::5"), netip.MustParseAddr("10.0.0.5")}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}

	content, err := createSelfSigned(testIdentity, got, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	source, err := parseSelfSigned(content, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, ip := range append(want, netip.MustParseAddr("127.0.0.1")) {
		if err := source.current.Leaf.VerifyHostname(ip.String()); err != nil {
			t.Error(err)
		}
	}
	if source.current.Leaf.VerifyHostname("172.17.0.1") == nil {
		t.Error("certificate valid for too much")
	}
}

// Somebody having the key must not be able to impersonate other sites on the clients that have installed the certificate
func TestSelfSignedCertificateIsRestrictedToTheHost(t *testing.T) {
	content, err := createSelfSigned(testIdentity, []netip.Addr{netip.MustParseAddr("192.168.8.5"), netip.MustParseAddr("fd00::5")}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	source, err := parseSelfSigned(content, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	authority := source.authority.Leaf
	if !authority.IsCA || !authority.PermittedDNSDomainsCritical || !authority.MaxPathLenZero {
		t.Errorf("not a restricted authority : %+v", authority)
	}
	roots := x509.NewCertPool()
	roots.AddCert(authority)
	for _, test := range []struct {
		name string
		want bool
	}{
		{"host", true}, {"host.local", true}, {"192.168.8.5", true}, {"fd00::5", true},
		{"example.com", false}, {"other.local", false}, {"192.168.8.6", false}, {"fd00::6", false},
	} {
		template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: authority.NotBefore, NotAfter: authority.NotAfter}
		if ip := net.ParseIP(test.name); ip != nil {
			template.IPAddresses = []net.IP{ip}
		} else {
			template.DNSNames = []string{test.name}
		}
		key := source.authority.PrivateKey.(*ecdsa.PrivateKey)
		der, err := x509.CreateCertificate(rand.Reader, template, authority, &key.PublicKey, key)
		if err != nil {
			t.Fatal(err)
		}
		leaf, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: test.name}); (err == nil) != test.want {
			t.Errorf("%s: got error %v, want accepted %t", test.name, err, test.want)
		}
	}
}

// Firefox refuses an authority as the certificate of a site
func TestIssuedCertificate(t *testing.T) {
	now := time.Now()
	source, err := selfSignedCertificate("", testIdentity, now)
	if err != nil {
		t.Fatal(err)
	}
	authority, first := source.authority.Leaf, source.current
	leaf := first.Leaf
	if leaf.IsCA || leaf.KeyUsage&x509.KeyUsageCertSign != 0 || bytes.Equal(leaf.RawSubject, leaf.RawIssuer) || leaf.NotAfter.Sub(leaf.NotBefore) > 825*24*time.Hour {
		t.Errorf("not the certificate of a site : %+v", leaf)
	}
	if len(first.Certificate) != 2 || !bytes.Equal(first.Certificate[1], authority.Raw) {
		t.Error("authority not sent to the clients")
	}
	roots := x509.NewCertPool()
	roots.AddCert(authority)
	for _, test := range []struct {
		days    int
		renewed bool
	}{
		{0, false}, {issuedDays - issuedMarginDays - 1, false}, {issuedDays - issuedMarginDays + 1, true}, {3 * issuedDays, true},
		{0, true},                                                        // the clock was wrong
		{selfSignedYears*365 - 10, true}, {selfSignedYears * 365, false}, // not beyond the authority
	} {
		date, before := now.AddDate(0, 0, test.days), source.current
		if err := source.renew(date); err != nil {
			t.Fatal(err)
		}
		if (source.current != before) != test.renewed {
			t.Errorf("after %d days: renewed %t, want %t", test.days, !test.renewed, test.renewed)
		}
		if _, err := source.current.Leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: "host", CurrentTime: date}); err != nil {
			t.Errorf("after %d days: %v", test.days, err)
		}
	}
}

func TestExpiringCertificateIsRenewedWhileRunning(t *testing.T) {
	source, err := selfSignedCertificate("", testIdentity, time.Now().AddDate(-2, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := source.fingerprint
	got, err := source.get(nil)
	if err != nil || time.Now().After(got.Leaf.NotAfter) || source.fingerprint != fingerprint {
		t.Errorf("got %+v, error %v", got, err)
	}
	if again, _ := source.get(nil); again != got {
		t.Error("renewed at each connection")
	}
}

func TestCertificateDownload(t *testing.T) {
	source, err := selfSignedCertificate("", testIdentity, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, auth := range []AuthConfiguration{{}, {Key: "KEY"}, {Login: "john", Password: "pwd"}} {
		conf := testConfiguration()
		conf.Auth = auth
		d := NewDaemon(conf, instantRunner{})
		d.certificate = source
		for _, path := range []string{"/certificate", "/certificate/"} {
			response := request(t.Context(), d, path, nil)
			block, rest := pem.Decode(response.Body.Bytes())
			if response.Code != http.StatusOK || block == nil || block.Type != "CERTIFICATE" || len(rest) != 0 {
				t.Fatalf("%s: got status %d, body %s", path, response.Code, response.Body)
			}
			if hash := sha256.Sum256(block.Bytes); hex.EncodeToString(hash[:]) != source.fingerprint {
				t.Errorf("%s: not the authority of the daemon", path)
			}
			if strings.Contains(response.Body.String(), "PRIVATE KEY") {
				t.Errorf("%s: key exposed", path)
			}
		}
		// Nothing else becomes public
		for _, path := range []string{"/", "/noop", "/halt", "/certificate/noop", "/noop?/certificate", "//certificate"} {
			if got := request(t.Context(), d, path, nil).Code; !auth.isEmpty() && got != http.StatusUnauthorized {
				t.Errorf("%s: got status %d without credentials", path, got)
			}
		}
	}
}

func TestNoCertificateToDownload(t *testing.T) {
	name := filepath.Join(t.TempDir(), "own.pem")
	writeSelfSigned(t, name, time.Now())
	own, err := loadCertificate(Configuration{TLS: TLSConfiguration{CertFile: name, KeyFile: name}}, testIdentity)
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []*certificateSource{nil, own} {
		d := NewDaemon(testConfiguration(), instantRunner{})
		d.certificate = source
		if got := request(t.Context(), d, "/certificate", nil); got.Code != http.StatusNotFound || strings.Contains(got.Body.String(), "BEGIN") {
			t.Errorf("got status %d, body %s", got.Code, got.Body)
		}
	}
}

func TestCommandNamedCertificateIsNotPublic(t *testing.T) {
	conf := testConfiguration()
	conf.Auth.Key = "KEY"
	conf.Commands = append(conf.Commands, CommandConfiguration{Operation: "certificate", Command: "user-certificate"})
	if conflicts := findOperationConflicts(conf.Commands[2:]); len(conflicts) != 1 {
		t.Errorf("got conflicts %q", conflicts)
	}
	runner := newFakeRunner()
	close(runner.release)
	d := NewDaemon(conf, runner)
	if got := request(t.Context(), d, "/certificate", nil).Code; got != http.StatusUnauthorized || len(runner.started) != 0 {
		t.Errorf("got status %d without the key", got)
	}
	request(t.Context(), d, "/certificate", func(r *http.Request) { r.Header.Set("Authorization", "Bearer KEY") })
	runner.waitStarted(t, "user-certificate")
}
