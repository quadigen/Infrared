package nativebuild

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"infrared/project"
)

type Artifact struct {
	Alias            string
	Source           string
	SourceDir        string
	LibraryPath      string
	LinkPath         string
	RuntimeLibraries []string
	Headers          []string
	IncludeDirs      []string
	Defines          []string
	BuildTarget      string
	HeaderOnly       bool
	Language         string
	LinkLibraries    []string
}

type Builder struct {
	Root       string
	Config     *project.Config
	Timeout    time.Duration
	TargetOS   string
	TargetArch string
}

func cmakeBuildArgs(buildDir, buildType string) []string {
	parallelism := runtime.NumCPU()
	if parallelism < 1 {
		parallelism = 1
	}
	return []string{"--build", buildDir, "--config", buildType, "--parallel", fmt.Sprintf("%d", parallelism)}
}

func NewBuilder(root string, config *project.Config) *Builder {
	return NewBuilderForTarget(root, config, runtime.GOOS, runtime.GOARCH)
}

func NewBuilderForTarget(root string, config *project.Config, targetOS, targetArch string) *Builder {
	if targetOS == "" {
		targetOS = runtime.GOOS
	}
	if targetArch == "" {
		targetArch = runtime.GOARCH
	}
	return &Builder{
		Root: root, Config: config, Timeout: 20 * time.Minute,
		TargetOS: targetOS, TargetArch: targetArch,
	}
}

func (builder *Builder) BuildImports(imports []Import) (map[string]Artifact, error) {
	result := make(map[string]Artifact, len(imports))
	if len(imports) == 0 {
		return result, nil
	}
	if builder == nil || builder.Config == nil {
		return nil, errors.New("native build: project configuration is required")
	}
	if err := builder.validateTargetToolchain(); err != nil {
		return nil, err
	}

	for _, item := range imports {
		dependency, exists := builder.Config.Native.Dependencies[item.Alias]
		if !exists {
			for _, candidate := range builder.Config.Native.Dependencies {
				if sameSource(candidate.Source, item.Source) {
					dependency = candidate
					exists = true
					break
				}
			}
		}
		if !exists {
			dependency = project.NativeDependency{}
		}

		source := dependency.Source
		if source == "" {
			source = item.Source
		}
		if item.Headers != nil {
			dependency.Headers = item.Headers
		}
		if item.IncludeDirs != nil {
			dependency.IncludeDirs = item.IncludeDirs
		}
		if item.Defines != nil {
			dependency.Defines = item.Defines
		}
		if item.Library != "" {
			dependency.Library = item.Library
		}
		if item.BuildTarget != "" {
			dependency.BuildTarget = item.BuildTarget
		}
		if item.HeaderOnly {
			dependency.HeaderOnly = true
		}
		if item.Language != "" {
			dependency.Language = item.Language
		}
		if item.LinkLibraries != nil {
			dependency.LinkLibraries = item.LinkLibraries
		}
		artifact, err := builder.build(item.Alias, source, dependency, item.CMakeArgs, result)
		if err != nil {
			return nil, fmt.Errorf("build native dependency %s: %w", item.Alias, err)
		}
		if len(item.Headers) > 0 {
			artifact.Headers = item.Headers
		}
		if len(item.IncludeDirs) > 0 {
			inlineIncludeDirs, includeErr := resolveIncludeDirs(artifact.SourceDir, item.IncludeDirs)
			if includeErr != nil {
				return nil, fmt.Errorf("native dependency %s include directories: %w", item.Alias, includeErr)
			}
			artifact.IncludeDirs = appendUniquePaths(artifact.IncludeDirs, inlineIncludeDirs...)
		}
		if len(item.Defines) > 0 {
			artifact.Defines = item.Defines
		}
		result[item.Alias] = artifact
	}
	return result, nil
}

func (builder *Builder) Build(alias, source string, dependency project.NativeDependency, inlineArgs []string) (Artifact, error) {
	return builder.build(alias, source, dependency, inlineArgs, nil)
}

