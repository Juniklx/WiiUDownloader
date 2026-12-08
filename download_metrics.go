package wiiudownloader

import (
	"io"
	"time"
)

// Optional reporter; desktop code keeps its original behavior and avoids timing overhead.
type downloadIOReporter interface {
	RecordDownloadIO(kind string, bytes int64, elapsed time.Duration)
}
type downloadSlotReporter interface {
	DownloadSlotDelta(delta int)
}
func trackDownloadSlot(p ProgressReporter) func() {
	if r,ok:=p.(downloadSlotReporter);ok {
		r.DownloadSlotDelta(1)
		return func(){r.DownloadSlotDelta(-1)}
	}
	return func(){}
}
type downloadMeasuredReader struct {
	io.Reader
	reporter downloadIOReporter
}
func(r downloadMeasuredReader) Read(b []byte)(int,error) {
	start:=time.Now()
	n,err:=r.Reader.Read(b)
	r.reporter.RecordDownloadIO("network",int64(n),time.Since(start))
	return n,err
}
type downloadMeasuredWriter struct {
	io.Writer
	reporter downloadIOReporter
}
func(w downloadMeasuredWriter) Write(b []byte)(int,error) {
	start:=time.Now()
	n,err:=w.Writer.Write(b)
	w.reporter.RecordDownloadIO("write",int64(n),time.Since(start))
	return n,err
}
func measuredReader(r io.Reader,p ProgressReporter)io.Reader {
	if reporter,ok:=p.(downloadIOReporter);ok {return downloadMeasuredReader{r,reporter}}
	return r
}
func measuredWriter(w io.Writer,p ProgressReporter)io.Writer {
	if reporter,ok:=p.(downloadIOReporter);ok {return downloadMeasuredWriter{w,reporter}}
	return w
}
func timedDownloadOperation(p ProgressReporter,kind string,f func()error)error {
	if reporter,ok:=p.(downloadIOReporter);ok {
		start:=time.Now()
		defer func(){reporter.RecordDownloadIO(kind,0,time.Since(start))}()
	}
	return f()
}
func timedValidation(p ProgressReporter,f func()error)error {
	return timedDownloadOperation(p,"verify",f)
}
