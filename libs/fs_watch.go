package libs

import "infrared/fswatch"

type FileWatchEvent = fswatch.Event
type FileWatcher = fswatch.Watcher

func (FileSystem) Watch(path string) (*FileWatcher, error) {
	return fswatch.Watch(path)
}

func (FileSystem) WatchRecursive(path string) (*FileWatcher, error) {
	return fswatch.WatchRecursive(path)
}