func (builder *Builder) build(alias, source string, dependency project.NativeDependency, inlineArgs []string, available map[string]Artifact) (Artifact, error) {
	if alias == "" {
		return Artifact{}, errors.New("native dependency alias is required")
	}
	if source == "" {
		return Artifact{}, errors.New("native dependency source is required")
	}
	root, err := filepath.Abs(builder.Root)
	if err != nil {
		return Artifact{}, err
	}
	cacheRoot := filepath.Join(root, ".infrared", "cache", "native")
	if err := os.MkdirAll(cacheRoot, 0o755); err != nil {
		return Artifact{}, fmt.Errorf("create native cache: %w", err)
	}

	var repository, ref, localPath string
	if !strings.Contains(source, "://") && !strings.HasPrefix(source, "git@") {
		candidate := source
		if !filepath.IsAbs(candidate) {
			candidate = filepath.Join(root, candidate)
		}
		if info, statErr := os.Stat(candidate); statErr == nil && info.IsDir() {
			localPath, err = filepath.Abs(candidate)
			if err != nil {
				return Artifact{}, err
			}
		}
	}
	if localPath == "" {
		repository, ref, localPath, err = resolveSource(source, dependency.Ref)
		if err != nil {
			return Artifact{}, err
		}
	}
	fingerprint := cacheFingerprint(repository+"|"+localPath+"|"+source, ref, dependency, inlineArgs, builder.TargetOS, builder.TargetArch)
	cacheKey := sanitize(alias) + "-" + fingerprint[:16]
	cacheDir := filepath.Join(cacheRoot, cacheKey)
	sourceDir := filepath.Join(cacheDir, "source")
	buildDir := filepath.Join(cacheDir, "build")
	outputDir := filepath.Join(root, ".infrared", "native", builder.TargetOS+"-"+builder.TargetArch, sanitize(alias))

	if localPath != "" {
		sourceDir = localPath
		cacheDir = filepath.Join(cacheRoot, cacheKey)
		buildDir = filepath.Join(cacheDir, "build")
	}

	if _, err := os.Stat(sourceDir); errors.Is(err, os.ErrNotExist) {
		if repository == "" {
			return Artifact{}, fmt.Errorf("native source directory does not exist: %s", sourceDir)
		}
		if err := os.MkdirAll(cacheDir, 0o755); err != nil {
			return Artifact{}, err
		}
		git := builder.Config.Build.Git
		args := []string{"clone", "--depth", "1"}
		if ref != "" {
			args = append(args, "--branch", ref, "--single-branch")
		}
		args = append(args, "--recurse-submodules", "--", repository, sourceDir)
		if err := builder.runCommand(filepath.Dir(cacheDir), git, args...); err != nil {
			return Artifact{}, fmt.Errorf("clone %s: %w", repository, err)
		}
	}

	if dependency.HeaderOnly {
		return builder.buildHeaderOnly(alias, source, dependency, inlineArgs, sourceDir, cacheDir, outputDir, available)
	}

	cmakeLists := filepath.Join(sourceDir, "CMakeLists.txt")
	if info, err := os.Stat(cmakeLists); err != nil || info.IsDir() {
		if dependency.Binary != "" {
			return builder.usePrebuilt(alias, source, dependency, sourceDir, outputDir)
		}
		return Artifact{}, fmt.Errorf("%s has no CMakeLists.txt; set header_only = true for a header implementation, or configure a prebuilt binary with binary = ...", source)
	}

	cmake := builder.Config.Build.CMake
	if cmake == "" {
		cmake = "cmake"
	}
	if err := os.MkdirAll(buildDir, 0o755); err != nil {
		return Artifact{}, fmt.Errorf("create CMake build directory: %w", err)
	}

	cmakeArgs := append([]string(nil), builder.Config.Build.CMakeArgs...)
	cmakeArgs = append(cmakeArgs, dependency.CMakeArgs...)
	cmakeArgs = append(cmakeArgs, inlineArgs...)
	if !hasCMakeDefinition(cmakeArgs, "BUILD_SHARED_LIBS") {
		cmakeArgs = append(cmakeArgs, "-DBUILD_SHARED_LIBS=ON")
	}
	if !hasCMakeDefinition(cmakeArgs, "CMAKE_POSITION_INDEPENDENT_CODE") {
		cmakeArgs = append(cmakeArgs, "-DCMAKE_POSITION_INDEPENDENT_CODE=ON")
	}
	buildType := builder.Config.Build.BuildType
	if buildType == "" {
		buildType = "Release"
	}
	configureArgs := []string{"-S", sourceDir, "-B", buildDir, "-DCMAKE_BUILD_TYPE=" + buildType}
	configureArgs = append(configureArgs, cmakeArgs...)
	configureArgs = append(configureArgs, builder.targetCMakeArgs()...)
	if err := builder.runCommand(root, cmake, configureArgs...); err != nil {
		return Artifact{}, fmt.Errorf("CMake configure failed: %w", err)
	}

	buildArgs := cmakeBuildArgs(buildDir, buildType)
	target := dependency.BuildTarget
	if target != "" {
		buildArgs = append(buildArgs, "--target", target)
	}
	if err := builder.runCommand(root, cmake, buildArgs...); err != nil {
		return Artifact{}, fmt.Errorf("CMake build failed: %w", err)
	}

	libraryPath, err := findSharedLibrary(buildDir, dependency.Library)
	if err != nil {
		return Artifact{}, err
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return Artifact{}, err
	}
	outputPath := filepath.Join(outputDir, filepath.Base(libraryPath))
	if err := copyFile(libraryPath, outputPath); err != nil {
		return Artifact{}, fmt.Errorf("stage native library: %w", err)
	}
	runtimeLibraries, err := stageRuntimeLibraryFiles(builder.TargetOS, libraryPath, outputDir, outputPath)
	if err != nil {
		return Artifact{}, err
	}
	linkPath := outputPath
	if builder.TargetOS == "windows" && strings.EqualFold(filepath.Ext(outputPath), ".dll") {
		importLibrary, findErr := findImportLibrary(buildDir, filepath.Base(libraryPath))
		if findErr != nil {
			return Artifact{}, fmt.Errorf("stage Windows import library: %w", findErr)
		}
		stagedImportLibrary := filepath.Join(outputDir, filepath.Base(importLibrary))
		if err := copyFile(importLibrary, stagedImportLibrary); err != nil {
			return Artifact{}, fmt.Errorf("stage Windows import library: %w", err)
		}
		linkPath = stagedImportLibrary
	}

	includeDirs, err := resolveIncludeDirs(sourceDir, dependency.IncludeDirs)
	if err != nil {
		return Artifact{}, err
	}
	if len(includeDirs) == 0 {
		for _, candidate := range []string{"include", "src", "."} {
			path := filepath.Join(sourceDir, candidate)
			if info, statErr := os.Stat(path); statErr == nil && info.IsDir() {
				includeDirs = append(includeDirs, path)
			}
			if candidate == "." && len(includeDirs) > 0 {
				break
			}
		}
	}
	includeDirs = appendUniquePaths(includeDirs, buildIncludeDirectories(buildDir)...)
	headers := append([]string(nil), dependency.Headers...)
	if len(headers) == 0 {
		headers, err = discoverHeaders(sourceDir, includeDirs)
		if err != nil {
			return Artifact{}, err
		}
	}
	if len(headers) == 0 {
		return Artifact{}, fmt.Errorf("no C headers discovered for %s; add headers = [...] to infrared.toml", alias)
	}

	return Artifact{
		Alias:            alias,
		Source:           source,
		SourceDir:        sourceDir,
		LibraryPath:      outputPath,
		LinkPath:         linkPath,
		RuntimeLibraries: runtimeLibraries,
		Headers:          headers,
		IncludeDirs:      includeDirs,
		Defines:          append([]string(nil), dependency.Defines...),
		BuildTarget:      target,
	}, nil
}

