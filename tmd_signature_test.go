package wiiudownloader

import (
	"os"
	"testing"
)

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

func TestVerifyLiveBOTWTMD(t *testing.T) {
	path := os.Getenv("WIIU_TEST_TMD_PATH")
	if path == "" {
		t.Skip("WIIU_TEST_TMD_PATH is not set")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseTMD(data)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.TitleID != 0x00050000101C9500 {
		t.Fatalf("unexpected live TMD title ID: %016X", parsed.TitleID)
	}
	if err := verifyWiiUTMDSignature(data, parsed); err != nil {
		t.Fatalf("live BOTW TMD failed trusted signature validation: %v", err)
	}
}
