package bridge

import "testing"

// This exercises the embedded PEM, pinned fingerprint, CA constraints,
// self-signature and TLS client construction (not just hostname matching).
func TestNewNintendoCDNHTTPClientInitialization(t *testing.T) {
	client, err := newNintendoCDNHTTPClient()
	if err != nil {
		t.Fatalf("initialize secure Wii U CDN client: %v", err)
	}
	if client == nil || client.Transport == nil {
		t.Fatal("secure Wii U CDN client has no transport")
	}
}
