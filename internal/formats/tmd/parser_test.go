package tmd

import (
	"encoding/binary"
	"testing"
)

func TestParseWiiUTMDReadsCPThenCACertificates(t *testing.T) {
	const contentEnd = wiiuContentStart + wiiuContentStride
	data := make([]byte, contentEnd+0x300+0x400)
	data[versionOffset] = VersionWiiU
	binary.BigEndian.PutUint64(data[titleIDOffset:titleIDOffset+8], 0x00050000101C9500)
	binary.BigEndian.PutUint16(data[titleVersionOffset:titleVersionOffset+2], 1)
	binary.BigEndian.PutUint16(data[contentCountOffset:contentCountOffset+2], 1)

	cp := data[contentEnd : contentEnd+0x300]
	ca := data[contentEnd+0x300 : contentEnd+0x300+0x400]
	binary.BigEndian.PutUint32(cp[:4], 0x00010004)
	binary.BigEndian.PutUint32(ca[:4], 0x00010003)

	parsed, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if len(parsed.Certificate1) != 0x300 {
		t.Fatalf("CP certificate length = %#x, want 0x300", len(parsed.Certificate1))
	}
	if len(parsed.Certificate2) != 0x400 {
		t.Fatalf("CA certificate length = %#x, want 0x400", len(parsed.Certificate2))
	}
	if got := binary.BigEndian.Uint32(parsed.Certificate1[:4]); got != 0x00010004 {
		t.Fatalf("first certificate signature type = %#08x, want CP RSA-2048/SHA-256", got)
	}
	if got := binary.BigEndian.Uint32(parsed.Certificate2[:4]); got != 0x00010003 {
		t.Fatalf("second certificate signature type = %#08x, want CA RSA-4096/SHA-256", got)
	}
}
