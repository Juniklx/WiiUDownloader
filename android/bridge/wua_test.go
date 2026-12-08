package bridge

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	zarchive "github.com/Xpl0itU/zarchive-go"
)

func TestExportWUARoundTrip(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "source")
	for _, dir := range []string{"code", "content", "meta"} {
		if err := os.MkdirAll(filepath.Join(src, dir), 0755); err != nil { t.Fatal(err) }
	}
	files := map[string][]byte{
		"code/demo.rpx": []byte("synthetic executable fixture"),
		"content/demo.bin": bytes.Repeat([]byte("test"), 70000),
		"content/empty": {},
		"meta/meta.xml": []byte("<menu><title_id>0005000012345678</title_id><title_version>42</title_version></menu>"),
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(src, name), data, 0644); err != nil { t.Fatal(err) }
	}
	dst := filepath.Join(root, "fixture.wua")
	if err := exportWUA(src, dst); err != nil { t.Fatal(err) }
	r, err := zarchive.OpenFromFile(dst)
	if err != nil { t.Fatal(err) }
	defer r.Close()
	if err := r.VerifyIntegrity(); err != nil { t.Fatal(err) }
	for name, expected := range files {
		h := r.LookUp("0005000012345678_v42/"+name, true, false)
		if h == zarchive.InvalidNode || r.GetFileSize(h) != uint64(len(expected)) { t.Fatalf("invalid archived file %s",name) }
		if len(expected) > 0 {
			buf := make([]byte, len(expected))
			n, err := r.ReadFromFile(h, 0, uint64(len(buf)), buf)
			if err != nil || n != uint64(len(buf)) || !bytes.Equal(buf, expected) { t.Fatalf("round-trip failed for %s: %v",name,err) }
		}
		if actual, err := os.ReadFile(filepath.Join(src,name)); err != nil || !bytes.Equal(actual, expected) { t.Fatal("source changed") }
	}
	if err := exportWUA(src,dst); err == nil { t.Fatal("must reject overwrite") }
}

func TestExportWUARejectsNUS(t *testing.T) {
	src := t.TempDir()
	dst := filepath.Join(t.TempDir(), "bad.wua")
	if err := os.WriteFile(filepath.Join(src,"title.tmd"), []byte("fixture"),0644); err != nil { t.Fatal(err) }
	if err := exportWUA(src,dst); err == nil { t.Fatal("accepted NUS input") }
	if _,err := os.Stat(dst); !os.IsNotExist(err) { t.Fatal("published failed archive") }
}
