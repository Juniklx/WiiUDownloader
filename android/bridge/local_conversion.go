package bridge

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	wiiudownloader "github.com/Xpl0itU/WiiUDownloader"
)

// Serialize local conversions, including across Activity recreation.
var localConversionMu sync.Mutex

// ConvertLocalTitle converts an existing local Wii U backup to an extracted
// directory or a WUA archive. Source files are never removed or overwritten.
func (e *Engine) ConvertLocalTitle(sourceDirectory, outputDirectory, format string) (string, error) {
	if !localConversionMu.TryLock() {
		return "", fmt.Errorf("another local conversion is running")
	}
	defer localConversionMu.Unlock()
	return convertLocalTitle(sourceDirectory, outputDirectory, format)
}

func convertLocalTitle(sourceDirectory, outputDirectory, format string) (string, error) {
	if format != "extracted" && format != "wua" {
		return "", fmt.Errorf("unsupported output format")
	}
	if strings.TrimSpace(sourceDirectory) == "" || strings.TrimSpace(outputDirectory) == "" {
		return "", fmt.Errorf("source and output directories are required")
	}
	source, err := filepath.EvalSymlinks(sourceDirectory)
	if err != nil { return "", err }
	source, err = filepath.Abs(source)
	if err != nil { return "", err }
	if info, err := os.Stat(source); err != nil || !info.IsDir() {
		return "", fmt.Errorf("source is not a directory")
	}
	output, err := filepath.Abs(outputDirectory)
	if err != nil { return "", err }
	// Refuse a destination inside the source, including via an existing symlink.
	if err := os.MkdirAll(output, 0755); err != nil { return "", err }
	output, err = filepath.EvalSymlinks(output)
	if err != nil { return "", err }
	rel, err := filepath.Rel(source, output)
	if err != nil { return "", err }
	if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
		return "", fmt.Errorf("output must be outside the source")
	}
	target := filepath.Join(output, filepath.Base(source))
	if format == "wua" { target += ".wua" }
	if _, err := os.Lstat(target); err == nil {
		return "", fmt.Errorf("destination already exists: %s", target)
	} else if !os.IsNotExist(err) { return "", err }

	extracted := source
	if !isExtractedTitle(source) {
		for _, name := range []string{"title.tmd", "title.tik"} {
			info, err := os.Lstat(filepath.Join(source, name))
			if err != nil || !info.Mode().IsRegular() {
				return "", fmt.Errorf("missing local backup file: %s", name)
			}
		}
		// Use a fresh staging directory on the destination filesystem. The
		// original encrypted backup is not deleted even if conversion fails.
		stage, err := os.MkdirTemp(output, ".extracting-")
		if err != nil { return "", err }
		defer os.RemoveAll(stage)
		extracted = stage
		if err := wiiudownloader.DecryptContents(source, nil, false, stage); err != nil {
			return "", err
		}
		if !isExtractedTitle(stage) {
			return "", fmt.Errorf("extraction did not produce a Wii U code/content/meta title")
		}
	} else if format == "extracted" {
		return "", fmt.Errorf("source is already extracted")
	}

	if format == "wua" {
		if err := exportWUA(extracted, target); err != nil { return "", err }
		return target, nil
	}

	if _, err := os.Lstat(target); err == nil {
		return "", fmt.Errorf("destination already exists: %s", target)
	} else if !os.IsNotExist(err) { return "", err }
	if err := os.Rename(extracted, target); err != nil { return "", err }
	return target, nil
}

func isExtractedTitle(path string) bool {
	for _, name := range []string{"code", "content", "meta"} {
		info, err := os.Lstat(filepath.Join(path, name))
		if err != nil || !info.IsDir() { return false }
	}
	info, err := os.Lstat(filepath.Join(path, "meta", "meta.xml"))
	return err == nil && info.Mode().IsRegular()
}