func (builder *Builder) usePrebuilt(alias, source string, dependency project.NativeDependency, sourceDir, outputDir string) (Artifact, error) {
	binaryPath := dependency.Binary
	if !filepath.IsAbs(binaryPath) {
		binaryPath = filepath.Join(sourceDir, binaryPath)
	}
	if _, err := os.Stat(binaryPath); err != nil {
		return Artifact{}, fmt.Errorf("prebuilt native binary %q: %w", binaryPath, err)
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return Artifact{}, err
	}
	outputPath := filepath.Join(outputDir, filepath.Base(binaryPath))
	if err := copyFile(binaryPath, outputPath); err != nil {
		return Artifact{}, err
	}
	runtimeLibraries, err := stageRuntimeLibraryFiles(builder.TargetOS, binaryPath, outputDir, outputPath)
	if err != nil {
		return Artifact{}, err
	}
	linkPath := outputPath
	if builder.TargetOS == "windows" && strings.EqualFold(filepath.Ext(outputPath), ".dll") {
		if importLibrary, findErr := findImportLibrary(sourceDir, filepath.Base(binaryPath)); findErr == nil {
			stagedImportLibrary := filepath.Join(outputDir, filepath.Base(importLibrary))
			if err := copyFile(importLibrary, stagedImportLibrary); err != nil {
				return Artifact{}, err
			}
			linkPath = stagedImportLibrary
		}
	}
	includeDirs, err := resolveIncludeDirs(sourceDir, dependency.IncludeDirs)
	if err != nil {
		return Artifact{}, err
	}
	return Artifact{
		Alias: alias, Source: source, SourceDir: sourceDir, LibraryPath: outputPath, LinkPath: linkPath,
		RuntimeLibraries: runtimeLibraries,
		Headers:          append([]string(nil), dependency.Headers...), IncludeDirs: includeDirs,
		Defines: append([]string(nil), dependency.Defines...),
	}, nil
}

