package bridge

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	zarchive "github.com/Xpl0itU/zarchive-go"
)

var wuaTitleID = regexp.MustCompile("^[0-9a-fA-F]{16}$")

// ExportWUA packages an existing, lawfully obtained decrypted title directory.
// It does not download, decrypt, modify, or delete source content.
// Call off the Android UI thread. The current API exports one title per archive.
func (e *Engine) ExportWUA(sourceDirectory, outputFile string) error {
	return exportWUA(sourceDirectory, outputFile)
}

func exportWUA(sourceDirectory, outputFile string) error {
	if strings.TrimSpace(sourceDirectory) == "" || strings.TrimSpace(outputFile) == "" {
		return fmt.Errorf("source and destination are required")
	}
	src, err := filepath.Abs(sourceDirectory)
	if err != nil { return err }
	src, err = filepath.EvalSymlinks(src)
	if err != nil { return err }
	dst, err := filepath.Abs(outputFile)
	if err != nil { return err }
	if !strings.EqualFold(filepath.Ext(dst), ".wua") {
		return fmt.Errorf("destination must have the .wua extension")
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(dst))
	if err != nil { return err }
	dst = filepath.Join(parent, filepath.Base(dst))
	rel, err := filepath.Rel(src, dst)
	if err != nil { return err }
	if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
		return fmt.Errorf("destination must be outside the source directory")
	}
	if _, err := os.Lstat(dst); err == nil {
		return fmt.Errorf("destination already exists")
	} else if !os.IsNotExist(err) { return err }

	// Require an extracted game layout; NUS .app/.h3 files are not WUA input.
	for _, name := range []string{"code", "content", "meta"} {
		info, err := os.Lstat(filepath.Join(src, name))
		if err != nil || !info.IsDir() {
			return fmt.Errorf("source is missing a real %s directory", name)
		}
	}
	root, err := readWUATitleFolder(src)
	if err != nil { return err }

	tmp, err := os.CreateTemp(parent, ".wua-partial-*")
	if err != nil { return err }
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	defer tmp.Close()

	// The pinned library's SimpleWriter does not propagate io.Writer errors.
	// Latch them explicitly and reject a truncated archive before publishing it.
	sink := &archiveSink{file: tmp}
	writer, err := zarchive.NewSimpleWriter(sink)
	if err != nil { return err }
	defer writer.Close()
	if err := writer.MakeDir(root, false); err != nil { return err }

	buffer := make([]byte, 256*1024)
	for _, section := range []string{"code", "content", "meta"} {
		err := filepath.WalkDir(filepath.Join(src, section), func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil { return walkErr }
			if sink.err != nil { return sink.err }
			if entry.Type() & os.ModeSymlink != 0 { return fmt.Errorf("symbolic link not supported: %s", path) }
			relative, err := filepath.Rel(src, path)
			if err != nil { return err }
			archivePath := root + "/" + filepath.ToSlash(relative)
			if entry.IsDir() { return writer.MakeDir(archivePath, false) }
			if !entry.Type().IsRegular() { return fmt.Errorf("non-regular file: %s", path) }
			if err := writer.StartNewFile(archivePath); err != nil { return err }
			f, err := os.Open(path)
			if err != nil { return err }
			defer f.Close()
			for {
				n, readErr := f.Read(buffer)
				if n > 0 {
					if err := writer.AppendData(buffer[:n]); err != nil { return err }
					if sink.err != nil { return sink.err }
				}
				if readErr == io.EOF { break }
				if readErr != nil { return readErr }
			}
			return nil
		})
		if err != nil { return err }
	}
	if err := writer.Finalize(); err != nil { return err }
	if sink.err != nil { return sink.err }
	if err := tmp.Sync(); err != nil { return err }
	if err := tmp.Close(); err != nil { return err }
	reader, err := zarchive.OpenFromFile(tmpPath)
	if err != nil { return fmt.Errorf("open generated archive: %w", err) }
	verifyErr := reader.VerifyIntegrity()
	if verifyErr == nil {
		for _, name := range []string{"code/app.xml", "code/cos.xml", "meta/meta.xml"} {
			handle := reader.LookUp(root+"/"+name, true, false)
			if handle == zarchive.InvalidNode || reader.GetFileSize(handle) == 0 {
				verifyErr = fmt.Errorf("archive missing required metadata: %s", name)
				break
			}
			expected, readErr := os.ReadFile(filepath.Join(src, filepath.FromSlash(name)))
			if readErr != nil { verifyErr = readErr; break }
			if reader.GetFileSize(handle) != uint64(len(expected)) {
				verifyErr = fmt.Errorf("archive metadata size mismatch: %s", name)
				break
			}
			actual := make([]byte, len(expected))
			n, readErr := reader.ReadFromFile(handle, 0, uint64(len(actual)), actual)
			if readErr != nil || n != uint64(len(actual)) || !bytes.Equal(actual, expected) {
				verifyErr = fmt.Errorf("archive metadata readback mismatch: %s", name)
				break
			}
		}
	}
	closeErr := reader.Close()
	if verifyErr != nil { return fmt.Errorf("archive integrity: %w", verifyErr) }
	if closeErr != nil { return closeErr }
	if _, err := os.Lstat(dst); err == nil {
		return fmt.Errorf("destination already exists")
	} else if !os.IsNotExist(err) { return err }
	return os.Rename(tmpPath, dst)
}

