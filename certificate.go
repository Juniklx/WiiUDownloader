package wiiudownloader

import (
	"fmt"
	"net/http"
	"os"
	"path"
	"sync"
)

var (
	cetkMu   sync.Mutex
	cetkData []byte
)

const (
	CETK_CERT_START_OFFSET = 0x350
	CETK_CERT_SIZE         = 0x300
)

func getDefaultCert(progressReporter ProgressReporter, client *http.Client, cachePath string, caCertificate []byte) ([]byte, error) {
	cetkMu.Lock()
	defer cetkMu.Unlock()
	if hasCetkCertData(cetkData) {
		if err := verifyWiiUXSCertificate(cetkData[CETK_CERT_START_OFFSET:CETK_CERT_START_OFFSET+CETK_CERT_SIZE], caCertificate); err == nil {
			return cetkData[CETK_CERT_START_OFFSET : CETK_CERT_START_OFFSET+CETK_CERT_SIZE], nil
		}
		cetkData = nil
	}
	// Keep the temporary CETK and its resume journal beside title.cert. On Android,\n\t// os.TempDir() may resolve to /data/local/tmp, which is not writable by the app.\n\tcetkDir := cachePath
	if err := downloadFile(progressReporter, client, "http://ccs.wup.shop.nintendo.net/ccs/download/000500101000400a/cetk", cetkDir, true); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(cetkDir)
	if err != nil {
		return nil, err
	}
	if err := os.Remove(cetkDir); err != nil {
		return nil, err
	}
	if !hasCetkCertData(data) {
		return nil, fmt.Errorf("failed to download OSv10 cetk, length: %d", len(data))
	}
	xs := data[CETK_CERT_START_OFFSET : CETK_CERT_START_OFFSET+CETK_CERT_SIZE]
	if err := verifyWiiUXSCertificate(xs, caCertificate); err != nil {
		return nil, fmt.Errorf("downloaded Wii U XS certificate is not trusted: %w", err)
	}
	cetkData = data
	return cetkData[CETK_CERT_START_OFFSET : CETK_CERT_START_OFFSET+CETK_CERT_SIZE], nil
}

func GenerateCert(tmd *TMD, outputPath string, progressReporter ProgressReporter, client *http.Client) error {
	if tmd == nil || len(tmd.Certificate1) != 0x300 || len(tmd.Certificate2) != 0x400 {
		return fmt.Errorf("cannot generate title certificate: authenticated Wii U certificate chain is missing")
	}
	cert, err := os.Create(outputPath)
	if err != nil {
		return err
	}
	defer cert.Close()
	if _, err := cert.Write(tmd.Certificate1); err != nil {
		return err
	}
	if _, err := cert.Write(tmd.Certificate2); err != nil {
		return err
	}
	defaultCert, err := getDefaultCert(progressReporter, client, outputPath+".cetk-download", tmd.Certificate2)
	if err != nil {
		return err
	}
	if _, err := cert.Write(defaultCert); err != nil {
		return err
	}
	return nil
}

func hasCetkCertData(data []byte) bool {
	return len(data) >= CETK_CERT_START_OFFSET+CETK_CERT_SIZE
}
