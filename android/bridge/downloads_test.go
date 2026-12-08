package bridge

import (
	"encoding/json"
	"testing"
	"time"

	wiiudownloader "github.com/Xpl0itU/WiiUDownloader"
)

func TestAddToQueueMapsCatalogZeroToLatest(t *testing.T) {
	downloads.mu.Lock()
	downloads.items = nil
	downloads.running = false
	downloads.mu.Unlock()
	wiiudownloader.SetTitleDatabase([]wiiudownloader.TitleEntry{{
		Name:     "Bridge Test Game",
		TitleID:  0x0005000012345678,
		Category: wiiudownloader.TITLE_CATEGORY_GAME,
		Version:  0,
	}})

	engine := NewEngine()
	if err := engine.AddToQueue(`["0005000012345678"]`); err != nil {
		t.Fatalf("AddToQueue returned error: %v", err)
	}
	var snapshot androidQueueSnapshot
	if err := json.Unmarshal([]byte(engine.QueueJSON()), &snapshot); err != nil {
		t.Fatalf("decode queue snapshot: %v", err)
	}
	if len(snapshot.Items) != 1 {
		t.Fatalf("got %d queue items, want 1", len(snapshot.Items))
	}
	if snapshot.Items[0].Version != wiiudownloader.VersionLatest {
		t.Fatalf("queued version = %d, want VersionLatest (%d)", snapshot.Items[0].Version, wiiudownloader.VersionLatest)
	}
	if snapshot.Items[0].State != "queued" {
		t.Fatalf("queued state = %q, want queued", snapshot.Items[0].State)
	}
}

func TestAndroidProgressAccounting(t *testing.T) {
	progress := newAndroidProgress()
	progress.SetTotalDownloadedForFile("content.app", 10)
	progress.UpdateDownloadProgress(5, "content.app")
	progress.MarkFileAsDone("content.app")

	progress.mu.Lock()
	defer progress.mu.Unlock()
	if progress.totalDownloaded != 15 {
		t.Fatalf("total downloaded = %d, want 15", progress.totalDownloaded)
	}
	if _, ok := progress.fileProgress["content.app"]; ok {
		t.Fatal("completed file should be removed from active progress")
	}
}

func TestAndroidProgressPauseCanBeCancelled(t *testing.T) {
	progress := newAndroidProgress()
	progress.setPaused(true)

	result := make(chan bool, 1)
	go func() { result <- progress.WaitIfPaused() }()

	select {
	case <-result:
		t.Fatal("WaitIfPaused returned while the transfer was paused")
	case <-time.After(20 * time.Millisecond):
	}

	progress.SetCancelled()
	select {
	case resumed := <-result:
		if resumed {
			t.Fatal("WaitIfPaused should return false after cancellation")
		}
	case <-time.After(time.Second):
		t.Fatal("WaitIfPaused did not unblock after cancellation")
	}

	select {
	case <-progress.Done():
	default:
		t.Fatal("Done channel was not closed after cancellation")
	}
}


func TestTransferSpeedIgnoresExistingFilesAndPause(t *testing.T) {
	p := newAndroidProgress()
	now := time.Unix(100,0)
	p.speed.at = now
	p.SetTotalDownloadedForFile("file.app", 100_000_000)
	if rate := p.speed.sample(now.Add(time.Second),true); rate != 0 { t.Fatalf("existing bytes counted: %d",rate) }
	p.UpdateDownloadProgress(25_000_000,"file.app")
	p.UpdateDownloadProgress(5_000_000,"other.app")
	if rate := p.speed.sample(now.Add(2*time.Second),true); rate != 30_000_000 { t.Fatalf("rate=%d",rate) }
	if rate := p.speed.sample(now.Add(2500*time.Millisecond),true); rate != 30_000_000 { t.Fatalf("second consumer rate=%d",rate) }
	if rate := p.speed.sample(now.Add(3*time.Second),true); rate != 0 { t.Fatalf("stalled rate=%d",rate) }
	p.UpdateDownloadProgress(100,"file.app")
	if rate := p.speed.sample(now.Add(4*time.Second),false); rate != 0 { t.Fatalf("paused rate=%d",rate) }
	if rate := p.speed.sample(now.Add(5*time.Second),true); rate != 0 { t.Fatalf("resume spike=%d",rate) }
}

func TestAndroidConnectionPolicy(t *testing.T) {
	p := newAndroidProgress()
	if p.DownloadConcurrency() != 4 { t.Fatal("default must be 4") }
	for n := 4; n <= 32; n += 4 {
		p.connections = n
		if p.DownloadConcurrency() != n { t.Fatalf("expected %d", n) }
		if err := NewEngine().StartDownloadsWithConnections("", n); err == nil || err.Error() != "download directory is empty" {
			t.Fatalf("valid connection count %d rejected: %v", n, err)
		}
	}
	for _, n := range []int{-4, 0, 1, 5, 31, 33, 36, 1000} {
		if err := NewEngine().StartDownloadsWithConnections("", n); err == nil || err.Error() != "connections must be a multiple of 4 between 4 and 32" {
			t.Fatalf("invalid connection count %d: %v", n, err)
		}
	}
}
