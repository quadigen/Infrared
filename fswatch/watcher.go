package fswatch

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

type Event struct {
	Path      string `luau:"path"`
	Operation string `luau:"operation"`
	Create    bool   `luau:"create"`
	Write     bool   `luau:"write"`
	Remove    bool   `luau:"remove"`
	Rename    bool   `luau:"rename"`
	Chmod     bool   `luau:"chmod"`
}

type Watcher struct {
	mu        sync.Mutex
	watcher   *fsnotify.Watcher
	recursive bool
	watched   map[string]struct{}
	done      chan struct{}
	closeOnce sync.Once
	closed    bool
	closeErr  error
}

func Watch(path string) (*Watcher, error) {
	return newWatcher(path, false)
}

func WatchRecursive(path string) (*Watcher, error) {
	return newWatcher(path, true)
}

func newWatcher(path string, recursive bool) (*Watcher, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("fs: watch path cannot be empty")
	}

	nativeWatcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}

	watcher := &Watcher{
		watcher:   nativeWatcher,
		recursive: recursive,
		watched:   make(map[string]struct{}),
		done:      make(chan struct{}),
	}
	if err := watcher.Add(path); err != nil {
		_ = watcher.Close()
		return nil, err
	}
	return watcher, nil
}

// Add starts watching a file or directory. In recursive mode, subdirectories
// are added as well.
func (watcher *Watcher) Add(path string) error {
	if watcher == nil {
		return errors.New("fs: watcher is nil")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	absolute = filepath.Clean(absolute)

	watcher.mu.Lock()
	defer watcher.mu.Unlock()
	if watcher.closed {
		return errors.New("fs: watcher is closed")
	}

	info, err := os.Stat(absolute)
	if err != nil {
		return err
	}
	if !info.IsDir() || !watcher.recursive {
		return watcher.addLocked(absolute)
	}

	return filepath.WalkDir(absolute, func(current string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if entry.IsDir() {
			return watcher.addLocked(current)
		}
		return nil
	})
}

func (watcher *Watcher) addLocked(path string) error {
	path = filepath.Clean(path)
	if _, exists := watcher.watched[path]; exists {
		return nil
	}
	if err := watcher.watcher.Add(path); err != nil {
		return err
	}
	watcher.watched[path] = struct{}{}
	return nil
}

// Remove stops watching the path. In recursive mode, watches below the path
// are removed as well.
func (watcher *Watcher) Remove(path string) error {
	if watcher == nil {
		return errors.New("fs: watcher is nil")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	absolute = filepath.Clean(absolute)

	watcher.mu.Lock()
	defer watcher.mu.Unlock()
	if watcher.closed {
		return errors.New("fs: watcher is closed")
	}

	var firstErr error
	for current := range watcher.watched {
		relative, relErr := filepath.Rel(absolute, current)
		if relErr != nil {
			continue
		}
		within := relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)))
		if !within {
			continue
		}
		if removeErr := watcher.watcher.Remove(current); removeErr != nil && firstErr == nil {
			firstErr = removeErr
		}
		delete(watcher.watched, current)
	}
	return firstErr
}

// Poll returns the next pending filesystem event, or nil when no event is ready.
func (watcher *Watcher) Poll() (*Event, error) {
	if watcher == nil {
		return nil, errors.New("fs: watcher is nil")
	}
	select {
	case <-watcher.done:
		return nil, nil
	case event, ok := <-watcher.watcher.Events:
		if !ok {
			return nil, nil
		}
		return watcher.convertEvent(event)
	case err, ok := <-watcher.watcher.Errors:
		if !ok || err == nil {
			return nil, nil
		}
		return nil, errors.New("fs: watch error: " + err.Error())
	default:
		return nil, nil
	}
}

// Wait waits up to timeoutMilliseconds for an event. A timeout of zero is a
// non-blocking poll; negative timeouts are rejected.
func (watcher *Watcher) Wait(timeoutMilliseconds int) (*Event, error) {
	if watcher == nil {
		return nil, errors.New("fs: watcher is nil")
	}
	if timeoutMilliseconds < 0 {
		return nil, errors.New("fs: timeout cannot be negative")
	}
	if timeoutMilliseconds == 0 {
		return watcher.Poll()
	}
	maxTimeoutMilliseconds := int64((time.Duration(1<<63 - 1)) / time.Millisecond)
	if int64(timeoutMilliseconds) > maxTimeoutMilliseconds {
		return nil, errors.New("fs: timeout is too large")
	}

	timer := time.NewTimer(time.Duration(timeoutMilliseconds) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-watcher.done:
		return nil, nil
	case event, ok := <-watcher.watcher.Events:
		if !ok {
			return nil, nil
		}
		return watcher.convertEvent(event)
	case err, ok := <-watcher.watcher.Errors:
		if !ok || err == nil {
			return nil, nil
		}
		return nil, errors.New("fs: watch error: " + err.Error())
	case <-timer.C:
		return nil, nil
	}
}

func (watcher *Watcher) convertEvent(event fsnotify.Event) (*Event, error) {
	if watcher.recursive && event.Has(fsnotify.Create) {
		if info, err := os.Stat(event.Name); err == nil && info.IsDir() {
			if addErr := watcher.Add(event.Name); addErr != nil {
				return nil, errors.New("fs: add newly created directory to recursive watch: " + addErr.Error())
			}
		}
	}

	return &Event{
		Path:      event.Name,
		Operation: event.Op.String(),
		Create:    event.Has(fsnotify.Create),
		Write:     event.Has(fsnotify.Write),
		Remove:    event.Has(fsnotify.Remove),
		Rename:    event.Has(fsnotify.Rename),
		Chmod:     event.Has(fsnotify.Chmod),
	}, nil
}

func (watcher *Watcher) Close() error {
	if watcher == nil {
		return nil
	}
	watcher.closeOnce.Do(func() {
		watcher.mu.Lock()
		watcher.closed = true
		close(watcher.done)
		watcher.closeErr = watcher.watcher.Close()
		watcher.mu.Unlock()
	})
	return watcher.closeErr
}

func (watcher *Watcher) IsClosed() bool {
	if watcher == nil {
		return true
	}
	watcher.mu.Lock()
	defer watcher.mu.Unlock()
	return watcher.closed
}
