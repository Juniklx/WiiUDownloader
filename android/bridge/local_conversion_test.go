package bridge

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConvertLocalExtractedBackupToWUA(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "backup")
	for _, dir := range []string{"code", "content", "meta"} {
		if err := os.MkdirAll(filepath.Join(source, dir), 0755); err != nil { t.Fatal(err) }
	}
	if err := os.WriteFile(filepath.Join(source, "meta", "meta.xml"), []byte("<menu><title_id>0005000012345678</title_id><title_version>1</title_version></menu>"), 0644); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(source, "code", "app.xml"), []byte("<app><title_id>0005000012345678</title_id><title_version>0001</title_version></app>"), 0644); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(source, "code", "cos.xml"), []byte("<app><argstr>demo.rpx</argstr></app>"), 0644); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(source, "content", "sample"), []byte("sample"), 0644); err != nil { t.Fatal(err) }
	out := filepath.Join(root, "exports")
	path, err := NewEngine().ConvertLocalTitle(source, out, "wua")
	if err != nil { t.Fatal(err) }
	if path != filepath.Join(out, "backup.wua") { t.Fatalf("unexpected result %q", path) }
	if _, err := os.Stat(path); err != nil { t.Fatal(err) }
	if _, err := os.Stat(filepath.Join(source, "content", "sample")); err != nil { t.Fatal("source not preserved") }
	if _, err := NewEngine().ConvertLocalTitle(source, out, "wua"); err == nil { t.Fatal("overwriting must be rejected") }
}

func TestConvertLocalIncompleteBackup(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "incomplete")
	if err := os.Mkdir(source,0755); err != nil { t.Fatal(err) }
	if err := os.WriteFile(filepath.Join(source,"title.tmd"), []byte("not a TMD"),0644); err != nil { t.Fatal(err) }
	out := filepath.Join(root,"exports")
	if _,err := NewEngine().ConvertLocalTitle(source,out,"wua"); err == nil { t.Fatal("incomplete backup accepted") }
	entries,err := os.ReadDir(out)
	if err != nil || len(entries) != 0 { t.Fatalf("failed conversion left output: %v %v", entries,err) }
}