func (builder *Builder) runCommand(directory, name string, args ...string) error {
	timeout := builder.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	command := exec.CommandContext(ctx, name, args...)
	command.Dir = directory
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("%s timed out after %s", name, timeout)
		}
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

func resolveSource(raw, configuredRef string) (repository, ref, localPath string, err error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", "", errors.New("empty C library source")
	}
	if strings.HasPrefix(raw, "file://") {
		return "", configuredRef, strings.TrimPrefix(raw, "file://"), nil
	}
	if info, statErr := os.Stat(raw); statErr == nil && info.IsDir() {
		absolute, absErr := filepath.Abs(raw)
		return "", configuredRef, absolute, absErr
	}

	source := raw
	if strings.HasPrefix(source, "github.com/") {
		source = "https://github.com/" + strings.TrimLeft(strings.TrimPrefix(source, "github.com/"), "/")
	}
	if !strings.Contains(source, "://") && strings.Count(source, "/") == 1 {
		source = "https://github.com/" + strings.TrimPrefix(source, "/")
	}
	if hash := strings.LastIndex(source, "#"); hash >= 0 {
		if configuredRef == "" {
			configuredRef = source[hash+1:]
		}
		source = source[:hash]
	}
	if strings.HasPrefix(source, "git@") {
		if configuredRef == "" {
			configuredRef = ""
		}
		return source, configuredRef, "", nil
	}
	if !strings.HasPrefix(source, "https://") && !strings.HasPrefix(source, "http://") {
		return "", "", "", fmt.Errorf("native source must be a local path or Git URL, got %q", raw)
	}
	return strings.TrimSuffix(source, ".git") + ".git", configuredRef, "", nil
}

func cacheFingerprint(source, ref string, dependency project.NativeDependency, inlineArgs []string, targetOS, targetArch string) string {
	values := []string{
		source, ref, dependency.Library, dependency.BuildTarget, targetOS, targetArch,
		builderBuildType(dependency), dependency.Language,
		os.Getenv("CC"), os.Getenv("CXX"), os.Getenv("INFRARED_CMAKE_TOOLCHAIN_FILE"), os.Getenv("CMAKE_TOOLCHAIN_FILE"),
	}
	if dependency.HeaderOnly {
		values = append(values, "header-only")
	}
	values = append(values, dependency.Headers...)
	values = append(values, dependency.IncludeDirs...)
	values = append(values, dependency.Defines...)
	values = append(values, dependency.LinkLibraries...)
	values = append(values, dependency.CMakeArgs...)
	values = append(values, inlineArgs...)
	data := strings.Join(values, "\x00")
	sum := sha256.Sum256([]byte(data))
	return hex.EncodeToString(sum[:])
}

func builderBuildType(_ project.NativeDependency) string { return "Release" }

