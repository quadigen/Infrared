package fswatch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFileWatcherDetectsFileWrite(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "watched.txt")
	if err := os.WriteFile(path, []byte("start"), 0o600); err != nil {
		t.Fatal(err)
	}

	watcher, err := Watch(path)
	if err != nil {
		t.Fatalf("watch file: %v", err)
	}
	defer watcher.Close()

	if err := os.WriteFile(path, []byte("updated"), 0o600); err != nil {
		t.Fatal(err)
	}

	event, err := watcher.Wait(1500)
	if err != nil {
		t.Fatalf("wait for write: %v", err)
	}
	if event == nil {
		t.Fatal("expected a file event")
	}
	if event.Path != path && filepath.Clean(event.Path) != filepath.Clean(path) {
		t.Fatalf("event path = %q, want %q", event.Path, path)
	}
	if !event.Write && !event.Chmod {
		t.Fatalf("expected write or chmod event, got %#v", event)
	}
}

func TestRecursiveFileWatcherAddsNewDirectories(t *testing.T) {
	root := t.TempDir()
	watcher, err := WatchRecursive(root)
	if err != nil {
		t.Fatalf("watch recursively: %v", err)
	}
	defer watcher.Close()

	nested := filepath.Join(root, "nested")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}

	var directoryEvent *Event
	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		directoryEvent, err = watcher.Wait(100)
		if err != nil {
			t.Fatalf("wait for directory create: %v", err)
		}
		if directoryEvent != nil && directoryEvent.Create {
			break
		}
	}
	if directoryEvent == nil || !directoryEvent.Create {
		t.Fatalf("expected create event for new directory, got %#v", directoryEvent)
	}

	path := filepath.Join(nested, "file.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}

	var fileEvent *Event
	deadline = time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		fileEvent, err = watcher.Wait(100)
		if err != nil {
			t.Fatalf("wait for nested file: %v", err)
		}
		if fileEvent != nil && filepath.Clean(fileEvent.Path) == filepath.Clean(path) {
			break
		}
	}
	if fileEvent == nil || filepath.Clean(fileEvent.Path) != filepath.Clean(path) {
		t.Fatalf("recursive watcher missed nested file event: %#v", fileEvent)
	}
}

func TestFileWatcherTimeoutAndClose(t *testing.T) {
	watcher, err := Watch(t.TempDir())
	if err != nil {
		t.Fatalf("watch directory: %v", err)
	}

	started := time.Now()
	event, err := watcher.Wait(40)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if event != nil {
		t.Fatalf("unexpected event: %#v", event)
	}
	if time.Since(started) < 30*time.Millisecond {
		t.Fatal("wait returned before the requested timeout")
	}

	if err := watcher.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if !watcher.IsClosed() {
		t.Fatal("watcher should be closed")
	}
	if event, err := watcher.Poll(); err != nil || event != nil {
		t.Fatalf("poll after close = (%#v, %v), want (nil, nil)", event, err)
	}
	if err := watcher.Add(t.TempDir()); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatalf("add to closed watcher error = %v", err)
	}
}

func TestFileWatcherRejectsNegativeTimeoutAndMissingPath(t *testing.T) {
	if _, err := Watch(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("expected missing path to fail")
	}

	watcher, err := Watch(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer watcher.Close()

	if _, err := watcher.Wait(-1); err == nil {
		t.Fatal("expected negative timeout to fail")
	}
	if err := watcher.Remove(filepath.Join(t.TempDir(), "outside")); err != nil {
		t.Fatalf("removing an unwatched path should be harmless, got %v", err)
	}
}

func TestFileWatcherCloseUnblocksWait(t *testing.T) {
	watcher, err := Watch(t.TempDir())
	if err != nil {
		t.Fatalf("watch directory: %v", err)
	}

	result := make(chan error, 1)
	go func() {
		event, waitErr := watcher.Wait(30_000)
		if event != nil && waitErr == nil {
			waitErr = os.ErrInvalid
		}
		result <- waitErr
	}()

	time.Sleep(20 * time.Millisecond)
	if err := watcher.Close(); err != nil {
		t.Fatalf("close watcher: %v", err)
	}

	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("wait after close: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("closing watcher did not unblock Wait")
	}
}
