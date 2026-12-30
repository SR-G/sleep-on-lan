package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	// Both the key and the certificate, so that they always match
	selfSignedFileName = "sol-tls.pem"
	// Long, as clients may remember the fingerprint
	selfSignedYears = 10
)

// certificateSource provides the certificate of the HTTPS listeners
type certificateSource struct {
	fingerprint string // SHA-256 of a self-signed certificate, empty if the certificate comes from the user

	certFile, keyFile string // empty if self-signed

	mutex    sync.Mutex // protects what follows
	current  *tls.Certificate
	modified [2]time.Time // of certFile and keyFile, when they were last read
}

// loadCertificate reads the configured files, or else the self-signed certificate, which is created if needed
func loadCertificate(conf Configuration, identity Identity) (*certificateSource, error) {
	if !conf.TLS.isComplete() {
		return nil, errors.New("[CertFile] and [KeyFile] have to be both defined, or both empty")
	}
	if conf.TLS.CertFile == "" {
		return selfSignedCertificate(conf.directory, identity, time.Now())
	}
	source := &certificateSource{certFile: conf.resolvePath(conf.TLS.CertFile), keyFile: conf.resolvePath(conf.TLS.KeyFile)}
	if err := source.reload(); err != nil {
		return nil, err
	}
	return source, nil
}

// reload reads the files of the user again if they have changed. The previous certificate is kept on error
func (s *certificateSource) reload() error {
	var modified [2]time.Time
	for idx, name := range []string{s.certFile, s.keyFile} {
		info, err := os.Stat(name)
		if err != nil {
			return err
		}
		modified[idx] = info.ModTime()
	}
	if modified == s.modified {
		return nil
	}
	s.modified = modified // even on error, to try again (and to log) only once the files have changed
	certificate, err := tls.LoadX509KeyPair(s.certFile, s.keyFile)
	if err != nil {
		return err
	}
	if s.current != nil {
		logger.Infof("TLS certificate [%s] has changed, the new one is now used", colorer.Green(s.certFile))
	}
	s.current = &certificate
	return nil
}

// get is called for each TLS connection, so that a renewed certificate is used without restarting the daemon
func (s *certificateSource) get(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if s.certFile != "" {
		if err := s.reload(); err != nil {
			logger.Warningf("TLS certificate can't be read again, the previous one is still used : %s", colorer.Yellow(err.Error()))
		}
	}
	return s.current, nil
}

// selfSignedCertificate reads the certificate stored in directory, or creates it if it is missing or expired.
// It is only kept in memory if it can't be written (or if there is no directory)
func selfSignedCertificate(directory string, identity Identity, now time.Time) (*certificateSource, error) {
	fileName := filepath.Join(directory, selfSignedFileName)
	if directory != "" {
		content, err := os.ReadFile(fileName)
		if err == nil {
			// Never replaced if invalid : it may not be ours, and clients may know the fingerprint
			source, err := parseSelfSigned(content)
			if err != nil {
				return nil, fmt.Errorf("invalid file [%s] (delete it to create a new certificate) : %w", fileName, err)
			}
			if now.Before(source.current.Leaf.NotAfter) {
				return source, nil
			}
			logger.Warningf("Self-signed certificate [%s] has expired, a new one is created", colorer.Yellow(fileName))
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}

	addresses := certificateAddresses(LocalAddresses())
	if len(addresses) == 0 {
		logger.Warningf("No local network address found, the self-signed certificate is only valid for the names of this host. Delete it and restart the daemon once connected, if needed")
	}
	content, err := createSelfSigned(identity, addresses, now)
	if err != nil {
		return nil, err
	}
	err = errors.New("no folder to store it")
	if directory != "" {
		err = writePrivateFile(fileName, content)
	}
	if err != nil {
		logger.Warningf("Self-signed certificate can't be stored, another one will be created at the next start : %s", colorer.Yellow(err.Error()))
	} else {
		logger.Infof("Self-signed certificate created under [%s]", colorer.Green(fileName))
	}
	source, err := parseSelfSigned(content)
	if err == nil {
		logger.Infof("Self-signed certificate is valid for the names [%s] and the addresses [%s]", colorer.Green(strings.Join(source.current.Leaf.DNSNames, ", ")), colorer.Green(source.current.Leaf.IPAddresses))
	}
	return source, err
}

// certificateAddresses selects the addresses that other computers may use, like announcedInterfaces.
// Link-local ones are excluded, as they are not usable in a URL without the interface of the client
func certificateAddresses(addresses []LocalAddress) []netip.Addr {
	var result []netip.Addr
	for _, address := range addresses {
		scope := address.Scope()
		if address.Running && (address.Kind == KIND_STANDARD || address.Main) && scope != SCOPE_LINK_LOCAL && scope != SCOPE_LOOPBACK {
			result = append(result, address.Network.Addr())
		}
	}
	return result
}

// publicPEM returns the self-signed certificate without its key, or nil if the certificate comes from the user
func (s *certificateSource) publicPEM() []byte {
	if s == nil || s.fingerprint == "" {
		return nil
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.current.Certificate[0]})
}

func parseSelfSigned(content []byte) (*certificateSource, error) {
	certificate, err := tls.X509KeyPair(content, content)
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(certificate.Certificate[0])
	return &certificateSource{current: &certificate, fingerprint: hex.EncodeToString(hash[:])}, nil
}

// createSelfSigned returns a new key and its certificate, in PEM format.
// It is an authority, as many systems only install these ones, but restricted to the names and addresses of this host :
// if its key is stolen, it can't be used for other sites.
// The given addresses are frozen in the certificate, which is not replaced if they change : clients would have to install it again
func createSelfSigned(identity Identity, addresses []netip.Addr, now time.Time) ([]byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	names := []string{"localhost", "sol-" + identity.Id + ".local"}
	// Other characters are not allowed in a certificate
	if host := identity.Hostname; host != "" && !strings.ContainsFunc(host, func(r rune) bool { return r > unicode.MaxASCII || unicode.IsSpace(r) }) {
		names = append(names, host)
		if !strings.Contains(host, ".") {
			names = append(names, host+".local")
		}
	}
	ips := []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback}
	for _, address := range addresses {
		ips = append(ips, address.AsSlice())
	}
	var ranges []*net.IPNet // of a single address each
	for _, ip := range ips {
		if ipv4 := ip.To4(); ipv4 != nil {
			ip = ipv4
		}
		ranges = append(ranges, &net.IPNet{IP: ip, Mask: net.CIDRMask(8*len(ip), 8*len(ip))})
	}
	template := &x509.Certificate{
		Subject:               pkix.Name{CommonName: "sleep-on-lan " + identity.Id},
		NotBefore:             now.AddDate(0, 0, -1), // clocks may differ
		NotAfter:              now.AddDate(selfSignedYears, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true, // no intermediate authority
		// Critical : refused by the clients that don't support these restrictions
		PermittedDNSDomainsCritical: true,
		PermittedDNSDomains:         names,
		PermittedIPRanges:           ranges,
		DNSNames:                    names,
		IPAddresses:                 ips,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	keyBytes, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	var content bytes.Buffer
	content.Write(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyBytes}))
	content.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	return content.Bytes(), nil
}

// writePrivateFile replaces the file at once, so that it is never incomplete. It is only readable by its owner (except on Windows)
func writePrivateFile(name string, content []byte) error {
	file, err := os.CreateTemp(filepath.Dir(name), filepath.Base(name)+".*") // created with 0600
	if err != nil {
		return err
	}
	defer os.Remove(file.Name()) // does nothing once renamed
	_, err = file.Write(content)
	if err := errors.Join(err, file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), name)
}
