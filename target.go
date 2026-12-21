package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
)

type buildTarget struct {
	OS   string
	Arch string
}

func hostBuildTarget() buildTarget {
	return buildTarget{OS: runtime.GOOS, Arch: runtime.GOARCH}
}

func parseBuildTarget(value string) (buildTarget, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" || value == "host" || value == "native" {
		return hostBuildTarget(), nil
	}

	separator := "/"
	if !strings.Contains(value, separator) {
		separator = "-"
	}
	parts := strings.SplitN(value, separator, 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return buildTarget{}, fmt.Errorf("invalid target %q; expected <os>/<arch>, for example linux/arm64", value)
	}

	target := buildTarget{OS: parts[0], Arch: parts[1]}
	if target.OS == "macos" || target.OS == "mac" {
		target.OS = "darwin"
	}
	if target.OS == "win" {
		target.OS = "windows"
	}

	supported := map[string]map[string]bool{
		"linux":   {"amd64": true, "arm64": true},
		"windows": {"amd64": true, "arm64": true},
		"darwin":  {"amd64": true, "arm64": true},
		"freebsd": {"amd64": true, "arm64": true},
		"android": {"arm64": true},
	}
	if architectures, ok := supported[target.OS]; !ok || !architectures[target.Arch] {
		return buildTarget{}, fmt.Errorf(
			"unsupported target %q; supported targets are linux/amd64, linux/arm64, windows/amd64, windows/arm64, darwin/amd64, darwin/arm64, freebsd/amd64, freebsd/arm64, and android/arm64",
			value,
		)
	}
	return target, nil
}

func (target buildTarget) String() string {
	return target.OS + "/" + target.Arch
}

func (target buildTarget) IsHost() bool {
	return target.OS == runtime.GOOS && target.Arch == runtime.GOARCH
}

func (target buildTarget) ExecutableName(name string) string {
	if target.OS == "windows" && !strings.EqualFold(filepath.Ext(name), ".exe") {
		return name + ".exe"
	}
	return name
}
