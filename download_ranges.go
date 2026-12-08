package wiiudownloader

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"
)

const rangeChunkSize int64 = 16 << 20
const rangeMinSize int64 = 64 << 20

var errRangeUnsupported = errors.New("server did not return a valid bounded HTTP range")
var errRangeIntegrity = errors.New("segmented content failed final integrity verification")

func takeSlot(ctx context.Context, slots chan struct{}) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case slots <- struct{}{}:
		return nil
	}
}

func downloadWithSlot(ctx context.Context, slots chan struct{}, p ProgressReporter, client *http.Client, url, dst string, opts downloadOptions) error {
	if opts.LargeSequentialSlots != nil && opts.ExpectedSize >= rangeMinSize {
		if err := takeSlot(ctx, opts.LargeSequentialSlots); err != nil { return err }
		defer func(){ <-opts.LargeSequentialSlots }()
	}
	if err := takeSlot(ctx, slots); err != nil { return err }
	defer func(){ <-slots }()
	defer trackDownloadSlot(p)()
	if err := ctx.Err(); err != nil { return err }
	return downloadFileWithOptions(ctx, p, client, url, dst, opts)
}

func rangePart(dst string) string { return dst + ".range.part" }
func rangeJournal(dst string) string { return dst + ".range.json" }

func cleanupRanges(dst string) error {
	for _, path := range []string{rangePart(dst), rangeJournal(dst)} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) { return err }
	}
	return nil
}

// Preserve previously downloaded sequential prefixes. Range mode uses its own
// sparse file and journal and never interprets a sparse file as a prefix.
func downloadContentWithRanges(ctx context.Context, slots chan struct{}, enabled bool, p ProgressReporter, client *http.Client, url, dst string, opts downloadOptions) error {
	normal := func() error {
		if err := downloadWithSlot(ctx, slots, p, client, url, dst, opts); err != nil { return err }
		return cleanupRanges(dst)
	}
	if !enabled || opts.ExpectedSize < rangeMinSize || opts.Validate == nil || !opts.AllowResume {
		return normal()
	}
	for _, path := range []string{dst, partPathFor(dst), statePathFor(dst)} {
		if _, err := os.Stat(path); err == nil { return normal() } else if !os.IsNotExist(err) { return err }
	}
	chunk := preferredRangeChunk(p, dst, url, opts.ExpectedSize)
	err := downloadRanges(ctx, slots, p, client, url, dst, opts, chunk)
	if errors.Is(err, errRangeUnsupported) || errors.Is(err, errRangeIntegrity) {
		if ctx.Err() != nil || isCancelled(p) { return errCancel }
		if err := cleanupRanges(dst); err != nil { return err }
		if p != nil { p.SetTotalDownloadedForFile(filepath.Base(dst), 0) }
		return normal()
	}
	return err
}

type rangeState struct {
	URL string `json:"url"`
	Size int64 `json:"size"`
	Chunk int64 `json:"chunk"`
	Completed map[int64]string `json:"completed_sha256"`
}

func writeRangeState(path string, state *rangeState) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".range-journal-*")
	if err != nil { return err }
	defer os.Remove(tmp.Name())
	if err := json.NewEncoder(tmp).Encode(state); err != nil { tmp.Close(); return err }
	if err := tmp.Sync(); err != nil { tmp.Close(); return err }
	if err := tmp.Close(); err != nil { return err }
	return os.Rename(tmp.Name(), path)
}

func chunkBounds(index, chunk, total int64) (int64,int64) {
	start := index * chunk
	size := min(chunk, total-start)
	return start, size
}

// Revalidate completed chunks on every resume. A torn journal, missing data or
// corrupted chunk never authorizes publication of the final file.
func openRangeState(ctx context.Context, dst, url string, total, chunk int64) (*os.File, *rangeState, error) {
	state := &rangeState{URL:url, Size:total, Chunk:chunk, Completed:make(map[int64]string)}
	file, err := os.OpenFile(rangePart(dst), os.O_CREATE|os.O_RDWR, 0644)
	if err != nil { return nil,nil,err }
	success := false
	defer func(){ if !success { file.Close() } }()
	info, err := file.Stat()
	if err != nil { return nil,nil,err }
	data, err := os.ReadFile(rangeJournal(dst))
	if err != nil && !os.IsNotExist(err) { return nil,nil,err }
	var saved rangeState
	if err == nil && json.Unmarshal(data,&saved)==nil && saved.URL==url && saved.Size==total && saved.Chunk==chunk && info.Size()==total {
		count := 1+(total-1)/chunk
		buffer := make([]byte,128*1024)
		for index, want := range saved.Completed {
			if ctx.Err()!=nil { return nil,nil,ctx.Err() }
			if index<0 || index>=count { continue }
			start,size:=chunkBounds(index,chunk,total)
			h:=sha256.New()
			n,err:=io.CopyBuffer(h,io.NewSectionReader(file,start,size),buffer)
			if err==nil && n==size && hex.EncodeToString(h.Sum(nil))==want {
				state.Completed[index]=want
			}
		}
	} else {
		if err:=file.Truncate(0);err!=nil { return nil,nil,err }
		if err:=file.Truncate(total);err!=nil { return nil,nil,err }
	}
	if err:=writeRangeState(rangeJournal(dst),state);err!=nil { return nil,nil,err }
	success=true
	return file,state,nil
}

