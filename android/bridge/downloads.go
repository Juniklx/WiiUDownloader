package bridge

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	wiiudownloader "github.com/Xpl0itU/WiiUDownloader"
)

type androidQueueItem struct {
	TitleID string `json:"titleId"`
	Name    string `json:"name"`
	Version int    `json:"version"`
	State   string `json:"state"`
	Error   string `json:"error,omitempty"`
}

type androidQueueSnapshot struct {
	Items            []androidQueueItem `json:"items"`
	Running          bool               `json:"running"`
	Paused           bool               `json:"paused"`
	Cancelled        bool               `json:"cancelled"`
	CurrentTitle     string             `json:"currentTitle"`
	CurrentFile      string             `json:"currentFile"`
	BytesDownloaded  int64              `json:"bytesDownloaded"`
	BytesTotal       int64              `json:"bytesTotal"`
	Decryption       float64            `json:"decryption"`
	BytesPerSecond   int64              `json:"bytesPerSecond"`
	Connections      int                `json:"connections"`
	Segmented        bool               `json:"segmented"`
	ChunkMiB         int                `json:"chunkMiB"`
	OccupiedSlots    int                `json:"occupiedSlots"`
	NetworkBPS       int64              `json:"networkBps"`
	WriteBPS         int64              `json:"writeBps"`
	ReadSeconds      float64            `json:"readSeconds"`
	WriteSeconds     float64            `json:"writeSeconds"`
	VerifySeconds    float64            `json:"verifySeconds"`
	JournalSeconds   float64            `json:"journalSeconds"`
	PeakBPS          int64              `json:"peakBps"`
}

type androidDownloadManager struct {
	mu       sync.Mutex
	items    []androidQueueItem
	running  bool
	progress *androidProgress
}

var downloads = &androidDownloadManager{
	items:    make([]androidQueueItem, 0),
	progress: newAndroidProgress(),
}

// AddToQueue adds catalog titles by hexadecimal Title ID. Duplicate IDs are ignored.
func (e *Engine) AddToQueue(titleIDsJSON string) error {
	var ids []string
	if err := json.Unmarshal([]byte(titleIDsJSON), &ids); err != nil {
		return fmt.Errorf("decode selected title IDs: %w", err)
	}
	if len(ids) == 0 {
		return fmt.Errorf("select at least one title")
	}

	entries := make([]androidQueueItem, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, rawID := range ids {
		id := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(rawID, "0x"), "0X"))
		parsed, err := strconv.ParseUint(id, 16, 64)
		if err != nil {
			return fmt.Errorf("invalid Title ID %q: %w", rawID, err)
		}
		entry := wiiudownloader.GetTitleEntryFromTid(parsed)
		if entry.TitleID == 0 {
			return fmt.Errorf("Title ID %016X is not in the catalog", parsed)
		}
		normalizedID := fmt.Sprintf("%016X", parsed)
		if _, ok := seen[normalizedID]; ok {
			continue
		}
		seen[normalizedID] = struct{}{}
		version := entry.Version
		// Catalog version 0 is the database's "latest" sentinel. Exact v0 is
		// represented by the core's VersionLatest constant being -1 vs >= 0.
		if version == 0 {
			version = wiiudownloader.VersionLatest
		}
		entries = append(entries, androidQueueItem{
			TitleID: normalizedID,
			Name:    entry.Name,
			Version: version,
			State:   "queued",
		})
	}

	downloads.mu.Lock()
	defer downloads.mu.Unlock()
	if downloads.running {
		return fmt.Errorf("cannot change the queue while downloads are running")
	}
	existing := make(map[string]struct{}, len(downloads.items))
	for _, item := range downloads.items {
		existing[item.TitleID] = struct{}{}
	}
	for _, item := range entries {
		if _, ok := existing[item.TitleID]; ok {
			continue
		}
		downloads.items = append(downloads.items, item)
		existing[item.TitleID] = struct{}{}
	}
	return nil
}

