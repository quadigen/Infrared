package main

import (
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"infrared/bundle"
	"infrared/ember"
	"infrared/linker"
	"infrared/nativebuild"
	"infrared/project"
)

func prepareProjectForTarget(scriptPath string, target buildTarget) (*projectBuild, error) {
	root, err := project.FindRoot(scriptPath)
	if err != nil {
		return nil, err
	}
	config, err := project.LoadOrDefault(root)
	if err != nil {
		return nil, err
	}
	if _, err := ember.InstallIfNeeded(root); err != nil {
		return nil, fmt.Errorf("install project packages: %w", err)
	}
	imports, err := nativebuild.DiscoverImports(root)
	if err != nil {
		return nil, err
	}
	builder := nativebuild.NewBuilderForTarget(root, config, target.OS, target.Arch)
	artifacts, err := builder.BuildImports(imports)
	if err != nil {
		return nil, err
	}
	return &projectBuild{Root: root, Config: config, Artifacts: artifacts}, nil
}

func findInfraredSourceRoot() (string, error) {
	var candidates []string
	if configured := strings.TrimSpace(os.Getenv("INFRARED_SOURCE_DIR")); configured != "" {
		candidates = append(candidates, configured)
	}
	if _, sourceFile, _, ok := runtime.Caller(0); ok {
		candidates = append(candidates, filepath.Dir(sourceFile))
	}
	if current, err := os.Getwd(); err == nil {
		candidates = append(candidates, current)
	}

	seen := make(map[string]bool)
	for _, candidate := range candidates {
		absolute, err := filepath.Abs(candidate)
		if err != nil {
			continue
		}
		for directory := absolute; ; directory = filepath.Dir(directory) {
			if seen[directory] {
				break
			}
			seen[directory] = true
			manifest := filepath.Join(directory, "go.mod")
			data, readErr := os.ReadFile(manifest)
			if readErr == nil && strings.Contains(string(data), "module infrared\n") {
				if _, statErr := os.Stat(filepath.Join(directory, "main.go")); statErr == nil {
					return directory, nil
				}
			}
			parent := filepath.Dir(directory)
			if parent == directory {
				break
			}
		}
	}
	return "", fmt.Errorf("Infrared source checkout not found; set INFRARED_SOURCE_DIR or pass --runtime <target-runtime>")
}

func androidNDKRoot() string {
	for _, name := range []string{"ANDROID_NDK_HOME", "ANDROID_NDK_ROOT"} {
		if root := strings.TrimSpace(os.Getenv(name)); root != "" {
			return root
		}
	}
	return ""
}

