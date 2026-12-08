package wiiudownloader

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func rangeFixtureOptions(data []byte) downloadOptions {
	return downloadOptions{
		ExpectedSize:int64(len(data)),AllowResume:true,
		Validate:func(path string) error {
			actual,err:=os.ReadFile(path)
			if err!=nil { return err }
			if !bytes.Equal(actual,data) { return errors.New("fixture bytes differ") }
			return nil
		},
	}
}

func TestRangeDownloadsShareConnectionBudget(t *testing.T) {
	data:=bytes.Repeat([]byte("range test fixture"),1024)
	var active,peak,requests atomic.Int32
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request) {
		var start,end int64
		if _,err:=fmt.Sscanf(r.Header.Get("Range"),"bytes=%d-%d",&start,&end);err!=nil || start<0 || end<start || end>=int64(len(data)) {
			http.Error(w,"bad range",http.StatusBadRequest);return
		}
		requests.Add(1)
		n:=active.Add(1)
		for {
			old:=peak.Load()
			if n<=old || peak.CompareAndSwap(old,n) { break }
		}
		time.Sleep(15*time.Millisecond)
		active.Add(-1)
		w.Header().Set("Content-Range",fmt.Sprintf("bytes %d-%d/%d",start,end,len(data)))
		w.Header().Set("Content-Length",fmt.Sprint(end-start+1))
		w.WriteHeader(http.StatusPartialContent)
		_,_=w.Write(data[start:end+1])
	}))
	defer server.Close()
	slots:=make(chan struct{},2)
	root:=t.TempDir()
	opts:=rangeFixtureOptions(data)
	var wg sync.WaitGroup
	errs:=make(chan error,2)
	for i:=0;i<2;i++ {
		dst:=filepath.Join(root,fmt.Sprintf("test-%d.app",i))
		wg.Add(1)
		go func(){
			defer wg.Done()
			errs<-downloadRanges(context.Background(),slots,nil,server.Client(),server.URL,dst,opts,4096)
		}()
	}
	wg.Wait()
	close(errs)
	for err:=range errs { if err!=nil { t.Fatal(err) } }
	if peak.Load()!=2 { t.Fatalf("peak concurrency %d, expected 2",peak.Load()) }
	if requests.Load()!=int32(2*((len(data)+4095)/4096)) { t.Fatalf("wrong range count: %d",requests.Load()) }
	for i:=0;i<2;i++ {
		dst:=filepath.Join(root,fmt.Sprintf("test-%d.app",i))
		if err:=opts.Validate(dst);err!=nil { t.Fatal(err) }
		for _,path:=range []string{rangePart(dst),rangeJournal(dst)} {
			if _,err:=os.Stat(path);!os.IsNotExist(err) { t.Fatalf("temporary file remains: %s",path) }
		}
	}
}

func TestRangeResumeReusesOnlyHashVerifiedChunks(t *testing.T) {
	const chunk int64=1024
	data:=bytes.Repeat([]byte("0123456789abcdef"),256)
	var mu sync.Mutex
	requests:=make(map[int64]int)
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		var start,end int64
		if _,err:=fmt.Sscanf(r.Header.Get("Range"),"bytes=%d-%d",&start,&end);err!=nil || start<0 || end<start || end>=int64(len(data)){
			http.Error(w,"bad range",400);return
		}
		mu.Lock();requests[start]++;mu.Unlock()
		w.Header().Set("Content-Range",fmt.Sprintf("bytes %d-%d/%d",start,end,len(data)))
		w.Header().Set("Content-Length",fmt.Sprint(end-start+1))
		w.WriteHeader(206)
		_,_=w.Write(data[start:end+1])
	}))
	defer server.Close()
	dst:=filepath.Join(t.TempDir(),"resume.app")
	file,state,err:=openRangeState(context.Background(),dst,server.URL,int64(len(data)),chunk)
	if err!=nil { t.Fatal(err) }
	if _,err:=file.WriteAt(data[:chunk],0);err!=nil { t.Fatal(err) }
	state.Completed[0]=hashSegmentHex(data[:chunk])
	if _,err:=file.WriteAt(make([]byte,chunk),chunk);err!=nil { t.Fatal(err) }
	state.Completed[1]=hashSegmentHex(data[chunk:2*chunk])
	if err:=file.Close();err!=nil { t.Fatal(err) }
	if err:=writeRangeState(rangeJournal(dst),state);err!=nil { t.Fatal(err) }
	if err:=downloadRanges(context.Background(),make(chan struct{},4),nil,server.Client(),server.URL,dst,rangeFixtureOptions(data),chunk);err!=nil { t.Fatal(err) }
	mu.Lock()
	defer mu.Unlock()
	if requests[0]!=0 || requests[chunk]!=1 || requests[2*chunk]!=1 || requests[3*chunk]!=1 {
		t.Fatalf("unexpected resumed requests: %v",requests)
	}
}

func TestRangeRejectsMalformedResponseWithoutPublishing(t *testing.T) {
	data:=bytes.Repeat([]byte{42},4096)
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		w.Header().Set("Content-Range","bytes 1-1024/4096")
		w.WriteHeader(http.StatusPartialContent)
		_,_=w.Write(data[:1024])
	}))
	defer server.Close()
	dst:=filepath.Join(t.TempDir(),"bad.app")
	err:=downloadRanges(context.Background(),make(chan struct{},1),nil,server.Client(),server.URL,dst,rangeFixtureOptions(data),1024)
	if !errors.Is(err,errRangeUnsupported) { t.Fatalf("unexpected error %v",err) }
	if _,err:=os.Stat(dst);!os.IsNotExist(err) { t.Fatal("invalid final file published") }
}