// QueueJSON returns the current queue and transfer progress as JSON.
func (e *Engine) QueueJSON() string {
	downloads.mu.Lock()
	items := append([]androidQueueItem(nil), downloads.items...)
	running := downloads.running
	progress := downloads.progress
	downloads.mu.Unlock()

	progress.control.Lock()
	paused, cancelled := progress.paused, progress.cancelled
	progress.control.Unlock()

	progress.mu.Lock()
	now := time.Now()
	active := running && !paused && !cancelled
	rate := progress.speed.sample(now, active)
	if rate > progress.peakBPS { progress.peakBPS = rate }
	snapshot := androidQueueSnapshot{
		Items:           items,
		Running:         running,
		Paused:          paused,
		Cancelled:       cancelled,
		CurrentTitle:    progress.title,
		CurrentFile:     progress.currentFile,
		BytesDownloaded: progress.totalDownloaded,
		BytesTotal:      progress.totalSize,
		Decryption:      progress.decryption,
		BytesPerSecond:  rate,
		ChunkMiB: progress.chunkMiB,
		OccupiedSlots: progress.occupiedSlots,
		NetworkBPS: progress.networkSpeed.sample(now,active),
		WriteBPS: progress.writeSpeed.sample(now,active),
		ReadSeconds: progress.readTime.Seconds(),
		WriteSeconds: progress.writeTime.Seconds(),
		VerifySeconds: progress.verifyTime.Seconds(),
		JournalSeconds: progress.journalTime.Seconds(),
		PeakBPS: progress.peakBPS,
		Connections:     progress.connections,
		Segmented:       progress.segmented,
	}
	for _, value := range progress.fileProgress {
		snapshot.BytesDownloaded += value
	}
	progress.mu.Unlock()

	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return "{\"items\":[]}"
	}
	return string(encoded)
}

// StartDownloads processes queued titles sequentially. Call it from a background
// goroutine; QueueJSON and the pause/cancel controls remain available meanwhile.
func (e *Engine) StartDownloads(outputDirectory string) error {
	return e.StartDownloadsWithConnections(outputDirectory, 4)
}

// StartDownloadsWithConnections chooses a bounded worker count for this run.
func (e *Engine) StartDownloadsWithConnections(outputDirectory string, connections int) error {
	return e.StartDownloadsWithOptions(outputDirectory, connections, false)
}

// StartDownloadsWithOptions enables bounded HTTP Range downloads when requested.
func (e *Engine) StartDownloadsWithOptions(outputDirectory string, connections int, segmented bool) error {
	return e.StartDownloadsWithTuning(outputDirectory, connections, segmented, 16)
}

func (e *Engine) StartDownloadsWithTuning(outputDirectory string, connections int, segmented bool, chunkMiB int) error {
	if !wiiudownloader.ValidDownloadConnections(connections) { return fmt.Errorf("connections must be 4, 8, 16, 32, 64 or 128") }
	if !wiiudownloader.ValidRangeChunkMiB(chunkMiB) { return fmt.Errorf("chunk size must be 4, 8, 16, 32 or 64 MiB") }
	root := strings.TrimSpace(outputDirectory)
	if root == "" {
		return fmt.Errorf("download directory is empty")
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return fmt.Errorf("create download directory: %w", err)
	}

	downloads.mu.Lock()
	if downloads.running {
		downloads.mu.Unlock()
		return fmt.Errorf("downloads are already running")
	}
	pending := make([]int, 0, len(downloads.items))
	for i, item := range downloads.items {
		if item.State == "queued" || item.State == "failed" || item.State == "cancelled" {
			pending = append(pending, i)
		}
	}
	if len(pending) == 0 {
		downloads.mu.Unlock()
		return fmt.Errorf("the download queue is empty")
	}
	downloads.running = true
	progress := downloads.progress
	progress.beginRun()
	progress.mu.Lock()
	progress.connections = connections
	progress.segmented = segmented
	progress.chunkMiB = chunkMiB
	progress.mu.Unlock()
	downloads.mu.Unlock()

	defer func() {
		downloads.mu.Lock()
		downloads.running = false
		downloads.mu.Unlock()
	}()

	client, err := newNintendoCDNHTTPClient()
	if err != nil {
		return fmt.Errorf("initialize secure Wii U CDN client: %w", err)
	}
	defer client.CloseIdleConnections()
	if transport, ok := client.Transport.(*http.Transport); ok {
		transport.MaxIdleConnsPerHost = connections
		transport.MaxIdleConns = connections
		transport.MaxConnsPerHost = connections
	}
	for _, index := range pending {
		if progress.Cancelled() {
			break
		}

		downloads.mu.Lock()
		item := downloads.items[index]
		downloads.items[index].State = "downloading"
		downloads.items[index].Error = ""
		downloads.mu.Unlock()

		id, err := strconv.ParseUint(item.TitleID, 16, 64)
		if err != nil {
			err = fmt.Errorf("invalid queued Title ID: %w", err)
		} else {
			suffix := fmt.Sprintf("%s [%s] [%s]", safePathPart(item.Name), wiiudownloader.GetFormattedKind(id), item.TitleID)
			if item.Version >= 0 {
				suffix += fmt.Sprintf(" [v%d]", item.Version)
			}
			target := filepath.Join(root, suffix)
			err = wiiudownloader.DownloadTitle(item.TitleID, target, item.Version, false, progress, false, client, "")
		}

		downloads.mu.Lock()
		switch {
		case progress.Cancelled():
			downloads.items[index].State = "cancelled"
		case err != nil:
			downloads.items[index].State = "failed"
			downloads.items[index].Error = err.Error()
		default:
			downloads.items[index].State = "done"
		}
		downloads.mu.Unlock()
	}
	return nil
}

