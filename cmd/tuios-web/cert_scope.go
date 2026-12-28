package main

import (
	"crypto/x509"
	"encoding/pem"
	"os"

	"github.com/Gaurav-Gosain/sip"
)

const oldCertWarning = `Warning: an older version made this certificate. It can sign for any site.
A device that installed it as a CA certificate trusts every site that is
signed with its key. Make a new certificate:

  tuios-web cert new --force

Then remove the old certificate from each device and install the new one.`

const oldCertReplaced = `The old certificate could sign for any site. Remove it from each device that
installed it as a CA certificate.`

func signsForAnySite(certDir string) bool {
	certFile, _, err := sip.CertPaths(certDir)
	if err != nil {
		return false
	}
	data, err := os.ReadFile(certFile)
	if err != nil {
		return false
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return false
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	return err == nil && cert.IsCA && len(cert.PermittedDNSDomains) == 0
}
