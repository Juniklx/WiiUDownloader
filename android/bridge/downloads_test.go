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