func targetCompilerEnvironment(target buildTarget) (string, string, error) {
	cc := strings.TrimSpace(os.Getenv("CC"))
	cxx := strings.TrimSpace(os.Getenv("CXX"))
	if cc != "" && cxx != "" {
		return cc, cxx, nil
	}

	candidates := map[string][2]string{
		"linux/arm64":   {"aarch64-linux-gnu-gcc", "aarch64-linux-gnu-g++"},
		"windows/amd64": {"x86_64-w64-mingw32-gcc", "x86_64-w64-mingw32-g++"},
		"windows/arm64": {"aarch64-w64-mingw32-gcc", "aarch64-w64-mingw32-g++"},
	}
	pair, known := candidates[target.String()]
	if known {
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

	if target.OS == "android" {
		if ndkCompiler := strings.TrimSpace(os.Getenv("ANDROID_NDK_CC")); ndkCompiler != "" && cc == "" {
			cc = ndkCompiler
		}
		if ndkCompiler := strings.TrimSpace(os.Getenv("ANDROID_NDK_CXX")); ndkCompiler != "" && cxx == "" {
			cxx = ndkCompiler
		}
		if ndkRoot := androidNDKRoot(); ndkRoot != "" {
			hostTag := "linux-x86_64"
			switch runtime.GOOS {
			case "darwin":
				hostTag = "darwin-x86_64"
				if runtime.GOARCH == "arm64" {
					hostTag = "darwin-arm64"
				}
			case "windows":
				hostTag = "windows-x86_64"
			}
			bin := filepath.Join(ndkRoot, "toolchains", "llvm", "prebuilt", hostTag, "bin")
			if cc == "" {
				candidate := filepath.Join(bin, "aarch64-linux-android21-clang")
				if _, err := os.Stat(candidate); err == nil {
					cc = candidate
				}
			}
			if cxx == "" {
				candidate := filepath.Join(bin, "aarch64-linux-android21-clang++")
				if _, err := os.Stat(candidate); err == nil {
					cxx = candidate
				}
			}
		}
	}
	if cc == "" || cxx == "" {
		return "", "", fmt.Errorf(
			"cross-compiling %s requires a target C and C++ toolchain; set both CC and CXX (and INFRARED_CMAKE_TOOLCHAIN_FILE for CMake projects)",
			target,
		)
	}
	return cc, cxx, nil
}

func buildTargetRuntime(target buildTarget) (string, string, error) {
	if target.IsHost() {
		executable, err := os.Executable()
		if err != nil {
			return "", "", fmt.Errorf("locate current Infrared runtime: %w", err)
		}
		absolute, err := filepath.Abs(executable)
		return absolute, "", err
	}

	sourceRoot, err := findInfraredSourceRoot()
	if err != nil {
		return "", "", err
	}
	cc, cxx, err := targetCompilerEnvironment(target)
	if err != nil {
		return "", "", err
	}
	goBinary, err := exec.LookPath("go")
	if err != nil {
		return "", "", fmt.Errorf("cross-building the Infrared runtime requires Go in PATH or an explicit --runtime")
	}
	temporary, err := os.MkdirTemp("", "infrared-target-runtime-*")
	if err != nil {
		return "", "", err
	}
	outputName := "infrared"
	if target.OS == "windows" {
		outputName += ".exe"
	}
	outputPath := filepath.Join(temporary, outputName)

	buildArguments := []string{"build", "-trimpath"}
	if target.OS == "linux" {
		buildArguments = append(buildArguments, "-tags", "goffi_cgo_dl")
	}
	buildArguments = append(buildArguments, "-o", outputPath, ".")
	command := exec.Command(goBinary, buildArguments...)
	command.Dir = sourceRoot
	environment := os.Environ()
	environment = setEnvironmentValue(environment, "GOOS", target.OS)
	environment = setEnvironmentValue(environment, "GOARCH", target.Arch)
	environment = setEnvironmentValue(environment, "CGO_ENABLED", "1")
	environment = setEnvironmentValue(environment, "CC", cc)
	environment = setEnvironmentValue(environment, "CXX", cxx)
	if target.OS == "darwin" {
		environment = setEnvironmentValue(environment, "CGO_LDFLAGS_ALLOW", "-Wl,-rpath,@loader_path")
	}
	command.Env = environment
	if output, err := command.CombinedOutput(); err != nil {
		_ = os.RemoveAll(temporary)
		return "", "", fmt.Errorf("build Infrared runtime for %s: %w\n%s", target, err, strings.TrimSpace(string(output)))
	}
	return outputPath, temporary, nil
}

func setEnvironmentValue(environment []string, name, value string) []string {
	prefix := name + "="
	result := make([]string, 0, len(environment)+1)
	for _, entry := range environment {
		if !strings.HasPrefix(entry, prefix) {
			result = append(result, entry)
		}
	}
	return append(result, prefix+value)
}

func findTargetSkiaLibrary(sourceRoot, runtimePath string, target buildTarget) (string, error) {
	if target.OS == "android" || target.OS == "freebsd" {
		return "", nil
	}
	if configured := strings.TrimSpace(os.Getenv("INFRARED_SKIASHARP_LIB")); configured != "" {
		info, err := os.Stat(configured)
		if err != nil {
			return "", fmt.Errorf("inspect INFRARED_SKIASHARP_LIB: %w", err)
		}
		if info.IsDir() {
			configured = filepath.Join(configured, targetSkiaLibraryName(target))
		}
		if _, err := os.Stat(configured); err != nil {
			return "", fmt.Errorf("SkiaSharp library for %s: %w", target, err)
		}
		return configured, nil
	}
	if runtimePath != "" {
		sibling := filepath.Join(filepath.Dir(runtimePath), targetSkiaLibraryName(target))
		if _, err := os.Stat(sibling); err == nil {
			return sibling, nil
		}
	}
	goBinary, err := exec.LookPath("go")
	if err != nil {
		return "", fmt.Errorf("locate SkiaSharp for %s: install Go or set INFRARED_SKIASHARP_LIB", target)
	}
	command := exec.Command(goBinary, "list", "-m", "-f", "{{.Dir}}", "github.com/hoonfeng/goskia")
	command.Dir = sourceRoot
	moduleDirectory, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("locate goskia module: %w", err)
	}
	platformDirectory := target.OS + "_" + target.Arch
	libraryPath := filepath.Join(strings.TrimSpace(string(moduleDirectory)), "skia", "lib", platformDirectory, targetSkiaLibraryName(target))
	if _, err := os.Stat(libraryPath); err != nil {
		return "", fmt.Errorf("SkiaSharp runtime for %s is not available at %s; set INFRARED_SKIASHARP_LIB to a matching library", target, libraryPath)
	}
	return libraryPath, nil
}

