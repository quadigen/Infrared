package modulefs

import (
	"bytes"
	"io/fs"
	"path/filepath"
	"strings"
)

var optimizeDirective = []byte("--!optimize 2\n")

type optimizedFS struct {
	fs.FS
}

// OptimizeLuauModules adds the level-2 Luau compiler directive to source
// modules read through fs.ReadFile. Other files are passed through unchanged.
// A directive already present in a source file appears later and therefore
// retains the ability to override this default.
func OptimizeLuauModules(fsys fs.FS) fs.FS {
	if fsys == nil {
		return nil
	}
	return optimizedFS{FS: fsys}
}

func (fsys optimizedFS) ReadFile(name string) ([]byte, error) {
	data, err := fs.ReadFile(fsys.FS, name)
	if err != nil {
		return nil, err
	}

	switch strings.ToLower(filepath.Ext(name)) {
	case ".lua", ".luau":
	default:
		return data, nil
	}

	if bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}) {
		result := make([]byte, 0, len(data)+len(optimizeDirective))
		result = append(result, data[:3]...)
		result = append(result, optimizeDirective...)
		result = append(result, data[3:]...)
		return result, nil
	}

	result := make([]byte, 0, len(data)+len(optimizeDirective))
	result = append(result, optimizeDirective...)
	result = append(result, data...)
	return result, nil
}