func (builder *Builder) validateTargetToolchain() error {
	if builder == nil || (builder.TargetOS == runtime.GOOS && builder.TargetArch == runtime.GOARCH) {
		return nil
	}
	if strings.TrimSpace(os.Getenv("INFRARED_CMAKE_TOOLCHAIN_FILE")) != "" ||
		strings.TrimSpace(os.Getenv("CMAKE_TOOLCHAIN_FILE")) != "" {
		return nil
	}

	cc := strings.TrimSpace(os.Getenv("CC"))
	cxx := strings.TrimSpace(os.Getenv("CXX"))
	compilers := map[string][2]string{
		"linux/arm64":   {"aarch64-linux-gnu-gcc", "aarch64-linux-gnu-g++"},
		"windows/amd64": {"x86_64-w64-mingw32-gcc", "x86_64-w64-mingw32-g++"},
		"windows/arm64": {"aarch64-w64-mingw32-gcc", "aarch64-w64-mingw32-g++"},
	}
	if pair, exists := compilers[builder.TargetOS+"/"+builder.TargetArch]; exists {
		if cc == "" {
			if path, err := exec.LookPath(pair[0]); err == nil {
				cc = path
			}
		}
		if cxx == "" {
			if path, err := exec.LookPath(pair[1]); err == nil {
				cxx = path
			}
		}
	}
	if cc == "" || cxx == "" {
		return fmt.Errorf(
			"native imports for %s require a target C/C++ toolchain; set CC and CXX or INFRARED_CMAKE_TOOLCHAIN_FILE",
			builder.TargetOS+"/"+builder.TargetArch,
		)
	}
	return nil
}

func (builder *Builder) targetCMakeArgs() []string {
	if builder == nil || (builder.TargetOS == runtime.GOOS && builder.TargetArch == runtime.GOARCH) {
		return nil
	}

	systemNames := map[string]string{
		"linux": "Linux", "windows": "Windows", "darwin": "Darwin", "freebsd": "FreeBSD", "android": "Android",
	}
	systemName, ok := systemNames[builder.TargetOS]
	if !ok {
		return nil
	}

	processor := builder.TargetArch
	switch processor {
	case "amd64":
		processor = "x86_64"
	case "arm64":
		processor = "aarch64"
	}

	arguments := []string{
		"-DCMAKE_SYSTEM_NAME=" + systemName,
		"-DCMAKE_SYSTEM_PROCESSOR=" + processor,
	}
	toolchain := strings.TrimSpace(os.Getenv("INFRARED_CMAKE_TOOLCHAIN_FILE"))
	if toolchain == "" {
		toolchain = strings.TrimSpace(os.Getenv("CMAKE_TOOLCHAIN_FILE"))
	}
	if toolchain != "" {
		arguments = append(arguments, "-DCMAKE_TOOLCHAIN_FILE="+toolchain)
		if builder.TargetOS == "android" {
			arguments = append(arguments, "-DANDROID_ABI=arm64-v8a", "-DANDROID_PLATFORM=android-21")
		}
		return arguments
	}
	if builder.TargetOS == "android" {
		return append(arguments, "-DANDROID_ABI=arm64-v8a", "-DANDROID_PLATFORM=android-21")
	}
	if builder.TargetOS == "darwin" {
		arguments = append(arguments, "-DCMAKE_OSX_ARCHITECTURES="+builder.TargetArch)
	}

	compilers := map[string][2]string{
		"linux/arm64":   {"aarch64-linux-gnu-gcc", "aarch64-linux-gnu-g++"},
		"windows/amd64": {"x86_64-w64-mingw32-gcc", "x86_64-w64-mingw32-g++"},
		"windows/arm64": {"aarch64-w64-mingw32-gcc", "aarch64-w64-mingw32-g++"},
	}
	if pair, exists := compilers[builder.TargetOS+"/"+builder.TargetArch]; exists {
		cc := strings.TrimSpace(os.Getenv("CC"))
		cxx := strings.TrimSpace(os.Getenv("CXX"))
		if cc == "" {
			if path, err := exec.LookPath(pair[0]); err == nil {
				cc = path
			}
		}
		if cxx == "" {
			if path, err := exec.LookPath(pair[1]); err == nil {
				cxx = path
			}
		}
		if cc != "" {
			arguments = append(arguments, "-DCMAKE_C_COMPILER="+cc)
		}
		if cxx != "" {
			arguments = append(arguments, "-DCMAKE_CXX_COMPILER="+cxx)
		}
	} else {
		if cc := strings.TrimSpace(os.Getenv("CC")); cc != "" {
			arguments = append(arguments, "-DCMAKE_C_COMPILER="+cc)
		}
		if cxx := strings.TrimSpace(os.Getenv("CXX")); cxx != "" {
			arguments = append(arguments, "-DCMAKE_CXX_COMPILER="+cxx)
		}
	}
	return arguments
}

