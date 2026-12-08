package bridge

import (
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
	metaPath := filepath.Join(src, "meta", "meta.xml")
	info, err := os.Lstat(metaPath)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4<<20 {
		return fmt.Errorf("invalid meta/meta.xml")
	}
	metadata, err := os.ReadFile(metaPath)
	if err != nil { return err }
	var meta struct {
		TitleID string `xml:"title_id"`
		Version string `xml:"title_version"`
	}
	if err := xml.Unmarshal(metadata, &meta); err != nil { return fmt.Errorf("parse meta.xml: %w", err) }
	id := strings.TrimSpace(meta.TitleID)
	if !wuaTitleID.MatchString(id) { return fmt.Errorf("invalid title ID in meta.xml") }
	version, err := strconv.ParseUint(strings.TrimSpace(meta.Version), 10, 16)
	if err != nil { return fmt.Errorf("invalid decimal title version in meta.xml: %w", err) }
	root := fmt.Sprintf("%s_v%d", strings.ToLower(id), version)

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