// PauseDownloads pauses the active transfer at the next safe checkpoint.
func (e *Engine) PauseDownloads() {
	downloads.progress.setPaused(true)
}

// ResumeDownloads resumes a paused transfer.
func (e *Engine) ResumeDownloads() {
	downloads.progress.setPaused(false)
}

// CancelDownloads cancels the active transfer while preserving resumable partial files.
func (e *Engine) CancelDownloads() {
	downloads.progress.SetCancelled()
}

// ClearCompletedQueue removes completed and cancelled queue entries. Failed and queued
// entries remain available for another attempt.
func (e *Engine) ClearCompletedQueue() error {
	downloads.mu.Lock()
	defer downloads.mu.Unlock()
	if downloads.running {
		return fmt.Errorf("cannot clear the queue while downloads are running")
	}
	remaining := downloads.items[:0]
	for _, item := range downloads.items {
		if item.State != "done" {
			remaining = append(remaining, item)
		}
	}
	downloads.items = remaining
	return nil
}

func safePathPart(value string) string {
	value = strings.TrimSpace(value)
	replacer := strings.NewReplacer("/", "_", string([]byte{92}), "_", ":", "_", "*", "_", "?", "_", string([]byte{34}), "_", "<", "_", ">", "_", "|", "_")
	value = replacer.Replace(value)
	if value == "" || value == "." || value == ".." {
		return "WiiU title"
	}
	return value
}

type androidProgress struct {
	mu            sync.Mutex
	control       sync.Mutex
	cond          *sync.Cond
	title         string
	currentFile   string
	cancelled     bool
	paused        bool
	done          chan struct{}
	cancelOnce    sync.Once
	totalSize     int64
	totalDownloaded int64
	fileProgress  map[string]int64
	decryption    float64
	startTime     time.Time
	connections int
	segmented bool
	chunkMiB int
	occupiedSlots int
	peakBPS int64
	networkSpeed, writeSpeed transferSpeed
	readTime, writeTime, verifyTime, journalTime time.Duration
	speed transferSpeed
}

func newAndroidProgress() *androidProgress {
	p := &androidProgress{done: make(chan struct{}), fileProgress: make(map[string]int64), connections: 4, chunkMiB: 16}
	p.cond = sync.NewCond(&p.control)
	return p
}

func (p *androidProgress) beginRun() {
	p.control.Lock()
	p.cancelled = false
	p.paused = false
	p.done = make(chan struct{})
	p.cancelOnce = sync.Once{}
	p.cond.Broadcast()
	p.control.Unlock()
	p.ResetTotals()
}

func (p *androidProgress) SetGameTitle(title string) {
	p.mu.Lock()
	p.title = title
	p.mu.Unlock()
}

func (p *androidProgress) UpdateDownloadProgress(downloaded int64, filename string) {
	if downloaded <= 0 { return }
	p.mu.Lock()
	p.currentFile = filename
	p.speed.written += downloaded
	if _, ok := p.fileProgress[filename]; ok {
		p.fileProgress[filename] += downloaded
	}
	p.mu.Unlock()
}

