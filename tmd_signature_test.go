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

func TestVerifyLiveWiiUXSCertificate(t *testing.T) {
	tmdPath := os.Getenv("WIIU_TEST_TMD_PATH")
	cetkPath := os.Getenv("WIIU_TEST_SYSTEM_CETK_PATH")
	if tmdPath == "" || cetkPath == "" {
		t.Skip("live BOTW TMD or system cetk path is not set")
	}
	tmdData, err := os.ReadFile(tmdPath)
	if err != nil { t.Fatal(err) }
	tmd, err := ParseTMD(tmdData)
	if err != nil { t.Fatal(err) }
	if err := verifyWiiUTMDSignature(tmdData, tmd); err != nil {
		t.Fatalf("BOTW TMD trust validation failed: %v", err)
	}
	cetk, err := os.ReadFile(cetkPath)
	if err != nil { t.Fatal(err) }
	if len(cetk) < CETK_CERT_START_OFFSET+CETK_CERT_SIZE {
		t.Fatalf("system cetk too short: %d", len(cetk))
	}
	xs := cetk[CETK_CERT_START_OFFSET:CETK_CERT_START_OFFSET+CETK_CERT_SIZE]
	if err := verifyWiiUXSCertificate(xs, tmd.Certificate2); err != nil {
		t.Fatalf("live Wii U XS certificate failed trust validation: %v", err)
	}
}
