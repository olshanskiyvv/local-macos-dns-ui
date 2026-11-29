package certs

import (
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
)

func loadCert(t *testing.T, path string) *x509.Certificate {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(b)
	if block == nil {
		t.Fatalf("no PEM in %s", path)
	}
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestEnsureCreatesVerifiableChain(t *testing.T) {
	dir := t.TempDir()
	if err := Ensure(dir, []string{"myapp.internal", "api.internal"}); err != nil {
		t.Fatal(err)
	}
	ca := loadCert(t, filepath.Join(dir, "ca.crt"))
	leaf := loadCert(t, filepath.Join(dir, "leaf.crt"))
	if leaf.CheckSignatureFrom(ca) != nil {
		t.Fatal("leaf is not signed by the CA")
	}
	if !ca.IsCA {
		t.Fatal("CA is not marked IsCA")
	}
	has := func(name string) bool {
		for _, n := range leaf.DNSNames {
			if n == name {
				return true
			}
		}
		return false
	}
	if !has("myapp.internal") || !has("api.internal") {
		t.Fatalf("SANs=%v", leaf.DNSNames)
	}
}

func TestTLSConfigLoads(t *testing.T) {
	dir := t.TempDir()
	if err := Ensure(dir, []string{"myapp.internal"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := TLSConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Certificates) != 1 {
		t.Fatalf("certs=%d", len(cfg.Certificates))
	}
}