type rangeProgress struct {
	mu sync.Mutex
	p ProgressReporter
	name string
	total int64
}
func (r *rangeProgress) add(n int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.total+=n
	if r.p!=nil { r.p.UpdateDownloadProgress(n,r.name) }
}
func (r *rangeProgress) rollback(n int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.total-=n
	if r.p!=nil { r.p.SetTotalDownloadedForFile(r.name,r.total) }
}

type rangeSink struct {
	ctx context.Context
	p ProgressReporter
	out io.Writer
	progress *rangeProgress
	written int64
}
func (s *rangeSink) Write(data []byte) (int,error) {
	if err:=s.ctx.Err();err!=nil { return 0,err }
	if !waitUntilResumed(s.p) { return 0,errCancel }
	if err:=s.ctx.Err();err!=nil { return 0,err }
	n,err:=s.out.Write(data)
	if n>0 {
		s.written+=int64(n)
		s.progress.add(int64(n))
	}
	return n,err
}

func downloadRangeOnce(ctx context.Context, slots chan struct{}, p ProgressReporter, client *http.Client, url string, file *os.File, start,size,total int64, userAgent string, progress *rangeProgress) (string,int64,error) {
	if !waitUntilResumed(p) { return "",0,errCancel }
	if err:=takeSlot(ctx,slots);err!=nil { return "",0,err }
	defer func(){ <-slots }()
	defer trackDownloadSlot(p)()
	attemptCtx,cancel:=context.WithCancel(ctx)
	defer cancel()
	timer:=time.AfterFunc(downloadTimeout,cancel)
	defer timer.Stop()
	req,err:=http.NewRequestWithContext(attemptCtx,http.MethodGet,url,nil)
	if err!=nil { return "",0,err }
	end:=start+size-1
	req.Header.Set("Range",fmt.Sprintf("bytes=%d-%d",start,end))
	req.Header.Set("Accept-Encoding","identity")
	if userAgent!="" { req.Header.Set("User-Agent",userAgent) }
	resp,err:=client.Do(req)
	if err!=nil { return "",0,err }
	defer resp.Body.Close()
	if resp.StatusCode==http.StatusOK || resp.StatusCode==http.StatusRequestedRangeNotSatisfiable {
		return "",0,errRangeUnsupported
	}
	if resp.StatusCode!=http.StatusPartialContent {
		return "",0,fmt.Errorf("range request HTTP %d",resp.StatusCode)
	}
	if resp.Header.Get("Content-Range")!=fmt.Sprintf("bytes %d-%d/%d",start,end,total) ||
		(resp.ContentLength>=0 && resp.ContentLength!=size) ||
		(resp.Header.Get("Content-Encoding")!="" && resp.Header.Get("Content-Encoding")!="identity") {
		return "",0,errRangeUnsupported
	}
	hash:=sha256.New()
	sink:=&rangeSink{ctx:attemptCtx,p:p,out:measuredWriter(io.MultiWriter(io.NewOffsetWriter(file,start),hash),p),progress:progress}
	reader:=&watchdogReader{Reader:measuredReader(resp.Body,p),timer:timer}
	n,err:=io.CopyBuffer(sink,io.LimitReader(reader,size),make([]byte,128*1024))
	if err!=nil { return "",sink.written,err }
	if n!=size { return "",sink.written,io.ErrUnexpectedEOF }
	var extra [1]byte
	if n,err:=io.ReadFull(reader,extra[:]); n!=0 || err!=io.EOF {
		if n!=0 { return "",sink.written,errRangeUnsupported }
		return "",sink.written,err
	}
	return hex.EncodeToString(hash.Sum(nil)),sink.written,nil
}

