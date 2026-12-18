package libs

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

type EmbeddedFiles struct {
	FS fs.FS `luau:"-"`
}

func HidePath(fsys fs.FS, hidden string) fs.FS {
	if fsys == nil {
		return nil
	}
	hidden = path.Clean(strings.TrimPrefix(hidden, "/"))
	if !fs.ValidPath(hidden) || hidden == "." {
		return fsys
	}
	return &hiddenPathFS{FS: fsys, hidden: hidden}
}

type hiddenPathFS struct {
	fs.FS
	hidden string
}

func (f *hiddenPathFS) Open(name string) (fs.File, error) {
	clean := path.Clean(name)
	if clean == f.hidden || strings.HasPrefix(clean, f.hidden+"/") {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return f.FS.Open(name)
}

func (f *hiddenPathFS) ReadDir(name string) ([]fs.DirEntry, error) {
	clean := path.Clean(name)
	if clean == f.hidden || strings.HasPrefix(clean, f.hidden+"/") {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrNotExist}
	}
	entries, err := fs.ReadDir(f.FS, name)
	if err != nil {
		return nil, err
	}
	if path.Clean(name) != "." {
		return entries, nil
	}
	filtered := make([]fs.DirEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.Name() != f.hidden {
			filtered = append(filtered, entry)
		}
	}
	return filtered, nil
}

var _ fs.ReadDirFS = (*hiddenPathFS)(nil)

func (e EmbeddedFiles) ReadFile(name string) ([]byte, error) {
	if e.FS == nil {
		return nil, fmt.Errorf("no embedded asset filesystem is available")
	}
	name = path.Clean(name)
	if !fs.ValidPath(name) {
		return nil, fmt.Errorf("invalid embedded asset path %q", name)
	}
	return fs.ReadFile(e.FS, name)
}

func (e EmbeddedFiles) ReadText(name string) (string, error) {
	data, err := e.ReadFile(name)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (e EmbeddedFiles) Exists(name string) (bool, error) {
	if e.FS == nil {
		return false, fmt.Errorf("no embedded asset filesystem is available")
	}
	name = path.Clean(name)
	if !fs.ValidPath(name) {
		return false, fmt.Errorf("invalid embedded asset path %q", name)
	}
	_, err := fs.Stat(e.FS, name)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, err
}

func (e EmbeddedFiles) ListDir(name string) ([]string, error) {
	if e.FS == nil {
		return nil, fmt.Errorf("no embedded asset filesystem is available")
	}
	if name == "" {
		name = "."
	}
	name = path.Clean(name)
	if !fs.ValidPath(name) && name != "." {
		return nil, fmt.Errorf("invalid embedded asset path %q", name)
	}
	entries, err := fs.ReadDir(e.FS, name)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
	}
	return names, nil
}
