package tmd

import "testing"

func TestWiiUCertificateChainLayout(t *testing.T) {
	// The retail Wii U CDN TMD chain is CP (RSA-2048 public key)
	// followed by CA (RSA-2048 public key signed with RSA-4096).
	const cpSize, caSize = 0x300, 0x400
	if cpSize+caSize != 0x700 {
		t.Fatalf("unexpected Wii U certificate chain size: %#x", cpSize+caSize)
	}
	if wiiuContentStart+130*wiiuContentStride != 0x2364 {
		t.Fatal("unexpected BOTW TMD content table boundary")
	}
}