func targetSkiaLibraryName(target buildTarget) string {
	switch target.OS {
	case "windows":
		return "libSkiaSharp.dll"
	case "darwin":
		return "libSkiaSharp.dylib"
	default:
		return "libSkiaSharp.so"
	}
}

func findMoltenVKLibrary(runtimePath string) (string, error) {
	if configured := strings.TrimSpace(os.Getenv("INFRARED_MOLTENVK_LIB")); configured != "" {
		if info, err := os.Stat(configured); err == nil && !info.IsDir() {
			return configured, nil
		}
		return "", fmt.Errorf("INFRARED_MOLTENVK_LIB does not point to a MoltenVK library: %s", configured)
	}
	if runtimePath != "" {
		sibling := filepath.Join(filepath.Dir(runtimePath), "libMoltenVK.dylib")
		if _, err := os.Stat(sibling); err == nil {
			return sibling, nil
		}
	}
	if runtime.GOOS == "darwin" {
		if brew, err := exec.LookPath("brew"); err == nil {
			command := exec.Command(brew, "--prefix", "molten-vk")
			if prefix, err := command.Output(); err == nil {
				candidate := filepath.Join(strings.TrimSpace(string(prefix)), "lib", "libMoltenVK.dylib")
				if _, err := os.Stat(candidate); err == nil {
					return candidate, nil
				}
			}
		}
	}
	return "", fmt.Errorf("macOS bundles need libMoltenVK.dylib; set INFRARED_MOLTENVK_LIB to its path")
}

func copyTargetRuntimeLibraries(outputPath, runtimePath, sourceRoot string, target buildTarget) (bool, error) {
	libraryPath, err := findTargetSkiaLibrary(sourceRoot, runtimePath, target)
	if err != nil {
		return false, err
	}
	if libraryPath == "" && target.OS != "android" && target.OS != "freebsd" {
		return false, fmt.Errorf("the target SkiaSharp library was not found for %s", target)
	}
	outputDirectory := filepath.Dir(outputPath)
	if libraryPath != "" {
		libraryName := filepath.Base(libraryPath)
		if err := copyFile(libraryPath, filepath.Join(outputDirectory, libraryName)); err != nil {
			return false, fmt.Errorf("stage SkiaSharp for %s: %w", target, err)
		}
		if target.OS == "linux" || target.OS == "freebsd" {
			sharedObject, err := elf.Open(libraryPath)
			if err != nil {
				return false, fmt.Errorf("inspect target SkiaSharp ELF: %w", err)
			}
			names, sonameErr := sharedObject.DynString(elf.DT_SONAME)
			_ = sharedObject.Close()
			if sonameErr == nil && len(names) > 0 && names[0] != libraryName {
				if err := copyFile(libraryPath, filepath.Join(outputDirectory, names[0])); err != nil {
					return false, fmt.Errorf("stage SkiaSharp SONAME %s: %w", names[0], err)
				}
			}
		}
	}
	if target.OS == "darwin" {
		moltenVK, err := findMoltenVKLibrary(runtimePath)
		if err != nil {
			return false, err
		}
		if err := copyFile(moltenVK, filepath.Join(outputDirectory, "libMoltenVK.dylib")); err != nil {
			return false, fmt.Errorf("stage MoltenVK: %w", err)
		}
	}
	return libraryPath != "", nil
}

