package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

const ManifestName = "infrared.toml"
const EmberManifestName = "ember.toml"

type Config struct {
	Project ProjectConfig `toml:"project"`
	Build   BuildConfig   `toml:"build"`
	Native  NativeConfig  `toml:"native"`
}

type ProjectConfig struct {
	Name  string `toml:"name"`
	Entry string `toml:"entry"`
}

type BuildConfig struct {
	BuildType string   `toml:"build_type"`
	CMake     string   `toml:"cmake"`
	Git       string   `toml:"git"`
	CMakeArgs []string `toml:"cmake_args"`
}

type NativeConfig struct {
	Dependencies map[string]NativeDependency `toml:"dependencies"`
}

type NativeDependency struct {
	Source        string   `toml:"source"`
	Ref           string   `toml:"ref"`
	Library       string   `toml:"library"`
	Binary        string   `toml:"binary"`
	BuildTarget   string   `toml:"build_target"`
	HeaderOnly    bool     `toml:"header_only"`
	Language      string   `toml:"language"`
	Headers       []string `toml:"headers"`
	IncludeDirs   []string `toml:"include_dirs"`
	Defines       []string `toml:"defines"`
	LinkLibraries []string `toml:"link_libraries"`
	CMakeArgs     []string `toml:"cmake_args"`
}

func (config *Config) Normalize() {
	if config.Project.Entry == "" {
		config.Project.Entry = "src/main.luau"
	}
	if config.Build.BuildType == "" {
		config.Build.BuildType = "Release"
	}
	if config.Build.CMake == "" {
		config.Build.CMake = "cmake"
	}
	if config.Build.Git == "" {
		config.Build.Git = "git"
	}
	if config.Native.Dependencies == nil {
		config.Native.Dependencies = make(map[string]NativeDependency)
	}
}

func Load(root string) (*Config, error) {
	path := filepath.Join(root, ManifestName)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var config Config
	if err := toml.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	config.Normalize()
	return &config, nil
}

func LoadOrDefault(root string) (*Config, error) {
	if _, err := os.Stat(filepath.Join(root, ManifestName)); err == nil {
		return Load(root)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	config := &Config{Project: ProjectConfig{Entry: "main.luau"}}
	config.Normalize()
	return config, nil
}

func FindRoot(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(absolute)
	if err == nil && !info.IsDir() {
		absolute = filepath.Dir(absolute)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	for current := absolute; ; current = filepath.Dir(current) {
		info, statErr := os.Stat(filepath.Join(current, ManifestName))
		if statErr == nil && !info.IsDir() {
			return current, nil
		}
		if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
			return "", statErr
		}
		parent := filepath.Dir(current)
		if parent == current {
			return absolute, nil
		}
	}
}

func Init(root, name string) error {
	if strings.TrimSpace(root) == "" {
		return errors.New("project: directory is required")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absolute, 0o755); err != nil {
		return fmt.Errorf("create project directory: %w", err)
	}
	if name == "" {
		name = filepath.Base(absolute)
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "my-infrared-app"
	}

	manifest := strings.Join([]string{
		"# Infrared project configuration.",
		"[project]",
		"name = " + strconvQuote(name),
		"entry = \"src/main.luau\"",
		"",
		"[build]",
		"build_type = \"Release\"",
		"cmake = \"cmake\"",
		"git = \"git\"",
		"",
		"# Native C/C++ dependencies are built from their CMakeLists.txt when imported.",
		"# Header-only libraries can be compiled from an implementation macro:",
		"# [native.dependencies.stb] headers = [\"stb_image.h\"] header_only = true defines = [\"STB_IMAGE_IMPLEMENTATION\"]",
		"# Use link_libraries = [\"raylib\"] to link another imported native dependency by alias.",
		"# Example:",
		"# [native.dependencies.sdl3]",
		"# source = \"https://github.com/libsdl-org/SDL\"",
		"# ref = \"release-3.2.0\"",
		"# library = \"SDL3\"",
		"# build_target = \"SDL3-shared\"",
		"# headers = [\"SDL3/SDL.h\"]",
		"# include_dirs = [\"include\"]",
		"# cmake_args = [\"-DSDL_SHARED=ON\", \"-DSDL_STATIC=OFF\", \"-DSDL_TESTS=OFF\"]",
		"# In Luau: local sdl3 = import(\"https://github.com/libsdl-org/SDL\", cmake_arguments)",
	}, "\n") + "\n"

	manifestPath := filepath.Join(absolute, ManifestName)
	if _, err := os.Stat(manifestPath); err == nil {
		return fmt.Errorf("%s already exists", manifestPath)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.WriteFile(manifestPath, []byte(manifest), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", ManifestName, err)
	}

	emberManifest := strings.Join([]string{
		"# Ember project manifest. Manage dependencies with embr.",
		"[target]",
		"language = \"luau\"",
		"environment = \"portable\"",
		"main = \"src/main.luau\"",
		"",
		"[dependencies]",
		"",
	}, "\n")
	emberPath := filepath.Join(absolute, EmberManifestName)
	if _, err := os.Stat(emberPath); errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(emberPath, []byte(emberManifest), 0o644); err != nil {
			return fmt.Errorf("write %s: %w", EmberManifestName, err)
		}
	} else if err != nil {
		return err
	}

	packageDir := filepath.Join(absolute, "src")
	if err := os.MkdirAll(packageDir, 0o755); err != nil {
		return err
	}
	entryPath := filepath.Join(packageDir, "main.luau")
	if _, err := os.Stat(entryPath); errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(entryPath, []byte("print(\"Hello from Infrared!\")\n"), 0o644); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}

	gitignorePath := filepath.Join(absolute, ".gitignore")
	gitignoreData, readErr := os.ReadFile(gitignorePath)
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return readErr
	}
	gitignore := string(gitignoreData)
	for _, entry := range []string{"packages/", ".ember-patch/", ".infrared/"} {
		if !containsIgnoreEntry(gitignore, entry) {
			gitignore = strings.TrimRight(gitignore, "\n")
			if gitignore != "" {
				gitignore += "\n"
			}
			gitignore += entry + "\n"
		}
	}
	if err := os.WriteFile(gitignorePath, []byte(gitignore), 0o644); err != nil {
		return fmt.Errorf("write .gitignore: %w", err)
	}
	return nil
}

func containsIgnoreEntry(contents, entry string) bool {
	bare := strings.TrimSuffix(entry, "/")
	for _, line := range strings.Split(contents, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(line, "/"))
		if line == bare || line == entry {
			return true
		}
	}
	return false
}

func strconvQuote(value string) string {
	return fmt.Sprintf("%q", value)
}