func downloadRanges(ctx context.Context, slots chan struct{}, p ProgressReporter, client *http.Client, url,dst string, opts downloadOptions, chunk int64) error {
	if chunk<=0 || opts.ExpectedSize<=0 || opts.Validate==nil { return fmt.Errorf("invalid range options") }
	ctx,cancel:=context.WithCancel(ctx)
	defer cancel()
	stop:=monitorCancellation(ctx,cancel,p)
	defer stop()
	if !waitUntilResumed(p) { return errCancel }
	file,state,err:=openRangeState(ctx,dst,url,opts.ExpectedSize,chunk)
	if err!=nil { return err }
	defer file.Close()
	count:=1+(opts.ExpectedSize-1)/chunk
	progress:=&rangeProgress{p:p,name:filepath.Base(dst)}
	missing:=make([]int64,0)
	for i:=int64(0);i<count;i++ {
		if _,ok:=state.Completed[i];ok {
			_,size:=chunkBounds(i,chunk,opts.ExpectedSize)
			progress.total+=size
		} else { missing=append(missing,i) }
	}
	if p!=nil { p.SetTotalDownloadedForFile(progress.name,progress.total) }
	var next atomic.Int64
	var journalMu sync.Mutex
	group,groupCtx:=errgroup.WithContext(ctx)
	// Workers acquire global slots only while transferring. No worker holds
	// a file-level slot while waiting for nested range slots.
	for worker:=0;worker<min(32,cap(slots),len(missing));worker++ {
		group.Go(func() error {
			for {
				if err:=groupCtx.Err();err!=nil { return err }
				idx:=next.Add(1)-1
				if idx>=int64(len(missing)) { return nil }
				index:=missing[idx]
				start,size:=chunkBounds(index,chunk,opts.ExpectedSize)
				for attempt:=1;;attempt++ {
					sum,written,err:=downloadRangeOnce(groupCtx,slots,p,client,url,file,start,size,opts.ExpectedSize,opts.UserAgent,progress)
					if err==nil {
						journalMu.Lock()
						state.Completed[index]=sum
						err=timedDownloadOperation(p, "journal", func() error { return writeRangeState(rangeJournal(dst),state) })
						journalMu.Unlock()
						if err!=nil { return err }
						break
					}
					progress.rollback(written)
					if errors.Is(err,errRangeUnsupported) { return err }
					if isCancelled(p) { return errCancel }
					if groupCtx.Err()!=nil { return groupCtx.Err() }
					if !shouldRetry(p,opts.DoRetries,attempt) { return err }
					if !retrySleep(groupCtx,p) { return errCancel }
				}
			}
		})
	}
	if err:=group.Wait();err!=nil { return err }
	if ctx.Err()!=nil || isCancelled(p) { return errCancel }
	if len(state.Completed)!=int(count) { return fmt.Errorf("incomplete range journal") }
	if err:=file.Sync();err!=nil { return err }
	if err:=file.Close();err!=nil { return err }
	if err:=finalFileSizeMatches(rangePart(dst),opts.ExpectedSize);err!=nil { return err }
	if err:=timedValidation(p,func() error { return opts.Validate(rangePart(dst)) });err!=nil { return fmt.Errorf("%w: %v",errRangeIntegrity,err) }
	if ctx.Err()!=nil || isCancelled(p) { return errCancel }
	if _,err:=os.Stat(dst);err==nil { return fmt.Errorf("destination already exists") } else if !os.IsNotExist(err) { return err }
	if err:=os.Rename(rangePart(dst),dst);err!=nil { return err }
	if p!=nil { p.MarkFileAsDone(progress.name) }
	return cleanupRanges(dst)
}


func ValidRangeChunkMiB(n int) bool {
	return n >= 4 && n <= 64 && n&(n-1) == 0
}

func preferredRangeChunk(p ProgressReporter, dst,url string,total int64) int64 {
	// Existing valid journals retain their original chunk size. Otherwise a
	// settings change could discard verified bytes from an interrupted run.
	if data,err:=os.ReadFile(rangeJournal(dst));err==nil {
		var saved rangeState
		if json.Unmarshal(data,&saved)==nil && saved.URL==url && saved.Size==total &&
			saved.Chunk%(1<<20)==0 && ValidRangeChunkMiB(int(saved.Chunk>>20)) {
			if info,err:=os.Stat(rangePart(dst));err==nil && info.Size()==total { return saved.Chunk }
		}
	}
	if policy,ok:=p.(interface{ RangeChunkMiB() int });ok {
		if n:=policy.RangeChunkMiB();ValidRangeChunkMiB(n) { return int64(n)<<20 }
	}
	return rangeChunkSize
}
