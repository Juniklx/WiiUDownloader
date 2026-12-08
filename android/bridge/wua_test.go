package bridge

import (
	"bytes"
	"os"
	"os/exec"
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
		"code/app.xml": []byte("<app><title_id>0005000012345678</title_id><title_version>002A</title_version></app>"),
		"code/cos.xml": []byte("<app><argstr>demo.rpx</argstr></app>"),
		"content/demo.bin": bytes.Repeat([]byte("test"), 70000),
		"content/empty": {},
		"meta/meta.xml": []byte("<menu><title_id>0005000012345678</title_id><title_version>0</title_version></menu>"),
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
	if tool := os.Getenv("WIIU_WUA_CPP_TOOL"); tool != "" {
		extracted := filepath.Join(root,"cpp-extracted")
		cmd := exec.Command(tool, dst, extracted)
		if output, err := cmd.CombinedOutput(); err != nil { t.Fatalf("C++ ZArchive extraction failed: %v\n%s",err,output) }
		for name, expected := range files {
			actual, err := os.ReadFile(filepath.Join(extracted, "0005000012345678_v42", name))
			if err != nil || !bytes.Equal(actual, expected) { t.Fatalf("C++ reader mismatch for %s: %v",name,err) }
		}
		t.Log("Pinned Fractal C++ ZArchive reader successfully extracted every fixture file")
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

func TestWUARejectsMissingOrMalformedMetadata(t *testing.T) {
	for _, scenario := range []string{"missing app", "bad version", "wrong cos root", "wrong title id"} {
		t.Run(scenario,func(t *testing.T){
			root := t.TempDir()
			src := filepath.Join(root,"source")
			for _, dir := range []string{"code","content","meta"} {
				if err := os.MkdirAll(filepath.Join(src,dir),0755);err!=nil{t.Fatal(err)}
			}
			files := map[string]string{
				"code/app.xml":"<app><title_id>0005000012345678</title_id><title_version>000A</title_version></app>",
				"code/cos.xml":"<app><argstr>demo.rpx</argstr></app>",
				"meta/meta.xml":"<menu><title_id>0005000012345678</title_id></menu>",
			}
			switch scenario {
			case "missing app": delete(files,"code/app.xml")
			case "bad version": files["code/app.xml"]="<app><title_id>0005000012345678</title_id><title_version>nothex</title_version></app>"
			case "wrong cos root": files["code/cos.xml"]="<invalid/>"
			case "wrong title id": files["meta/meta.xml"]="<menu><title_id>0005000012349999</title_id></menu>"
			}
			for name,data := range files { if err:=os.WriteFile(filepath.Join(src,name),[]byte(data),0644);err!=nil{t.Fatal(err)} }
			dst:=filepath.Join(root,"bad.wua")
			if err:=exportWUA(src,dst);err==nil{t.Fatal("accepted invalid title metadata")}
			if _,err:=os.Stat(dst);!os.IsNotExist(err){t.Fatal("published failed archive")}
		})
	}
}


func TestUpdateWUARoundTrip(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root,"source")
	for _, dir := range []string{"code","content","meta"} {
		if err := os.MkdirAll(filepath.Join(src,dir),0755);err!=nil{t.Fatal(err)}
	}
	files := map[string][]byte{
		"code/app.xml": []byte("<app><title_id>0005000E101C9500</title_id><title_version>00D0</title_version></app>"),
		"code/cos.xml": []byte("<app><argstr>demo.rpx</argstr></app>"),
		"meta/meta.xml": []byte("<menu><title_id>00050000101C9500</title_id></menu>"),
		"content/demo.bin": bytes.Repeat([]byte("update"),16000),
	}
	for name,data := range files { if err:=os.WriteFile(filepath.Join(src,name),data,0644);err!=nil{t.Fatal(err)} }
	dst:=filepath.Join(root,"update.wua")
	if err:=exportWUA(src,dst);err!=nil{t.Fatal(err)}
	r,err:=zarchive.OpenFromFile(dst)
	if err!=nil{t.Fatal(err)}
	defer r.Close()
	if err:=r.VerifyIntegrity();err!=nil{t.Fatal(err)}
	const titleFolder="0005000e101c9500_v208"
	for name,expected:=range files {
		h:=r.LookUp(titleFolder+"/"+name,true,false)
		if h==zarchive.InvalidNode || r.GetFileSize(h)!=uint64(len(expected)){t.Fatalf("missing update file %s",name)}
		buf:=make([]byte,len(expected))
		n,err:=r.ReadFromFile(h,0,uint64(len(buf)),buf)
		if err!=nil || n!=uint64(len(buf)) || !bytes.Equal(buf,expected){t.Fatalf("update readback mismatch: %s",name)}
	}
	if tool:=os.Getenv("WIIU_WUA_CPP_TOOL");tool!=""{
		extracted:=filepath.Join(root,"cpp-update")
		if output,err:=exec.Command(tool,dst,extracted).CombinedOutput();err!=nil{t.Fatalf("native update extraction: %v %s",err,output)}
		for name,expected:=range files {
			actual,err:=os.ReadFile(filepath.Join(extracted,titleFolder,name))
			if err!=nil || !bytes.Equal(actual,expected){t.Fatalf("native update mismatch: %s: %v",name,err)}
		}
	}
}

func TestCompatibleWUAMetaTitleID(t *testing.T) {
	for _, tc := range []struct{app,meta string; allowed bool}{
		{"0005000E101C9500","00050000101C9500",true},
		{"0005000e101c9500","0005000E101C9500",true},
		{"00050000101C9500","00050000101C9500",true},
		{"0005000E101C9500","00050000101C9400",false},
		{"00050000101C9500","0005000E101C9500",false},
		{"0005000E101C9500","0005000C101C9500",false},
		{"0005000E101C9500","invalid",false},
	} {
		if actual:=compatibleWUAMetaTitleID(tc.app,tc.meta);actual!=tc.allowed{
			t.Errorf("app=%s meta=%s: got %v want %v",tc.app,tc.meta,actual,tc.allowed)
		}
	}
}
