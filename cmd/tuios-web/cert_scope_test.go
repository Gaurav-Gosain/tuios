package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/sip"
)

func writeOldCert(t *testing.T, dir string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "sip"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certFile, keyFile, err := sip.CertPaths(dir)
	if err != nil {
		t.Fatal(err)
	}
	for path, block := range map[string]*pem.Block{certFile: {Type: "CERTIFICATE", Bytes: der}, keyFile: {Type: "PRIVATE KEY", Bytes: keyDER}} {
		if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// TestAnOldCertificateIsNamedUntilItIsReplaced: a certificate from before the
// name limits can sign for any site. It keeps working, so that no device loses
// the server, and each command that uses it says what to do.
func TestAnOldCertificateIsNamedUntilItIsReplaced(t *testing.T) {
	dir := t.TempDir()
	writeOldCert(t, dir)
	applyCertFlags(t, certFlags{host: "127.0.0.1", autoTLS: true, dir: dir})
	before, err := sip.LoadManagedCert(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if _, _, err := resolveTLSFiles(&out); err != nil {
		t.Fatal(err)
	}
	if after, err := sip.LoadManagedCert(dir); err != nil || after.Fingerprint != before.Fingerprint {
		t.Errorf("--auto-tls replaced a certificate that devices trust: %v", err)
	}
	if !strings.Contains(out.String(), "tuios-web cert new --force") {
		t.Errorf("ASSERTION: --auto-tls serves an old certificate and says nothing:\n%s", out.String())
	}
	info, err := runCert(t, "cert", "info", "--cert-dir", dir)
	if err != nil || !strings.Contains(info, oldCertWarning) {
		t.Errorf("ASSERTION: cert info does not name the old certificate (%v):\n%s", err, info)
	}
	made, err := runCert(t, "cert", "new", "--cert-dir", dir, "--force")
	if err != nil || !strings.Contains(made, oldCertReplaced) {
		t.Errorf("ASSERTION: the new certificate does not say to remove the old one (%v):\n%s", err, made)
	}
	if info, err := runCert(t, "cert", "info", "--cert-dir", dir); err != nil || strings.Contains(info, "Warning:") {
		t.Errorf("cert info still warns after the replacement (%v):\n%s", err, info)
	}
}
