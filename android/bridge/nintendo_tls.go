package bridge

import (
	"crypto/tls"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/asn1"
	"encoding/pem"
	"fmt"
	"net/http"
	"strings"
)

const (
	nintendoCDNHost = "ccs.wup.shop.nintendo.net"
	nintendoCAG3SHA256 = "220A4FBA273A033C0EDD7AE0993B3737215FC05FF972FCB5472AAB6DBECE6409"
)

var (
	//go:embed nintendo-ca-g3.pem
	nintendoCAG3PEM []byte

	subjectAltNameOID = asn1.ObjectIdentifier{2, 5, 29, 17}
)

// newNintendoCDNHTTPClient builds a client for the Wii U content endpoint.
// Nintendo's legacy CDN certificate is signed by Nintendo CA - G3 and has
// no SAN extension. The fallback below is limited to the exact CDN hostname
// and exact historical wildcard CN; certificate-chain validation is retained.
func newNintendoCDNHTTPClient() (*http.Client, error) {
	block, _ := pem.Decode(nintendoCAG3PEM)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, fmt.Errorf("embedded Nintendo CA G3 certificate is invalid PEM")
	}
	nintendoRoot, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse embedded Nintendo CA G3 certificate: %w", err)
	}
	if fmt.Sprintf("%X", sha256.Sum256(block.Bytes)) != nintendoCAG3SHA256 {
		return nil, fmt.Errorf("embedded Nintendo CA G3 fingerprint does not match the pinned certificate")
	}
	if !nintendoRoot.IsCA || nintendoRoot.Subject.CommonName != "Nintendo CA - G3" {
		return nil, fmt.Errorf("embedded certificate is not Nintendo CA - G3")
	}
	if err := nintendoRoot.CheckSignatureFrom(nintendoRoot); err != nil {
		return nil, fmt.Errorf("Nintendo CA G3 self-signature check failed: %w", err)
	}

	roots, err := x509.SystemCertPool()
	if err != nil || roots == nil {
		roots = x509.NewCertPool()
	}
	roots.AddCert(nintendoRoot)

	tlsConfig := &tls.Config{
		MinVersion:         tls.VersionTLS12,
		ServerName:         nintendoCDNHost,
		InsecureSkipVerify: true, // Verification is performed explicitly in VerifyConnection.
		VerifyConnection: func(state tls.ConnectionState) error {
			if !strings.EqualFold(state.ServerName, nintendoCDNHost) {
				return fmt.Errorf("unexpected TLS server name %q", state.ServerName)
			}
			if len(state.PeerCertificates) == 0 {
				return fmt.Errorf("Wii U CDN did not present a certificate")
			}

			leaf := state.PeerCertificates[0]
			intermediates := x509.NewCertPool()
			for _, cert := range state.PeerCertificates[1:] {
				intermediates.AddCert(cert)
			}

			if err := verifyNintendoCDNIdentity(leaf, nintendoCDNHost); err != nil {
				return err
			}
			_, err := leaf.Verify(x509.VerifyOptions{
				Roots:         roots,
				Intermediates: intermediates,
				KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
			})
			if err != nil {
				return fmt.Errorf("verify Wii U CDN certificate chain: %w", err)
			}
			return nil
		},
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = tlsConfig
	return &http.Client{Transport: transport}, nil
}

func verifyNintendoCDNIdentity(cert *x509.Certificate, host string) error {
	if !strings.EqualFold(host, nintendoCDNHost) {
		return fmt.Errorf("legacy Nintendo certificate fallback is not allowed for %q", host)
	}

	hasSAN := false
	for _, extension := range cert.Extensions {
		if extension.Id.Equal(subjectAltNameOID) {
			hasSAN = true
			break
		}
	}
	if hasSAN {
		if err := cert.VerifyHostname(host); err != nil {
			return fmt.Errorf("verify Wii U CDN SAN hostname: %w", err)
		}
		return nil
	}

	// This is the exact wildcard identity observed on the Nintendo CDN
	// certificate. Do not accept arbitrary Common Names or broader wildcards.
	if cert.Subject.CommonName != "*.wup.shop.nintendo.net" {
		return fmt.Errorf("Wii U CDN certificate has no SAN and unexpected Common Name %q", cert.Subject.CommonName)
	}
	return nil
}