func copyFile(source, destination string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	info, err := input.Stat()
	if err != nil {
		return err
	}
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(output, input)
	closeErr := output.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func validateTargetRuntime(runtimePath string, target buildTarget) error {
	switch target.OS {
	case "linux", "android", "freebsd":
		file, err := elf.Open(runtimePath)
		if err != nil {
			return fmt.Errorf("runtime %q is not a valid ELF executable for %s: %w", runtimePath, target, err)
		}
		defer file.Close()
		if file.Class != elf.ELFCLASS64 {
			return fmt.Errorf("runtime %q has an unsupported ELF class for %s", runtimePath, target)
		}
		expected := elf.EM_X86_64
		if target.Arch == "arm64" {
			expected = elf.EM_AARCH64
		}
		if file.Machine != expected {
			return fmt.Errorf("runtime %q has ELF machine %s, expected %s for %s", runtimePath, file.Machine, expected, target)
		}
	case "windows":
		file, err := pe.Open(runtimePath)
		if err != nil {
			return fmt.Errorf("runtime %q is not a valid Windows executable for %s: %w", runtimePath, target, err)
		}
		defer file.Close()
		expected := uint16(pe.IMAGE_FILE_MACHINE_AMD64)
		if target.Arch == "arm64" {
			expected = pe.IMAGE_FILE_MACHINE_ARM64
		}
		if file.Machine != expected {
			return fmt.Errorf("runtime %q has PE machine 0x%x, expected 0x%x for %s", runtimePath, file.Machine, expected, target)
		}
	case "darwin":
		if file, err := macho.OpenFat(runtimePath); err == nil {
			defer file.Close()
			expected := macho.CpuAmd64
			if target.Arch == "arm64" {
				expected = macho.CpuArm64
			}
			for _, architecture := range file.Arches {
				if architecture.Cpu == expected {
					return nil
				}
			}
			return fmt.Errorf("runtime %q does not contain the %s Mach-O architecture", runtimePath, target.Arch)
		}
		file, err := macho.Open(runtimePath)
		if err != nil {
			return fmt.Errorf("runtime %q is not a valid Mach-O executable for %s: %w", runtimePath, target, err)
		}
		defer file.Close()
		expected := macho.CpuAmd64
		if target.Arch == "arm64" {
			expected = macho.CpuArm64
		}
		if file.Cpu != expected {
			return fmt.Errorf("runtime %q has Mach-O architecture %s, expected %s for %s", runtimePath, file.Cpu, expected, target)
		}
	default:
		return fmt.Errorf("runtime validation is not implemented for %s", target)
	}
	return nil
}

func buildCommand(args []string) error {
	flags := flag.NewFlagSet("build", flag.ContinueOnError)
	targetName := flags.String("target", "host", "Target platform: linux/amd64, linux/arm64, windows/amd64, windows/arm64, macos/amd64, macos/arm64, freebsd/amd64, freebsd/arm64, android/arm64")
	outputPath := flags.String("output", "", "Output executable path")
	assetDirectory := flags.String("assets", "", "Directory of files to embed")
	nativeArchivePath := flags.String("native", "", "Precompiled native object archive (Linux amd64 only)")
	runtimePath := flags.String("runtime", "", "Prebuilt Infrared runtime for the target platform")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() > 1 {
		return fmt.Errorf("usage: infrared build [--target os/arch] [--output path] [--assets dir] [--runtime path] [script.luau]")
	}

	target, err := parseBuildTarget(*targetName)
	if err != nil {
		return err
	}
	root, err := project.FindRoot(".")
	if err != nil {
		return err
	}
	config, err := project.LoadOrDefault(root)
	if err != nil {
		return err
	}
	entryPath := filepath.Join(root, config.Project.Entry)
	if flags.NArg() == 1 {
		entryPath = flags.Arg(0)
	}
	entryPath, err = filepath.Abs(entryPath)
	if err != nil {
		return err
	}
	if *outputPath == "" {
		*outputPath, err = defaultExecutablePathForTarget(entryPath, target)
		if err != nil {
			return err
		}
	}

	if !target.IsHost() {
		cc, cxx, toolchainErr := targetCompilerEnvironment(target)
		if toolchainErr == nil {
			_ = os.Setenv("CC", cc)
			_ = os.Setenv("CXX", cxx)
		} else if *runtimePath == "" {
			return toolchainErr
		}
		if target.OS == "android" && strings.TrimSpace(os.Getenv("INFRARED_CMAKE_TOOLCHAIN_FILE")) == "" &&
			strings.TrimSpace(os.Getenv("CMAKE_TOOLCHAIN_FILE")) == "" {
			if ndkRoot := androidNDKRoot(); ndkRoot != "" {
				toolchain := filepath.Join(ndkRoot, "build", "cmake", "android.toolchain.cmake")
				if _, statErr := os.Stat(toolchain); statErr == nil {
					_ = os.Setenv("INFRARED_CMAKE_TOOLCHAIN_FILE", toolchain)
				}
			}
		}
	}

	var targetRuntime, temporaryDirectory string
	if *runtimePath != "" {
		targetRuntime, err = filepath.Abs(*runtimePath)
		if err != nil {
			return err
		}
		if info, statErr := os.Stat(targetRuntime); statErr != nil || info.IsDir() {
			return fmt.Errorf("target runtime %q is not a file", targetRuntime)
		}
	} else {
		targetRuntime, temporaryDirectory, err = buildTargetRuntime(target)
		if err != nil {
			return err
		}
	}
	if temporaryDirectory != "" {
		defer os.RemoveAll(temporaryDirectory)
	}
	if err := validateTargetRuntime(targetRuntime, target); err != nil {
		return err
	}

	sourceRoot, _ := findInfraredSourceRoot()
	if !target.IsHost() && *runtimePath == "" {
		// buildTargetRuntime already requires the local source checkout.
		if sourceRoot == "" {
			return fmt.Errorf("could not locate the Infrared source checkout for %s", target)
		}
	}
	if *nativeArchivePath != "" && (target.OS != "linux" || target.Arch != "amd64") {
		return fmt.Errorf("--native currently supports only linux/amd64 because Infrared's in-process object linker handles ELF x86-64 relocations")
	}
	if err := buildBundleForTarget(entryPath, *outputPath, *assetDirectory, *nativeArchivePath, target, targetRuntime, sourceRoot); err != nil {
		return err
	}
	return nil
}

func defaultExecutablePathForTarget(scriptPath string, target buildTarget) (string, error) {
	absolute, err := filepath.Abs(scriptPath)
	if err != nil {
		return "", err
	}
	name := strings.TrimSuffix(filepath.Base(absolute), filepath.Ext(absolute))
	if name == "" || name == "." {
		return "", fmt.Errorf("cannot derive an executable name from %q", scriptPath)
	}
	directory := filepath.Join(filepath.Dir(absolute), "dist")
	if !target.IsHost() {
		directory = filepath.Join(directory, strings.ReplaceAll(target.String(), "/", "-"))
	}
	return filepath.Join(directory, target.ExecutableName(name)), nil
}

func buildBundleForTarget(scriptPath, outputPath, assetDirectory, nativeArchivePath string, target buildTarget, targetRuntime, sourceRoot string) error {
	scriptAbs, err := filepath.Abs(scriptPath)
	if err != nil {
		return err
	}
	prepared, err := prepareProjectForTarget(scriptAbs, target)
	if err != nil {
		return fmt.Errorf("prepare Infrared project for %s: %w", target, err)
	}
	source, err := os.ReadFile(scriptAbs)
	if err != nil {
		return fmt.Errorf("read Luau source: %w", err)
	}
	bytecode, err := compileRuntimeScriptWithNativeArtifacts(string(source), prepared.Artifacts)
	if err != nil {
		return fmt.Errorf("compile Luau source: %w", err)
	}
	assets, err := bundle.CollectAssets(assetDirectory)
	if err != nil {
		return err
	}
	var nativeCode []byte
	if nativeArchivePath != "" {
		nativeCode, err = os.ReadFile(nativeArchivePath)
		if err != nil {
			return fmt.Errorf("read native-object archive: %w", err)
		}
		objects, decodeErr := linker.Decode(nativeCode)
		if decodeErr != nil {
			return decodeErr
		}
		image, linkErr := linker.Link(objects, linker.Options{})
		if linkErr != nil {
			return fmt.Errorf("validate native-object archive: %w", linkErr)
		}
		if closeErr := image.Close(); closeErr != nil {
			return fmt.Errorf("release linker validation image: %w", closeErr)
		}
	}
	for _, asset := range assets {
		if asset.Name == bundledModulesDirectory || strings.HasPrefix(asset.Name, bundledModulesDirectory+"/") ||
			asset.Name == bundledNativeDirectory || strings.HasPrefix(asset.Name, bundledNativeDirectory+"/") {
			return fmt.Errorf("asset path %q is reserved for bundled Infrared files", asset.Name)
		}
	}
	for alias, artifact := range prepared.Artifacts {
		nativePaths := append([]string{artifact.LibraryPath}, artifact.RuntimeLibraries...)
		seen := make(map[string]bool, len(nativePaths))
		for _, nativePath := range nativePaths {
			base := filepath.Base(nativePath)
			if seen[base] {
				continue
			}
			seen[base] = true
			data, err := os.ReadFile(nativePath)
			if err != nil {
				return fmt.Errorf("read built native library %s (%s): %w", alias, base, err)
			}
			assets = append(assets, bundle.Asset{Name: bundledNativeDirectory + "/" + alias + "/" + base, Data: data})
		}
	}
	modules, err := bundle.CollectLuauModules(prepared.Root)
	if err != nil {
		return err
	}
	entryRelative, err := filepath.Rel(prepared.Root, scriptAbs)
	if err != nil {
		return fmt.Errorf("resolve project entry point: %w", err)
	}
	assets = append(assets, bundle.Asset{
		Name: bundledModulesDirectory + "/.infrared-entry",
		Data: []byte(filepath.ToSlash(entryRelative)),
	})
	for _, module := range modules {
		if module.Name == ".infrared-entry" {
			return fmt.Errorf("source contains reserved file .infrared-entry")
		}
		if strings.HasSuffix(strings.ToLower(module.Name), ".lua") || strings.HasSuffix(strings.ToLower(module.Name), ".luau") {
			rewritten, err := nativebuild.RewriteImports(string(module.Data), prepared.Artifacts)
			if err != nil {
				return fmt.Errorf("transpile module %s: %w", module.Name, err)
			}
			module.Data = []byte(rewritten)
		}
		module.Name = bundledModulesDirectory + "/" + module.Name
		assets = append(assets, module)
	}

	runtimeAbs, err := filepath.Abs(targetRuntime)
	if err != nil {
		return err
	}
	outputAbs, err := filepath.Abs(outputPath)
	if err != nil {
		return err
	}
	if runtimeAbs == outputAbs {
		return fmt.Errorf("output path cannot overwrite the target Infrared runtime")
	}
	if outputInfo, statErr := os.Stat(outputAbs); statErr == nil {
		runtimeInfo, runtimeErr := os.Stat(runtimeAbs)
		if runtimeErr == nil && os.SameFile(runtimeInfo, outputInfo) {
			return fmt.Errorf("output path resolves to the target Infrared runtime")
		}
	} else if !os.IsNotExist(statErr) {
		return fmt.Errorf("inspect output path: %w", statErr)
	}

	temporaryDirectory, err := os.MkdirTemp("", "infrared-bundle-runtime-*")
	if err != nil {
		return fmt.Errorf("create temporary runtime bundle directory: %w", err)
	}
	defer os.RemoveAll(temporaryDirectory)
	embeddedRuntimePath := filepath.Join(temporaryDirectory, filepath.Base(runtimeAbs))
	if err := bundle.PackExecutable(runtimeAbs, embeddedRuntimePath, bundle.Input{
		NativeCode: nativeCode, Runtime: bytecode, Assets: assets,
	}); err != nil {
		return err
	}

	embeddedSkiaSharp := false
	if target.IsHost() && target.OS == "linux" && target.Arch == "amd64" {
		skiaLibraryPath, err := findSkiaSharpLibrary(runtimeAbs)
		if err != nil {
			return err
		}
		if err := bundle.PackSelfContainedLinux(outputAbs, embeddedRuntimePath, skiaLibraryPath); err != nil {
			return err
		}
		embeddedSkiaSharp = true
	} else {
		if err := bundle.PackExecutable(runtimeAbs, outputAbs, bundle.Input{
			NativeCode: nativeCode, Runtime: bytecode, Assets: assets,
		}); err != nil {
			return err
		}
		embeddedSkiaSharp, err = copyTargetRuntimeLibraries(outputAbs, runtimeAbs, sourceRoot, target)
		if err != nil {
			return err
		}
	}
	fmt.Printf("Built %s for %s (Luau bytecode: %d bytes, native archive: %d bytes, embedded files: %d, SkiaSharp staged: %t)\n",
		outputAbs, target, len(bytecode), len(nativeCode), len(assets), embeddedSkiaSharp)
	return nil
}
