package runtimeinfo

import (
	"fmt"
	"os"

	"github.com/Leoj030/go-luau/vm"
	"runtime"
	"strconv"
	"strings"
)

const LuauVersionDisplay = "0.748"
const LuauVersionMajor = 0
const LuauVersionMinor = 748

func Install(runtime *vm.VM, version string) error {
	if runtime == nil {
		return fmt.Errorf("runtimeinfo: nil VM")
	}
	runtimeSpec, luauSpec := Globals(version)
	if err := runtime.Set("_RUNTIME", runtimeSpec); err != nil {
		return fmt.Errorf("runtimeinfo: set _RUNTIME: %w", err)
	}
	if err := runtime.Set("_LUAU", luauSpec); err != nil {
		return fmt.Errorf("runtimeinfo: set _LUAU: %w", err)
	}
	if err := runtime.Do(`
local function freezeDeep(value)
	if type(value) ~= "table" then
		return
	end
	for _, child in pairs(value) do
		freezeDeep(child)
	end
	table.freeze(value)
end

freezeDeep(_RUNTIME)
freezeDeep(_LUAU)
`); err != nil {
		return fmt.Errorf("runtimeinfo: freeze runtime metadata: %w", err)
	}
	return nil
}

// Globals returns values matching the Eryx _RUNTIME and _LUAU data model.
// RuntimeVersion may be an informational value such as "dev" or a SemVer.
func Globals(runtimeVersion string) (map[string]any, map[string]any) {
	if runtimeVersion == "" {
		runtimeVersion = "dev"
	}

	version := map[string]any{"display": runtimeVersion}
	if semantic, ok := parseSemanticVersion(runtimeVersion); ok {
		version["semantic"] = semantic
	}

	if commit := strings.TrimSpace(os.Getenv("INFRARED_COMMIT")); commit != "" {
		git := map[string]any{"commit": commit}
		if branch := strings.TrimSpace(os.Getenv("INFRARED_BRANCH")); branch != "" {
			git["branch"] = branch
		}
		if repository := strings.TrimSpace(os.Getenv("INFRARED_REPOSITORY")); repository != "" {
			git["url"] = repository
		}
		version["git"] = git
	}

	runtimeSpec := map[string]any{
		"name":    "infrared",
		"version": version,
		"extra": map[string]any{
			"os":           runtime.GOOS,
			"architecture": runtime.GOARCH,
			"goVersion":    runtime.Version(),
			"cmake":        true,
			"nativeFFI":    true,
		},
	}

	luauSpec := map[string]any{
		"version": map[string]any{
			"display": LuauVersionDisplay,
			"major":   LuauVersionMajor,
			"minor":   LuauVersionMinor,
		},
		"url": "https://github.com/luau-lang/luau",
	}
	return runtimeSpec, luauSpec
}

func parseSemanticVersion(value string) (map[string]any, bool) {
	value = strings.TrimPrefix(value, "v")
	build := ""
	hasBuild := false
	if index := strings.IndexByte(value, '+'); index >= 0 {
		hasBuild = true
		build = value[index+1:]
		value = value[:index]
	}
	prerelease := ""
	hasPrerelease := false
	if index := strings.IndexByte(value, '-'); index >= 0 {
		hasPrerelease = true
		prerelease = value[index+1:]
		value = value[:index]
	}
	if hasPrerelease && !validIdentifiers(prerelease, true) {
		return nil, false
	}
	if hasBuild && !validIdentifiers(build, false) {
		return nil, false
	}
	parts := strings.Split(value, ".")
	if len(parts) != 3 {
		return nil, false
	}
	numbers := make([]int, 3)
	for index, part := range parts {
		if part == "" || (len(part) > 1 && part[0] == '0') {
			return nil, false
		}
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 {
			return nil, false
		}
		numbers[index] = number
	}
	semantic := map[string]any{
		"major": numbers[0],
		"minor": numbers[1],
		"patch": numbers[2],
	}
	if prerelease != "" {
		semantic["prerelease"] = prerelease
	}
	if build != "" {
		semantic["build"] = build
	}
	return semantic, true
}

func validIdentifiers(value string, prerelease bool) bool {
	for _, identifier := range strings.Split(value, ".") {
		if identifier == "" {
			return false
		}
		numeric := true
		for _, character := range identifier {
			if !(character >= '0' && character <= '9') {
				numeric = false
			}
			if !((character >= '0' && character <= '9') ||
				(character >= 'a' && character <= 'z') ||
				(character >= 'A' && character <= 'Z') || character == '-') {
				return false
			}
		}
		if prerelease && numeric && len(identifier) > 1 && identifier[0] == '0' {
			return false
		}
	}
	return true
}
