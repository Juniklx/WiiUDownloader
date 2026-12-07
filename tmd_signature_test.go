package wiiudownloader

import "testing"

func TestVerifyWiiUTMDSignatureRejectsMissingCertificates(t *testing.T) {
	tmd := &TMD{Version: TMD_VERSION_WIIU}
	data := make([]byte, 0x204)
	if err := verifyWiiUTMDSignature(data, tmd); err == nil {
		t.Fatal("expected missing certificate chain to be rejected")
	}
}

func TestNintendoRSAPublicKeyRejectsOutOfBoundsKey(t *testing.T) {
	if _, err := nintendoRSAPublicKey(make([]byte, 32), 0x1C8); err == nil {
		t.Fatal("expected out-of-bounds RSA key to be rejected")
	}
}

func TestNintendoRSAPublicKeyRejectsInvalidExponent(t *testing.T) {
	cert := make([]byte, 0x300)
	cert[0x1C8] = 0x80
	// Exponent zero is invalid.
	if _, err := nintendoRSAPublicKey(cert, 0x1C8); err == nil {
		t.Fatal("expected invalid RSA exponent to be rejected")
	}
}
