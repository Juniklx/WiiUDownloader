package wiiudownloader

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"strings"
)

const (
	wiiUTMDIssuer       = "Root-CA00000003-CP0000000b"
	wiiUTMDBundleSHA256 = "915F773A0782D427C4CEF5492533E8ECF6FEA1EB8CCF596E69BA2A388D738AE1"
)

func verifyWiiUTMDSignature(data []byte, tmd *TMD) error {
	if tmd == nil || tmd.Version != TMD_VERSION_WIIU {
		return errors.New("Wii U TMD signature verifier received an invalid TMD")
	}
	if len(data) < 0x204 {
		return errors.New("Wii U TMD signed header is truncated")
	}
	if binary.BigEndian.Uint32(data[0:4]) != 0x00010004 {
		return errors.New("unsupported Wii U TMD signature type")
	}
	if strings.TrimRight(string(data[0x140:0x180]), "\x00") != wiiUTMDIssuer {
		return errors.New("untrusted Wii U TMD issuer")
	}
	if len(tmd.Certificate1) != 0x300 || len(tmd.Certificate2) != 0x400 {
		return errors.New("Wii U TMD is missing its complete certificate chain")
	}

	bundle := make([]byte, 0, 0x700)
	bundle = append(bundle, tmd.Certificate1...)
	bundle = append(bundle, tmd.Certificate2...)
	bundleHash := sha256.Sum256(bundle)
	if fmt.Sprintf("%X", bundleHash) != wiiUTMDBundleSHA256 {
		return errors.New("Wii U TMD certificate bundle fingerprint is not trusted")
	}

	cp := tmd.Certificate1
	ca := tmd.Certificate2
	if binary.BigEndian.Uint32(cp[0:4]) != 0x00010004 ||
		binary.BigEndian.Uint32(cp[0x180:0x184]) != 1 ||
		strings.TrimRight(string(cp[0x140:0x180]), "\x00") != "Root-CA00000003" ||
		strings.TrimRight(string(cp[0x184:0x1C4]), "\x00") != "CP0000000b" {
		return errors.New("Wii U CP signer certificate has an unexpected structure")
	}
	if binary.BigEndian.Uint32(ca[0:4]) != 0x00010003 ||
		binary.BigEndian.Uint32(ca[0x280:0x284]) != 1 ||
		strings.TrimRight(string(ca[0x240:0x280]), "\x00") != "Root" ||
		strings.TrimRight(string(ca[0x284:0x2C4]), "\x00") != "CA00000003" {
		return errors.New("Wii U root CA certificate has an unexpected structure")
	}

	caKey, err := nintendoRSAPublicKey(ca, 0x2C8)
	if err != nil {
		return fmt.Errorf("invalid Wii U CA public key: %w", err)
	}
	cpCertDigest := sha256.Sum256(cp[0x140:])
	if err := rsa.VerifyPKCS1v15(caKey, crypto.SHA256, cpCertDigest[:], cp[4:0x104]); err != nil {
		return fmt.Errorf("Wii U CP certificate signature is invalid: %w", err)
	}

	cpKey, err := nintendoRSAPublicKey(cp, 0x1C8)
	if err != nil {
		return fmt.Errorf("invalid Wii U CP public key: %w", err)
	}
	tmdDigest := sha256.Sum256(data[0x140:0x204])
	if err := rsa.VerifyPKCS1v15(cpKey, crypto.SHA256, tmdDigest[:], data[4:0x104]); err != nil {
		return fmt.Errorf("Wii U TMD signature is invalid: %w", err)
	}
	return nil
}

func nintendoRSAPublicKey(cert []byte, modulusOffset int) (*rsa.PublicKey, error) {
	if modulusOffset < 0 || modulusOffset+0x104 > len(cert) {
		return nil, errors.New("RSA public key is outside certificate bounds")
	}
	modulus := new(big.Int).SetBytes(cert[modulusOffset : modulusOffset+0x100])
	exponent := binary.BigEndian.Uint32(cert[modulusOffset+0x100 : modulusOffset+0x104])
	if modulus.Sign() <= 0 || exponent < 3 || exponent > 1<<31-1 || exponent%2 == 0 {
		return nil, errors.New("invalid RSA public key parameters")
	}
	return &rsa.PublicKey{N: modulus, E: int(exponent)}, nil
}
