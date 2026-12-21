package nativebuild

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"infrared/project"
)

var cMacroName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func (builder *Builder) buildHeaderOnly(
	alias string,
	source string,
	dependency project.NativeDependency,
	inlineArgs []string,
	sourceDir string,
	cacheDir string,
	outputDir string,
	available map[string]Artifact,
) (Artifact, error) {
	language := strings.ToLower(strings.TrimSpace(dependency.Language))
	if language == "" {
		language = "c"
		for _, header := range dependency.Headers {
			ext := strings.ToLower(filepath.Ext(header))
			if ext == ".hpp" || ext == ".hh" || ext == ".hxx" {
				language = "c++"
				break
			}
		}
	}

	cmakeLanguage := "C"
	sourceExtension := ".c"
	switch language {
	case "c", "c99", "c11", "c17":
	case "c++", "cpp", "cxx", "c++11", "c++14", "c++17", "c++20":
		cmakeLanguage = "CXX"
		sourceExtension = ".cpp"
	default:
		return Artifact{}, fmt.Errorf("unsupported header-only language %q; use c or c++", dependency.Language)
	}

	includeDirs, err := resolveIncludeDirs(sourceDir, dependency.IncludeDirs)
	if err != nil {
		return Artifact{}, err
	}
	if len(includeDirs) == 0 {
		for _, candidate := range []string{"include", "src", "vendor", "."} {
			path := filepath.Join(sourceDir, candidate)
			if info, statErr := os.Stat(path); statErr == nil && info.IsDir() {
				includeDirs = append(includeDirs, path)
			}
		}
	}

	linkPaths := make([]string, 0, len(dependency.LinkLibraries))
	linkNames := make([]string, 0, len(dependency.LinkLibraries))
	runtimePaths := make([]string, 0, len(dependency.LinkLibraries))
	for _, name := range dependency.LinkLibraries {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if artifact, ok := available[name]; ok {
			linkPath := artifact.LinkPath
			if linkPath == "" {
				linkPath = artifact.LibraryPath
			}
			linkPaths = append(linkPaths, linkPath)
			includeDirs = appendUniquePaths(includeDirs, artifact.IncludeDirs...)
			runtimePaths = append(runtimePaths, filepath.Join("..", sanitize(name)))
			continue
		}
		if builder.Config != nil {
			if _, configured := builder.Config.Native.Dependencies[name]; configured {
				return Artifact{}, fmt.Errorf("link dependency %q has not been built yet; import it before %q", name, alias)
			}
		}
		if info, statErr := os.Stat(name); statErr == nil && !info.IsDir() {
			absolute, absErr := filepath.Abs(name)
			if absErr != nil {
				return Artifact{}, absErr
			}
			linkPaths = append(linkPaths, absolute)
		} else {
			linkNames = append(linkNames, name)
		}
	}

	includeDirs = appendUniquePaths(nil, includeDirs...)
	headers := append([]string(nil), dependency.Headers...)
	if len(headers) == 0 {
		headers, err = discoverHeaders(sourceDir, includeDirs)
		if err != nil {
			return Artifact{}, err
		}
	}
	if len(headers) == 0 {
		return Artifact{}, fmt.Errorf("no C/C++ headers discovered for header-only dependency %s; add headers = [...] to import() or infrared.toml", alias)
	}

	var implementation strings.Builder
	for _, define := range dependency.Defines {
		define = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(define), "-D"))
		if define == "" {
			continue
		}
		name, value, hasValue := strings.Cut(define, "=")
		if !cMacroName.MatchString(name) {
			return Artifact{}, fmt.Errorf("invalid preprocessor definition %q", define)
		}
		if !hasValue {
			value = "1"
		}
		implementation.WriteString("#ifndef ")
		implementation.WriteString(name)
		implementation.WriteString("\n#define ")
		implementation.WriteString(name)
		implementation.WriteByte(' ')
		implementation.WriteString(value)
		implementation.WriteString("\n#endif\n")
	}
	for _, header := range headers {
		header = filepath.ToSlash(strings.TrimSpace(header))
		if header == "" || strings.ContainsAny(header, "\r\n\"") {
			return Artifact{}, fmt.Errorf("invalid header include path %q", header)
		}
		implementation.WriteString("#include ")
		implementation.WriteString(strconv.Quote(header))
		implementation.WriteByte('\n')
	}

	shimDir := filepath.Join(cacheDir, "header-only")
	if err := os.MkdirAll(shimDir, 0o755); err != nil {
		return Artifact{}, fmt.Errorf("create header-only source directory: %w", err)
	}
	shimSource := filepath.Join(shimDir, "implementation"+sourceExtension)
	if err := os.WriteFile(shimSource, []byte(implementation.String()), 0o644); err != nil {
		return Artifact{}, fmt.Errorf("write generated header implementation: %w", err)
	}

	target := "infrared_header_" + sanitize(alias)
	var cmakeLists strings.Builder
	cmakeLists.WriteString("cmake_minimum_required(VERSION 3.16)\n")
	cmakeLists.WriteString("project(infrared_header_only LANGUAGES ")
	cmakeLists.WriteString(cmakeLanguage)
	cmakeLists.WriteString(")\n")
	fmt.Fprintf(&cmakeLists, "add_library(%s SHARED %s)\n", target, filepath.Base(shimSource))
	fmt.Fprintf(&cmakeLists, "set_target_properties(%s PROPERTIES OUTPUT_NAME %s POSITION_INDEPENDENT_CODE ON)\n",
		target, cmakeString(sanitize(alias)))

	if len(includeDirs) > 0 {
		cmakeLists.WriteString("target_include_directories(" + target + " PRIVATE\n")
		for _, directory := range includeDirs {
			fmt.Fprintf(&cmakeLists, "  %s\n", cmakeString(directory))
		}
		cmakeLists.WriteString(")\n")
	}
	if len(linkPaths)+len(linkNames) > 0 {
		cmakeLists.WriteString("target_link_libraries(" + target + " PRIVATE\n")
		for _, library := range linkPaths {
			fmt.Fprintf(&cmakeLists, "  %s\n", cmakeString(library))
		}
		for _, library := range linkNames {
			fmt.Fprintf(&cmakeLists, "  %s\n", cmakeString(library))
		}
		cmakeLists.WriteString(")\n")
	}
	if len(runtimePaths) > 0 && (builder.TargetOS == "linux" || builder.TargetOS == "freebsd" || builder.TargetOS == "darwin") {
		prefix := "$ORIGIN"
		if builder.TargetOS == "darwin" {
			prefix = "@loader_path"
		}
		paths := make([]string, 0, len(runtimePaths))
		for _, path := range runtimePaths {
			paths = append(paths, prefix+"/"+filepath.ToSlash(path))
		}
		fmt.Fprintf(&cmakeLists, "set_target_properties(%s PROPERTIES BUILD_RPATH %s INSTALL_RPATH %s BUILD_WITH_INSTALL_RPATH TRUE)\n",
			target, cmakeString(strings.Join(paths, ";")), cmakeString(strings.Join(paths, ";")))
	}
	if err := os.WriteFile(filepath.Join(shimDir, "CMakeLists.txt"), []byte(cmakeLists.String()), 0o644); err != nil {
		return Artifact{}, fmt.Errorf("write header-only CMake project: %w", err)
	}

	cmake := "cmake"
	if builder.Config != nil && builder.Config.Build.CMake != "" {
		cmake = builder.Config.Build.CMake
	}
	buildType := "Release"
	if builder.Config != nil && builder.Config.Build.BuildType != "" {
		buildType = builder.Config.Build.BuildType
	}
	buildDir := filepath.Join(cacheDir, "header-build")
	if err := os.MkdirAll(buildDir, 0o755); err != nil {
		return Artifact{}, fmt.Errorf("create header-only build directory: %w", err)
	}

	cmakeArgs := make([]string, 0)
	if builder.Config != nil {
		cmakeArgs = append(cmakeArgs, builder.Config.Build.CMakeArgs...)
	}
	cmakeArgs = append(cmakeArgs, dependency.CMakeArgs...)
	cmakeArgs = append(cmakeArgs, inlineArgs...)
	configureArgs := []string{"-S", shimDir, "-B", buildDir, "-DCMAKE_BUILD_TYPE=" + buildType}
	configureArgs = append(configureArgs, cmakeArgs...)
	configureArgs = append(configureArgs, builder.targetCMakeArgs()...)
	if err := builder.runCommand(builder.Root, cmake, configureArgs...); err != nil {
		return Artifact{}, fmt.Errorf("header-only CMake configure failed: %w", err)
	}
	if err := builder.runCommand(builder.Root, cmake, "--build", buildDir, "--config", buildType, "--parallel"); err != nil {
		return Artifact{}, fmt.Errorf("header-only implementation build failed: %w", err)
	}

	libraryPath, err := findSharedLibrary(buildDir, sanitize(alias))
	if err != nil {
		return Artifact{}, fmt.Errorf("build header-only dependency %s: %w", alias, err)
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return Artifact{}, err
	}
	outputPath := filepath.Join(outputDir, filepath.Base(libraryPath))
	if err := copyFile(libraryPath, outputPath); err != nil {
		return Artifact{}, fmt.Errorf("stage header-only library: %w", err)
	}

	return Artifact{
		Alias:         alias,
		Source:        source,
		SourceDir:     sourceDir,
		LibraryPath:   outputPath,
		LinkPath:      outputPath,
		Headers:       headers,
		IncludeDirs:   includeDirs,
		Defines:       append([]string(nil), dependency.Defines...),
		HeaderOnly:    true,
		Language:      language,
		LinkLibraries: append([]string(nil), dependency.LinkLibraries...),
	}, nil
}

func cmakeString(value string) string {
	value = strings.ReplaceAll(value, "\\", "/")
	value = strings.ReplaceAll(value, "\"", "\\\"")
	return "\"" + value + "\""
}

func findImportLibrary(directory, dllName string) (string, error) {
	stem := strings.TrimSuffix(dllName, filepath.Ext(dllName))
	candidates := []string{
		filepath.Join(directory, stem+".lib"),
		filepath.Join(directory, "lib"+stem+".dll.a"),
		filepath.Join(directory, stem+".dll.a"),
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}

	var matches []string
	err := filepath.WalkDir(directory, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		name := strings.ToLower(entry.Name())
		if (strings.HasSuffix(name, ".lib") || strings.HasSuffix(name, ".dll.a")) &&
			strings.Contains(name, strings.ToLower(stem)) {
			matches = append(matches, path)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(matches)
	if len(matches) == 1 {
		return matches[0], nil
	}
	return "", fmt.Errorf("could not find an import library for %s beside %s (matches: %v)", dllName, directory, matches)
}
