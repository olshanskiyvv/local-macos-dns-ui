// Package certs generates a local root CA and a wildcard leaf certificate so
// the proxy can serve HTTPS for the configured zones.
package certs

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

func CAPath(dir string) string     { return filepath.Join(dir, "ca.crt") }
func caKeyPath(dir string) string  { return filepath.Join(dir, "ca.key") }
func leafPath(dir string) string   { return filepath.Join(dir, "leaf.crt") }
func leafKeyPath(dir string) string { return filepath.Join(dir, "leaf.key") }

// Ensure creates the CA and a leaf covering every host name, regenerating when
// the leaf is missing, expiring within 7 days, or missing a SAN.
//
// Exact names are used instead of "*.<zone>": wildcards over a single-label
// suffix (e.g. *.internal) are rejected by OpenSSL/browsers as a hostname
// mismatch.
func Ensure(dir string, names []string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if leafValid(dir, names) {
		return nil
	}
	return generate(dir, names)
}

func leafValid(dir string, names []string) bool {
	cert, err := loadLeaf(dir)
	if err != nil {
		return false
	}
	if time.Until(cert.NotAfter) < 7*24*time.Hour {
		return false
	}
	have := map[string]bool{}
	for _, n := range cert.DNSNames {
		have[n] = true
	}
	for _, n := range names {
		if !have[n] {
			return false
		}
	}
	return true
}

func loadLeaf(dir string) (*x509.Certificate, error) {
	b, err := os.ReadFile(leafPath(dir))
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(b)
	if block == nil {
		return nil, fmt.Errorf("no PEM in %s", leafPath(dir))
	}
	return x509.ParseCertificate(block.Bytes)
}

func serial() (*big.Int, error) {
	return rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
}

func generate(dir string, names []string) error {
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	caSerial, err := serial()
	if err != nil {
		return err
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          caSerial,
		Subject:               pkix.Name{CommonName: "localdns local CA", Organization: []string{"localdns"}},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(10 * 365 * 24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		return err
	}

	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	leafSerial, err := serial()
	if err != nil {
		return err
	}
	dns := make([]string, 0, len(names))
	dns = append(dns, names...)
	leafTmpl := &x509.Certificate{
		SerialNumber: leafSerial,
		Subject:      pkix.Name{CommonName: "localdns"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     dns,
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, caTmpl, &leafKey.PublicKey, caKey)
	if err != nil {
		return err
	}

	if err := writePEM(CAPath(dir), "CERTIFICATE", caDER, 0o644); err != nil {
		return err
	}
	if err := writeKey(caKeyPath(dir), caKey); err != nil {
		return err
	}
	if err := writePEM(leafPath(dir), "CERTIFICATE", leafDER, 0o644); err != nil {
		return err
	}
	return writeKey(leafKeyPath(dir), leafKey)
}

func writePEM(path, typ string, der []byte, perm os.FileMode) error {
	return os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der}), perm)
}

func writeKey(path string, key *ecdsa.PrivateKey) error {
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	return writePEM(path, "EC PRIVATE KEY", der, 0o600)
}

// TLSConfig loads the leaf certificate into a server TLS config.
func TLSConfig(dir string) (*tls.Config, error) {
	pair, err := tls.LoadX509KeyPair(leafPath(dir), leafKeyPath(dir))
	if err != nil {
		return nil, err
	}
	return &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}, nil
}