func findSharedLibrary(root, preferred string) (string, error) {
	var candidates []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		name := strings.ToLower(entry.Name())
		isShared := strings.HasSuffix(name, ".dll") || strings.HasSuffix(name, ".dylib") ||
			strings.HasSuffix(name, ".so") || strings.Contains(name, ".so.")
		if isShared {
			candidates = append(candidates, path)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(candidates)
	if preferred != "" {
		for _, candidate := range candidates {
			base := strings.ToLower(filepath.Base(candidate))
			needle := strings.ToLower(preferred)
			if base == needle || base == "lib"+needle+".so" || base == needle+".dll" ||
				base == "lib"+needle+".dll" || base == "lib"+needle+".dylib" ||
				strings.HasPrefix(base, "lib"+needle+".so.") {
				return candidate, nil
			}
		}
		return "", fmt.Errorf("built shared library %q was not found under %s (found %v)", preferred, root, candidates)
	}
	if len(candidates) == 1 {
		return candidates[0], nil
	}
	if len(candidates) == 0 {
		return "", fmt.Errorf("CMake build produced no shared libraries under %s; check BUILD_SHARED_LIBS and the selected target", root)
	}
	return "", fmt.Errorf("CMake build produced multiple shared libraries %v; set library = %q in infrared.toml", candidates, "SDL3")
}

func discoverHeaders(sourceDir string, includeDirs []string) ([]string, error) {
	var headers []string
	roots := includeDirs
	if len(roots) == 0 {
		roots = []string{sourceDir}
	}
	seen := make(map[string]struct{})
	for _, root := range roots {
		if !filepath.IsAbs(root) {
			root = filepath.Join(sourceDir, root)
		}
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				base := strings.ToLower(entry.Name())
				if base == ".git" || base == "test" || base == "tests" || base == "examples" || base == "cmake" {
					return filepath.SkipDir
				}
				return nil
			}
			ext := strings.ToLower(filepath.Ext(entry.Name()))
			if ext != ".h" && ext != ".hpp" {
				return nil
			}
			relative, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			relative = filepath.ToSlash(relative)
			if _, exists := seen[relative]; !exists {
				seen[relative] = struct{}{}
				headers = append(headers, relative)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(headers)
	if len(headers) > 256 {
		return nil, fmt.Errorf("header discovery found %d headers; add explicit headers = [...] to infrared.toml (limit 256)", len(headers))
	}
	return headers, nil
}

func resolveIncludeDirs(root string, directories []string) ([]string, error) {
	var result []string
	for _, directory := range directories {
		if strings.TrimSpace(directory) == "" {
			continue
		}
		if !filepath.IsAbs(directory) {
			directory = filepath.Join(root, directory)
		}
		absolute, err := filepath.Abs(directory)
		if err != nil {
			return nil, err
		}
		if info, err := os.Stat(absolute); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("include directory %q does not exist", absolute)
		}
		result = append(result, absolute)
	}
	return result, nil
}

func hasCMakeDefinition(arguments []string, name string) bool {
	prefix := "-D" + name + "="
	for _, argument := range arguments {
		if strings.HasPrefix(argument, prefix) {
			return true
		}
	}
	return false
}

func sanitize(value string) string {
	var output strings.Builder
	for _, char := range value {
		if char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || char == '_' || char == '-' {
			output.WriteRune(char)
		} else {
			output.WriteByte('_')
		}
	}
	if output.Len() == 0 {
		return "native"
	}
	return output.String()
}

func copyFile(source, destination string) error {
	input, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	mode := os.FileMode(0o755)
	if info, statErr := os.Stat(source); statErr == nil {
		mode = info.Mode().Perm()
	}
	return os.WriteFile(destination, input, mode)
}

func buildIncludeDirectories(buildDir string) []string {
	entries, err := os.ReadDir(buildDir)
	if err != nil {
		return nil
	}
	var directories []string
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(strings.ToLower(entry.Name()), "include") {
			continue
		}
		directories = append(directories, filepath.Join(buildDir, entry.Name()))
	}
	return directories
}

func appendUniquePaths(existing []string, additions ...string) []string {
	seen := make(map[string]struct{}, len(existing)+len(additions))
	result := make([]string, 0, len(existing)+len(additions))
	for _, value := range append(append([]string(nil), existing...), additions...) {
		absolute, err := filepath.Abs(value)
		if err == nil {
			value = absolute
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}
