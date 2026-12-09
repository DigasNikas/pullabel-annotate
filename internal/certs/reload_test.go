package certs

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writePair writes a self-signed certificate for name, and its key, and
// gives both files the modification time at.
func writePair(t *testing.T, dir, name string, at time.Time) (certFile, keyFile string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: name},
		DNSNames:     []string{name},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certFile, keyFile = filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)
	os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600)
	os.Chtimes(certFile, at, at)
	os.Chtimes(keyFile, at, at)
	return certFile, keyFile
}

func served(t *testing.T, r *Reloader) string {
	t.Helper()
	c, err := r.GetCertificate(nil)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(c.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	return leaf.Subject.CommonName
}

func TestReloaderPicksUpARenewedCertificate(t *testing.T) {
	dir := t.TempDir()
	t0 := time.Now().Add(-time.Minute)
	certFile, keyFile := writePair(t, dir, "old.example.com", t0)
	r, err := New(certFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	if got := served(t, r); got != "old.example.com" {
		t.Fatalf("serves %q", got)
	}

	// Renewal overwrites both files.
	writePair(t, dir, "new.example.com", t0.Add(30*time.Second))
	if got := served(t, r); got != "new.example.com" {
		t.Fatalf("after renewal serves %q, want the new certificate", got)
	}
}

func TestReloaderKeepsTheLastGoodCertificate(t *testing.T) {
	dir := t.TempDir()
	t0 := time.Now().Add(-time.Minute)
	certFile, keyFile := writePair(t, dir, "good.example.com", t0)
	r, err := New(certFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	// Halfway through a renewal: a new certificate next to the old key.
	os.WriteFile(certFile, []byte("not a certificate"), 0o600)
	os.Chtimes(certFile, t0.Add(time.Second), t0.Add(time.Second))
	if got := served(t, r); got != "good.example.com" {
		t.Fatalf("serves %q, want the last good certificate", got)
	}
}

func TestNewRefusesAMissingOrBrokenPair(t *testing.T) {
	dir := t.TempDir()
	if _, err := New(filepath.Join(dir, "nope.pem"), filepath.Join(dir, "nope.key")); err == nil {
		t.Error("missing files: want an error")
	}
	os.WriteFile(filepath.Join(dir, "bad.pem"), []byte("junk"), 0o600)
	if _, err := New(filepath.Join(dir, "bad.pem"), filepath.Join(dir, "bad.pem")); err == nil {
		t.Error("broken files: want an error")
	}
}