type archiveSink struct {
	file io.Writer
	err error
}

func (s *archiveSink) Write(data []byte) (int, error) {
	if s.err != nil { return 0, s.err }
	n, err := s.file.Write(data)
	if err == nil && n != len(data) { err = io.ErrShortWrite }
	s.err = err
	return n, err
}


// Match Fractal/Cemu TitleInfo::ParseAppXml: title_id and title_version
// come from code/app.xml and use hexadecimal notation. The archive folder
// itself uses a sixteen-digit hexadecimal ID and a decimal version.
func readWUATitleFolder(src string) (string, error) {
	var app struct {
		XMLName xml.Name `xml:"app"`
		TitleID string `xml:"title_id"`
		Version string `xml:"title_version"`
	}
	if err := readWUAXML(src, "code/app.xml", &app); err != nil { return "", err }
	id := strings.TrimSpace(app.TitleID)
	if !wuaTitleID.MatchString(id) { return "", fmt.Errorf("invalid title ID in code/app.xml") }
	v := strings.TrimSpace(app.Version)
	if v == "" || len(v) > 4 || !regexp.MustCompile("^[0-9a-fA-F]+$").MatchString(v) {
		return "", fmt.Errorf("invalid hexadecimal title version in code/app.xml: %q", v)
	}
	version, err := strconv.ParseUint(v, 16, 16)
	if err != nil { return "", fmt.Errorf("invalid title version: %w", err) }
	var cos struct { XMLName xml.Name `xml:"app"` }
	if err := readWUAXML(src, "code/cos.xml", &cos); err != nil { return "", err }
	var meta struct {
		XMLName xml.Name `xml:"menu"`
		TitleID string `xml:"title_id"`
	}
	if err := readWUAXML(src, "meta/meta.xml", &meta); err != nil { return "", err }
	if metaID := strings.TrimSpace(meta.TitleID); metaID != "" && !compatibleWUAMetaTitleID(id, metaID) {
		return "", fmt.Errorf("incompatible title IDs: code/app.xml=%s, meta/meta.xml=%s", id, metaID)
	}
	return fmt.Sprintf("%s_v%d", strings.ToLower(id), version), nil
}

func readWUAXML(src, name string, target any) error {
	path := filepath.Join(src, filepath.FromSlash(name))
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > 4<<20 {
		return fmt.Errorf("missing or invalid %s", name)
	}
	data, err := os.ReadFile(path)
	if err != nil { return err }
	if err := xml.Unmarshal(data, target); err != nil {
		return fmt.Errorf("parse %s: %w", name, err)
	}
	return nil
}


// An update's menu metadata may identify the corresponding base game.
// Keep the app.xml title ID authoritative (as in Fractal), and permit only
// the update-to-base relationship for exactly the same lower 32-bit ID.
func compatibleWUAMetaTitleID(appID, metaID string) bool {
	if !wuaTitleID.MatchString(appID) || !wuaTitleID.MatchString(metaID) { return false }
	appID = strings.ToLower(appID)
	metaID = strings.ToLower(metaID)
	if appID == metaID { return true }
	return strings.HasPrefix(appID, "0005000e") &&
		strings.HasPrefix(metaID, "00050000") &&
		appID[8:] == metaID[8:]
}
