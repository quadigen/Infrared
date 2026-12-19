package nativebuild

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

type transpiledFS struct {
	fs.FS
	artifacts map[string]Artifact
}

func RewriteFileSystem(source fs.FS, artifacts map[string]Artifact) fs.FS {
	if source == nil {
		return nil
	}
	return transpiledFS{FS: source, artifacts: artifacts}
}

func (source transpiledFS) ReadFile(name string) ([]byte, error) {
	data, err := fs.ReadFile(source.FS, name)
	if err != nil {
		return nil, err
	}
	ext := strings.ToLower(filepath.Ext(name))
	if ext != ".lua" && ext != ".luau" {
		return data, nil
	}
	rewritten, err := RewriteImports(string(data), source.artifacts)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return []byte(rewritten), nil
}