func (p *androidProgress) UpdateDecryptionProgress(progress float64) {
	p.mu.Lock()
	p.decryption = progress
	p.mu.Unlock()
}

func (p *androidProgress) Cancelled() bool {
	p.control.Lock()
	defer p.control.Unlock()
	return p.cancelled
}

func (p *androidProgress) SetCancelled() {
	p.control.Lock()
	p.cancelled = true
	p.paused = false
	p.cond.Broadcast()
	p.cancelOnce.Do(func() { close(p.done) })
	p.control.Unlock()
}

func (p *androidProgress) Done() <-chan struct{} {
	p.control.Lock()
	defer p.control.Unlock()
	return p.done
}

func (p *androidProgress) WaitIfPaused() bool {
	p.control.Lock()
	defer p.control.Unlock()
	for p.paused && !p.cancelled { p.cond.Wait() }
	return !p.cancelled
}

func (p *androidProgress) setPaused(paused bool) {
	p.control.Lock()
	if !p.cancelled {
		if p.paused != paused {
			p.mu.Lock()
			now:=time.Now()
			p.speed.sample(now, false)
			p.networkSpeed.sample(now, false)
			p.writeSpeed.sample(now, false)
			p.mu.Unlock()
		}
		p.paused = paused
		if !paused { p.cond.Broadcast() }
	}
	p.control.Unlock()
}

func (p *androidProgress) SetDownloadSize(size int64) {
	p.mu.Lock()
	p.totalSize = size
	p.mu.Unlock()
}

func (p *androidProgress) ResetTotals() {
	p.mu.Lock()
	p.totalSize = 0
	p.totalDownloaded = 0
	p.fileProgress = make(map[string]int64)
	p.currentFile = ""
	p.decryption = 0
	p.startTime = time.Time{}
	now:=time.Now()
	p.speed = transferSpeed{at: now}
	p.networkSpeed = transferSpeed{at:now}
	p.writeSpeed = transferSpeed{at:now}
	p.peakBPS = 0
	p.occupiedSlots = 0
	p.readTime,p.writeTime,p.verifyTime,p.journalTime = 0,0,0,0
	p.mu.Unlock()
}

func (p *androidProgress) MarkFileAsDone(filename string) {
	p.mu.Lock()
	p.totalDownloaded += p.fileProgress[filename]
	delete(p.fileProgress, filename)
	p.mu.Unlock()
}

func (p *androidProgress) SetTotalDownloadedForFile(filename string, downloaded int64) {
	p.mu.Lock()
	p.fileProgress[filename] = downloaded
	p.currentFile = filename
	p.mu.Unlock()
}

func (p *androidProgress) SetStartTime(startTime time.Time) {
	p.mu.Lock()
	p.startTime = startTime
	p.mu.Unlock()
}


// Called under androidProgress.mu. Count only newly written payload bytes,
// not existing partial files or verified on-disk files. Shared sampling
// prevents UI and service polling from competing for speed measurements.
type transferSpeed struct {
	written int64
	last int64
	at time.Time
	rate int64
}

func (s *transferSpeed) sample(now time.Time, active bool) int64 {
	if !active || s.at.IsZero() || now.Before(s.at) {
		s.last, s.at, s.rate = s.written, now, 0
		return 0
	}
	if elapsed := now.Sub(s.at); elapsed >= time.Second {
		s.rate = int64(float64(s.written-s.last) / elapsed.Seconds())
		s.last, s.at = s.written, now
	}
	return s.rate
}

func (p *androidProgress) DownloadConcurrency() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.connections
}

func (p *androidProgress) SegmentedDownloads() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.segmented
}


func (p *androidProgress) RangeChunkMiB() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.chunkMiB
}

func (p *androidProgress) RecordDownloadIO(kind string, bytes int64, elapsed time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch kind {
	case "network": p.networkSpeed.written+=bytes; p.readTime+=elapsed
	case "write": p.writeSpeed.written+=bytes; p.writeTime+=elapsed
	case "verify": p.verifyTime+=elapsed
	case "journal": p.journalTime+=elapsed
	}
}

func (p *androidProgress) DownloadSlotDelta(delta int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.occupiedSlots+=delta
}
