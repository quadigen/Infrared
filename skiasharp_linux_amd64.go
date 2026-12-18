//go:build linux && amd64

package main

import (
	"debug/elf"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
)

const goSkiaModulePath = "github.com/hoonfeng/goskia"

func findSkiaSharpLibrary(executablePath string) (string, error) {
	host, err := elf.Open(executablePath)
	if err != nil {
		return "", fmt.Errorf("inspect Infrared executable dependencies: %w", err)
	}
	needed, err := host.DynString(elf.DT_NEEDED)
	_ = host.Close()
	if err != nil {
		return "", fmt.Errorf("read Infrared executable dependencies: %w", err)
	}

	var soname string
	for _, name := range needed {
		if strings.HasPrefix(name, "libSkiaSharp.so") {
			soname = name
			break
		}
	}
	if soname == "" {
		return "", fmt.Errorf("Infrared executable does not declare a libSkiaSharp dependency")
	}

	var candidates []string
	seen := make(map[string]bool)
	addCandidate := func(path string) {
		if path == "" || seen[path] {
			return
		}
		seen[path] = true
		candidates = append(candidates, path)
	}
	addDirectory := func(directory string) {
		if directory == "" {
			return
		}
		addCandidate(filepath.Join(directory, soname))
		addCandidate(filepath.Join(directory, "libSkiaSharp.so"))
	}

	if configured := strings.TrimSpace(os.Getenv("INFRARED_SKIASHARP_LIB")); configured != "" {
		info, statErr := os.Stat(configured)
		if statErr == nil && info.IsDir() {
			addDirectory(configured)
		} else {
			addCandidate(configured)
		}
	}
	addDirectory(filepath.Dir(executablePath))
	for _, directory := range filepath.SplitList(os.Getenv("LD_LIBRARY_PATH")) {
		addDirectory(directory)
	}

	moduleCacheRoots := make([]string, 0, 4)
	if configured := strings.TrimSpace(os.Getenv("GOMODCACHE")); configured != "" {
		moduleCacheRoots = append(moduleCacheRoots, configured)
	}
	if configured := strings.TrimSpace(os.Getenv("GOPATH")); configured != "" {
		for _, root := range filepath.SplitList(configured) {
			moduleCacheRoots = append(moduleCacheRoots, filepath.Join(root, "pkg", "mod"))
		}
	}
	if home, homeErr := os.UserHomeDir(); homeErr == nil {
		moduleCacheRoots = append(moduleCacheRoots, filepath.Join(home, "go", "pkg", "mod"))
	}

	var moduleVersion string
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dependency := range info.Deps {
			if dependency.Path == goSkiaModulePath {
				moduleVersion = dependency.Version
				if dependency.Replace != nil && dependency.Replace.Version != "" {
					moduleVersion = dependency.Replace.Version
				}
				break
			}
		}
	}

	if moduleVersion != "" {
		escapedPath := escapeGoModulePath(goSkiaModulePath)
		escapedVersion := escapeGoModulePath(moduleVersion)
		for _, root := range moduleCacheRoots {
			moduleDirectory := filepath.Join(root, escapedPath+"@"+escapedVersion, "skia", "lib", "linux_amd64")
			addDirectory(moduleDirectory)
		}
	}
	for _, root := range moduleCacheRoots {
		pattern := filepath.Join(root, escapeGoModulePath(goSkiaModulePath)+"@*", "skia", "lib", "linux_amd64", "libSkiaSharp.so")
		matches, _ := filepath.Glob(pattern)
		for i := len(matches) - 1; i >= 0; i-- {
			addCandidate(matches[i])
		}
	}

	for _, candidate := range candidates {
		if info, statErr := os.Stat(candidate); statErr != nil || !info.Mode().IsRegular() {
			continue
		}
		library, openErr := elf.Open(candidate)
		if openErr != nil {
			continue
		}
		names, sonameErr := library.DynString(elf.DT_SONAME)
		_ = library.Close()
		if sonameErr == nil && len(names) > 0 && names[0] == soname {
			return candidate, nil
		}
	}

	return "", fmt.Errorf(
		"could not locate %s; set INFRARED_SKIASHARP_LIB to its path (searched the executable directory, LD_LIBRARY_PATH and the Go module cache)",
		soname,
	)
}

func escapeGoModulePath(value string) string {
	var result strings.Builder
	for _, character := range value {
		if character >= 'A' && character <= 'Z' {
			result.WriteByte('!')
			result.WriteRune(character + ('a' - 'A'))
		} else {
			result.WriteRune(character)
		}
	}
	return result.String()
}