func TestRangeCancellationPreservesCompletedJournal(t *testing.T) {
	data:=bytes.Repeat([]byte{42},4096)
	started:=make(chan struct{},1)
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		select { case started<-struct{}{}: default: }
		<-r.Context().Done()
	}))
	defer server.Close()
	dst:=filepath.Join(t.TempDir(),"cancel.app")
	file,state,err:=openRangeState(context.Background(),dst,server.URL,int64(len(data)),1024)
	if err!=nil { t.Fatal(err) }
	if _,err:=file.WriteAt(data[:1024],0);err!=nil { t.Fatal(err) }
	state.Completed[0]=hashSegmentHex(data[:1024])
	if err:=file.Close();err!=nil { t.Fatal(err) }
	if err:=writeRangeState(rangeJournal(dst),state);err!=nil { t.Fatal(err) }
	ctx,cancel:=context.WithCancel(context.Background())
	defer cancel()
	result:=make(chan error,1)
	go func(){result<-downloadRanges(ctx,make(chan struct{},1),nil,server.Client(),server.URL,dst,rangeFixtureOptions(data),1024)}()
	select {
	case <-started: cancel()
	case <-time.After(3*time.Second): t.Fatal("request not started")
	}
	select {
	case err:=<-result: if err==nil { t.Fatal("cancel unexpectedly succeeded") }
	case <-time.After(3*time.Second): t.Fatal("cancel did not stop request")
	}
	file,state,err=openRangeState(context.Background(),dst,server.URL,int64(len(data)),1024)
	if err!=nil { t.Fatal(err) }
	defer file.Close()
	if len(state.Completed)!=1 || state.Completed[0]!=hashSegmentHex(data[:1024]) { t.Fatalf("lost completed chunks: %v",state.Completed) }
	if _,err:=os.Stat(dst);!os.IsNotExist(err) { t.Fatal("cancelled final file published") }
}

type rangeZeroReader struct{}
func (rangeZeroReader) Read(p []byte)(int,error){clear(p);return len(p),nil}

func TestUnsupportedRangeFallsBackToSequential(t *testing.T) {
	var ranges,normal atomic.Int32
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.Header.Get("Range")!="" {
			ranges.Add(1)
			w.WriteHeader(http.StatusOK)
			return
		}
		normal.Add(1)
		w.Header().Set("Content-Length",fmt.Sprint(rangeMinSize))
		_,_=io.CopyN(w,rangeZeroReader{},rangeMinSize)
	}))
	defer server.Close()
	dst:=filepath.Join(t.TempDir(),"fallback.app")
	opts:=downloadOptions{ExpectedSize:rangeMinSize,AllowResume:true,Validate:func(path string)error{
		if err:=finalFileSizeMatches(path,rangeMinSize);err!=nil { return err }
		f,err:=os.Open(path);if err!=nil{return err};defer f.Close()
		buf:=make([]byte,128*1024)
		for { n,err:=f.Read(buf);for _,b:=range buf[:n]{if b!=0{return errors.New("unexpected fixture data")}}
			if err==io.EOF{return nil};if err!=nil{return err}
		}
	}}
	if err:=downloadContentWithRanges(context.Background(),make(chan struct{},2),true,nil,server.Client(),server.URL,dst,opts);err!=nil { t.Fatal(err) }
	if ranges.Load()<1 || normal.Load()!=1 { t.Fatalf("range=%d normal=%d",ranges.Load(),normal.Load()) }
	if err:=opts.Validate(dst);err!=nil { t.Fatal(err) }
	for _,p:=range []string{rangePart(dst),rangeJournal(dst)}{
		if _,err:=os.Stat(p);!os.IsNotExist(err){t.Fatalf("fallback left %s",p)}
	}
}


func TestRangeChunkSelectionPreservesExistingJournal(t *testing.T) {
	dst:=filepath.Join(t.TempDir(),"test.app")
	const total int64=64<<20
	url:="https://example.test/content"
	file,state,err:=openRangeState(context.Background(),dst,url,total,8<<20)
	if err!=nil {t.Fatal(err)}
	if err:=file.Close();err!=nil {t.Fatal(err)}
	if err:=writeRangeState(rangeJournal(dst),state);err!=nil {t.Fatal(err)}
	if n:=preferredRangeChunk(nil,dst,url,total);n!=8<<20 {t.Fatalf("existing chunk size lost: %d",n)}
	if n:=preferredRangeChunk(nil,dst,url+"-other",total);n!=rangeChunkSize {t.Fatalf("wrong URL reused old chunk size: %d",n)}
}

func TestDownloadTuningBounds(t *testing.T) {
	for _,n:=range []int{4,8,16,32,64,128} {
		if !ValidDownloadConnections(n) {t.Fatalf("connection mode %d rejected",n)}
	}
	for _,n:=range []int{-1,0,1,12,48,129,256} {
		if ValidDownloadConnections(n) {t.Fatalf("invalid connection mode %d accepted",n)}
	}
	for _,n:=range []int{4,8,16,32,64} {
		if !ValidRangeChunkMiB(n) {t.Fatalf("chunk %d rejected",n)}
	}
	for _,n:=range []int{0,1,12,128} {
		if ValidRangeChunkMiB(n) {t.Fatalf("invalid chunk %d accepted",n)}
	}
}
