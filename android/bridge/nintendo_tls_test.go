package bridge

import (
	"crypto/x509"
	"crypto/x509/pkix"
	"testing"
)

func TestVerifyNintendoCDNIdentityLegacyCommonName(t *testing.T) {
	cert := &x509.Certificate{}
	cert.Subject.CommonName = "*.wup.shop.nintendo.net"

	if err := verifyNintendoCDNIdentity(cert, nintendoCDNHost); err != nil {
		t.Fatalf("expected exact legacy Nintendo CDN CN to be accepted: %v", err)
	}
}

func TestVerifyNintendoCDNIdentityRejectsOtherHost(t *testing.T) {
	cert := &x509.Certificate{}
	cert.Subject.CommonName = "*.wup.shop.nintendo.net"

	if err := verifyNintendoCDNIdentity(cert, "example.com"); err == nil {
		t.Fatal("expected legacy CN fallback to reject any other host")
	}
}

func TestVerifyNintendoCDNIdentityRejectsUnexpectedCommonName(t *testing.T) {
	cert := &x509.Certificate{}
	cert.Subject.CommonName = "*.example.com"

	if err := verifyNintendoCDNIdentity(cert, nintendoCDNHost); err == nil {
		t.Fatal("expected unexpected Common Name to be rejected")
	}
}

func TestVerifyNintendoCDNIdentitySANOverridesCommonName(t *testing.T) {
	cert := &x509.Certificate{
		DNSNames: []string{"wrong.example.com"},
		Extensions: []pkix.Extension{{
			Id:    subjectAltNameOID,
			Value: []byte{0x30, 0x00},
		}},
	}
	cert.Subject.CommonName = "*.wup.shop.nintendo.net"

	if err := verifyNintendoCDNIdentity(cert, nintendoCDNHost); err == nil {
		t.Fatal("expected present but mismatched SAN to reject legacy CN fallback")
	}
}

func TestVerifyNintendoCDNIdentityAcceptsMatchingSAN(t *testing.T) {
	cert := &x509.Certificate{
		DNSNames: []string{nintendoCDNHost},
		Extensions: []pkix.Extension{{
			Id:    subjectAltNameOID,
			Value: []byte{0x30, 0x00},
		}},
	}

	if err := verifyNintendoCDNIdentity(cert, nintendoCDNHost); err != nil {
		t.Fatalf("expected matching SAN to be accepted: %v", err)
	}
}
