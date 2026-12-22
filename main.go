package main

import (
	"errors"
	"fmt"
	"infrared/bundle"
	"infrared/ember"
	"infrared/libs"
	"infrared/linker"
	"infrared/modulefs"
	"infrared/nativebuild"
	"infrared/network"
	"infrared/processor"
	"infrared/project"
	"infrared/runtimeinfo"
	"infrared/scheduler"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Leoj030/go-luau/luau"
	"github.com/Leoj030/go-luau/vm"
)

const bundledModulesDirectory = "__infrared_modules"
const bundledNativeDirectory = "__infrared_native"

func InstallRequire(v *vm.VM) error {
	return InstallRequireWithFileSystem(v, os.DirFS("."), nil)
}

func InstallRequireWithAssets(v *vm.VM, assets fs.FS) error {
	return InstallRequireWithFileSystem(v, assets, assets)
}

func InstallRequireWithFileSystem(v *vm.VM, modules fs.FS, assets fs.FS) error {
	return InstallRequireWithNativeImage(v, modules, assets, nil)
}

func InstallRequireWithNativeImage(v *vm.VM, modules fs.FS, assets fs.FS, nativeImage *linker.Image) error {
	return InstallRequireWithNativeLibraries(v, modules, assets, nativeImage, nil)
}

func InstallRequireWithNativeLibraries(v *vm.VM, modules fs.FS, assets fs.FS, nativeImage *linker.Image, nativeLibraries map[string]string) error {
	return InstallRequireWithNativeArtifacts(v, modules, assets, nativeImage, nativeLibraries, nil)
}

func InstallRequireWithNativeArtifacts(v *vm.VM, modules fs.FS, assets fs.FS, nativeImage *linker.Image, nativeLibraries map[string]string, artifacts map[string]nativebuild.Artifact) error {
	return InstallRequireWithNativeArtifactsAndArgs(v, modules, assets, nativeImage, nativeLibraries, artifacts, os.Args[1:])
}

func InstallRequireWithNativeArtifactsAndArgs(v *vm.VM, modules fs.FS, assets fs.FS, nativeImage *linker.Image, nativeLibraries map[string]string, artifacts map[string]nativebuild.Artifact, args []string) error {
	if modules == nil {
		modules = os.DirFS(".")
	}
	modules = nativebuild.RewriteFileSystem(modules, artifacts)
	modules = modulefs.OptimizeLuauModules(modules)
	registry := processor.NewRegistry()

	if err := processor.RegisterUserdata[*libs.FileWatcher](registry, v, "FileWatcher"); err != nil {
		return err
	}
	if err := processor.RegisterUserdata[*libs.Process](registry, v, "Process"); err != nil {
		return err
	}
	if err := processor.RegisterUserdata[*libs.SerialPort](registry, v, "SerialPort"); err != nil {
		return err
	}
	if err := processor.RegisterUserdata[*libs.SDLWindow](registry, v, "SDLWindow"); err != nil {
		return err
	}
	if err := processor.RegisterUserdata[*libs.SDLRenderer](registry, v, "SDLRenderer"); err != nil {
		return err
	}
	if err := processor.RegisterUserdata[*libs.AudioEngine](registry, v, "AudioEngine"); err != nil {
		return err
	}
	if err := processor.RegisterUserdata[*libs.AudioSound](registry, v, "AudioSound"); err != nil {
		return err
	}
	if err := processor.RegisterUserdata[*network.WebSocket](registry, v, "WebSocket"); err != nil {
		return err
	}
	if err := processor.RegisterUserdata[*libs.SkiaCanvas](registry, v, "SkiaCanvas"); err != nil {
		return err
	}
	if err := processor.RegisterUserdata[*libs.SkiaImage](registry, v, "SkiaImage"); err != nil {
		return err
	}
	if err := processor.RegisterUserdata[*libs.SkiaImageFilter](registry, v, "SkiaImageFilter"); err != nil {
		return err
	}
	if err := processor.RegisterUserdata[*libs.SkiaColorFilter](registry, v, "SkiaColorFilter"); err != nil {
		return err
	}
	if err := processor.RegisterUserdata[*libs.SkiaPath](registry, v, "SkiaPath"); err != nil {
		return err
	}
	if err := processor.RegisterUserdata[*libs.VulkanInstance](registry, v, "VulkanInstance"); err != nil {
		return err
	}
	if err := processor.RegisterUserdata[*libs.VulkanPhysicalDevice](registry, v, "VulkanPhysicalDevice"); err != nil {
		return err
	}
	if err := processor.RegisterUserdata[*libs.VulkanDevice](registry, v, "VulkanDevice"); err != nil {
		return err
	}
	if err := processor.RegisterUserdata[*libs.VulkanQueue](registry, v, "VulkanQueue"); err != nil {
		return err
	}
	if err := processor.RegisterUserdata[*libs.VulkanBuffer](registry, v, "VulkanBuffer"); err != nil {
		return err
	}
	if err := processor.RegisterUserdata[*libs.VulkanCommandPool](registry, v, "VulkanCommandPool"); err != nil {
		return err
	}
	if err := processor.RegisterUserdata[*libs.VulkanCommandBuffer](registry, v, "VulkanCommandBuffer"); err != nil {
		return err
	}
	if err := processor.RegisterUserdata[*libs.VulkanFence](registry, v, "VulkanFence"); err != nil {
		return err
	}

	if err := registry.Register("@infrared/ffi", libs.NewFFIModuleWithNativeLibraries(v, nativeImage, nativeLibraries)); err != nil {
		return err
	}
	if err := registry.Register("@infrared/fs", &libs.FileSystem{}); err != nil {
		return err
	}
	if err := registry.Register("@infrared/terminal", libs.NewTerminal(args)); err != nil {
		return err
	}
	if err := registry.Register("@infrared/process", libs.NewProcessLibrary()); err != nil {
		return err
	}
	if err := registry.Register("@infrared/serial", libs.NewSerialLibrary()); err != nil {
		return err
	}
	if err := registry.Register("@infrared/crypto", libs.NewCryptoLibrary()); err != nil {
		return err
	}
	if err := registry.Register("@infrared/net", network.NewClient()); err != nil {
		return err
	}
	if err := registry.Register("@infrared/audio", libs.NewAudioLibrary(assets)); err != nil {
		return err
	}
	if err := registry.Register("@infrared/sdl", libs.SdlLib()); err != nil {
		return err
	}
	if err := registry.Register("@infrared/vulkan", libs.VulkanLib()); err != nil {
		return err
	}
	if err := registry.Register("@infrared/luau", &libs.Luau{}); err != nil {
		return err
	}
	if err := registry.Register("@infrared/embed", &libs.EmbeddedFiles{FS: assets}); err != nil {
		return err
	}
	if err := registry.Register("@infrared/skia", &libs.Skia{}); err != nil {
		return err
	}

	if err := registry.InstallWithRequire(v, modules); err != nil {
		return err
	}
	if err := scheduler.InstallWithEventPump(v.State(), libs.SdlLib().PumpEvents); err != nil {
		return err
	}
	return runtimeinfo.Install(v, os.Getenv("INFRARED_VERSION"))
}

func runSandboxedBytecode(state *luau.State, bytecode []byte, chunkName string) error {
	thread, err := state.NewThread()
	if err != nil {
		return err
	}
	defer thread.Close()

	thread.SandboxThread()
	if err := thread.Load(bytecode, chunkName); err != nil {
		return err
	}
	_, done, err := thread.ResumeN(0)
	if err != nil {
		return err
	}
	if !done {
		return fmt.Errorf("script %q yielded outside the task scheduler", chunkName)
	}
	return nil
}

func compileRuntimeScript(source string) ([]byte, error) {
	return compileRuntimeScriptWithNativeArtifacts(source, nil)
}

func compileRuntimeScriptWithNativeArtifacts(source string, artifacts map[string]nativebuild.Artifact) ([]byte, error) {
	if len(artifacts) > 0 {
		var err error
		source, err = nativebuild.RewriteImports(source, artifacts)
		if err != nil {
			return nil, err
		}
	}
	transpiled, err := libs.TranspileFFI(source)
	if err != nil {
		return nil, err
	}
	wrapped := scheduler.WrapSource(transpiled)
	bytecode, err := luau.Compile("--!optimize 2\n" + wrapped)
	if err != nil {
		return nil, fmt.Errorf("compile scheduled Luau: %w", err)
	}
	return bytecode, nil
}

type projectBuild struct {
	Root      string
	Config    *project.Config
	Artifacts map[string]nativebuild.Artifact
}

func prepareProject(scriptPath string) (*projectBuild, error) {
	root, err := project.FindRoot(scriptPath)
	if err != nil {
		return nil, err
	}
	config, err := project.LoadOrDefault(root)
	if err != nil {
		return nil, err
	}
	if _, err := ember.InstallIfNeeded(root); err != nil {
		return nil, err
	}
	imports, err := nativebuild.DiscoverImports(root)
	if err != nil {
		return nil, err
	}
	artifacts, err := nativebuild.NewBuilder(root, config).BuildImports(imports)
	if err != nil {
		return nil, err
	}
	return &projectBuild{Root: root, Config: config, Artifacts: artifacts}, nil
}

func runBundle(path string, args []string) error {
	return runExportedExecutable(path, args)
}

func runBundledExecutable(executable *bundle.Executable, args []string) error {
	if executable == nil {
		return fmt.Errorf("nil bundle executable")
	}
	var nativeImage *linker.Image
	if len(executable.NativeCode) != 0 {
		var err error
		nativeImage, err = linker.LinkArchive(executable.NativeCode, linker.Options{})
		if err != nil {
			return fmt.Errorf("link bundled native objects: %w", err)
		}
		defer nativeImage.Close()
	}

	if executable.Assets == nil {
		return fmt.Errorf("bundle has no embedded module filesystem")
	}
	nativeLibraries, cleanupNative, err := extractBundledNativeLibraries(executable.Assets)
	if err != nil {
		return err
	}
	defer cleanupNative()
	moduleFS, err := fs.Sub(executable.Assets, bundledModulesDirectory)
	if err != nil {
		return fmt.Errorf("bundle module filesystem is missing: %w", err)
	}
	entryPoint, err := fs.ReadFile(moduleFS, ".infrared-entry")
	if err != nil {
		return fmt.Errorf("bundle entry point metadata is missing: %w", err)
	}

	v, err := vm.New(vm.WithNativeCodeGen(true))
	if err != nil {
		return err
	}
	defer v.Close()

	if err := v.Set("arg", args); err != nil {
		return err
	}
	if err := InstallRequireWithNativeArtifactsAndArgs(v, moduleFS, libs.HidePath(executable.Assets, bundledModulesDirectory), nativeImage, nativeLibraries, nil, args); err != nil {
		return err
	}

	v.Sandbox()
	return runSandboxedBytecode(v.State(), executable.Runtime, "@"+string(entryPoint))
}

func buildBundle(scriptPath, outputPath, assetDirectory, nativeArchivePath string) error {
	scriptAbs, err := filepath.Abs(scriptPath)
	if err != nil {
		return err
	}
	prepared, err := prepareProject(scriptAbs)
	if err != nil {
		return fmt.Errorf("prepare Infrared project: %w", err)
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
			assets = append(assets, bundle.Asset{
				Name: bundledNativeDirectory + "/" + alias + "/" + base,
				Data: data,
			})
		}
	}

	moduleRoot := prepared.Root
	modules, err := bundle.CollectLuauModules(moduleRoot)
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
	hostExecutable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate Infrared runtime executable: %w", err)
	}
	hostPath, err := filepath.Abs(hostExecutable)
	if err != nil {
		return err
	}
	outputAbs, err := filepath.Abs(outputPath)
	if err != nil {
		return err
	}
	if hostPath == outputAbs {
		return fmt.Errorf("output path cannot overwrite the running Infrared executable")
	}
	if outputInfo, statErr := os.Stat(outputAbs); statErr == nil {
		hostInfo, hostErr := os.Stat(hostPath)
		if hostErr == nil && os.SameFile(hostInfo, outputInfo) {
			return fmt.Errorf("output path resolves to the running Infrared executable")
		}
	} else if !os.IsNotExist(statErr) {
		return fmt.Errorf("inspect output path: %w", statErr)
	}

	temporaryDirectory, err := os.MkdirTemp("", "infrared-bundle-runtime-*")
	if err != nil {
		return fmt.Errorf("create temporary runtime bundle directory: %w", err)
	}
	defer os.RemoveAll(temporaryDirectory)

	embeddedRuntimePath := filepath.Join(temporaryDirectory, "infrared-runtime")
	if err := bundle.PackExecutable(hostExecutable, embeddedRuntimePath, bundle.Input{
		NativeCode: nativeCode,
		Runtime:    bytecode,
		Assets:     assets,
	}); err != nil {
		return err
	}

	embeddedSkiaSharp := false
	if runtime.GOOS == "linux" && runtime.GOARCH == "amd64" {
		skiaLibraryPath, err := findSkiaSharpLibrary(hostPath)
		if err != nil {
			return err
		}
		if err := bundle.PackSelfContainedLinux(outputAbs, embeddedRuntimePath, skiaLibraryPath); err != nil {
			return err
		}
		embeddedSkiaSharp = true
	} else {
		if err := bundle.PackExecutable(hostExecutable, outputPath, bundle.Input{
			NativeCode: nativeCode,
			Runtime:    bytecode,
			Assets:     assets,
		}); err != nil {
			return err
		}
	}

	fmt.Printf("Built %s (Luau bytecode: %d bytes, native archive: %d bytes, embedded files: %d, embedded SkiaSharp: %t)\n",
		outputPath, len(bytecode), len(nativeCode), len(assets), embeddedSkiaSharp)
	return nil
}

func buildNativeArchive(outputPath string, objectPaths []string) error {
	if outputPath == "" || len(objectPaths) == 0 {
		return fmt.Errorf("usage: infrared --link-native <output.irn> <object.o>...")
	}

	objects := make([]linker.Object, 0, len(objectPaths))
	for _, objectPath := range objectPaths {
		data, err := os.ReadFile(objectPath)
		if err != nil {
			return fmt.Errorf("read native object %q: %w", objectPath, err)
		}
		objects = append(objects, linker.Object{
			Name: filepath.Base(objectPath),
			Data: data,
		})
	}

	archive, err := linker.Encode(objects)
	if err != nil {
		return err
	}
	decoded, err := linker.Decode(archive)
	if err != nil {
		return err
	}
	image, err := linker.Link(decoded, linker.Options{})
	if err != nil {
		return fmt.Errorf("link native objects: %w", err)
	}
	if err := image.Close(); err != nil {
		return fmt.Errorf("release validation image: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(outputPath), 0755); err != nil {
		return fmt.Errorf("create native archive directory: %w", err)
	}
	if err := os.WriteFile(outputPath, archive, 0644); err != nil {
		return fmt.Errorf("write native archive: %w", err)
	}
	fmt.Printf("Wrote %s (%d objects, %d bytes)\n", outputPath, len(objects), len(archive))
	return nil
}

func defaultExecutablePath(scriptPath string) (string, error) {
	absolute, err := filepath.Abs(scriptPath)
	if err != nil {
		return "", err
	}
	name := strings.TrimSuffix(filepath.Base(absolute), filepath.Ext(absolute))
	if name == "" || name == "." {
		return "", fmt.Errorf("cannot derive an executable name from %q", scriptPath)
	}
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(filepath.Dir(absolute), "dist", name), nil
}

func runExportedExecutable(path string, args []string) error {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	command := exec.Command(absolute, args...)
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("run exported executable %q: %w", absolute, err)
	}
	return nil
}

func runSourceAsExecutable(scriptPath string, args []string) error {
	outputPath, err := defaultExecutablePath(scriptPath)
	if err != nil {
		return err
	}
	if err := buildBundle(scriptPath, outputPath, "", ""); err != nil {
		return fmt.Errorf("export Luau application: %w", err)
	}
	fmt.Printf("Launching exported application: %s\n", outputPath)
	return runExportedExecutable(outputPath, args)
}

func scriptFileSystem(inputPath string, bytecode bool) (fs.FS, string, error) {
	absolute, err := filepath.Abs(inputPath)
	if err != nil {
		return nil, "", err
	}
	entryName := filepath.Base(absolute)
	if bytecode && strings.HasSuffix(entryName, ".luauc") {
		entryName = strings.TrimSuffix(entryName, ".luauc")
	}
	if entryName == "" || entryName == "." || entryName == string(filepath.Separator) {
		return nil, "", fmt.Errorf("invalid script path %q", inputPath)
	}
	return os.DirFS(filepath.Dir(absolute)), filepath.ToSlash(entryName), nil
}

func main() {
	runtime.LockOSThread()

	if executablePath, err := os.Executable(); err == nil {
		if embedded, openErr := bundle.Open(executablePath); openErr == nil {
			runErr := runBundledExecutable(embedded, os.Args[1:])
			closeErr := embedded.Close()
			if runErr != nil {
				panic(runErr)
			}
			if closeErr != nil {
				panic(closeErr)
			}
			return
		}
	}

	if len(os.Args) < 2 {
		panic("usage: infrared <script.luau> [args...] | infrared build [--target os/arch] [script.luau] | infrared --compile <script.luau> [output.luauc] | infrared --run-bytecode <script.luauc> | infrared --link-native <output.irn> <object.o>... | infrared --bundle <script.luau> <output-executable> [asset-directory] [--native archive.irn] | infrared --run-bundle <executable>")
	}

	switch os.Args[1] {
	case "build":
		if err := buildCommand(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "infrared build:", err)
			os.Exit(1)
		}
		return

	case "init":
		root := "."
		if len(os.Args) > 2 {
			root = os.Args[2]
		}
		name := ""
		if len(os.Args) > 3 {
			name = os.Args[3]
		}
		if err := project.Init(root, name); err != nil {
			panic(err)
		}
		fmt.Printf("Initialized Infrared project in %s\n", root)
		return

	case "install", "add", "remove", "update", "list", "tree", "search", "info":
		root, err := project.FindRoot(".")
		if err != nil {
			panic(err)
		}
		args := append([]string(nil), os.Args[2:]...)
		switch os.Args[1] {
		case "update":
			args = append([]string{"install", "--refresh"}, args...)
		case "list":
			args = append([]string{"tree"}, args...)
		default:
			args = append([]string{os.Args[1]}, args...)
		}
		if err := ember.Run(root, args...); err != nil {
			panic(err)
		}
		return

	case "--link-native":
		if len(os.Args) < 4 {
			panic("usage: infrared --link-native <output.irn> <object.o>...")
		}
		if err := buildNativeArchive(os.Args[2], os.Args[3:]); err != nil {
			panic(err)
		}
		return

	case "--bundle":
		if len(os.Args) < 4 {
			panic("usage: infrared --bundle <script.luau> <output-executable> [asset-directory] [--native archive.irn]")
		}
		assetDirectory := ""
		nativeArchivePath := ""
		for i := 4; i < len(os.Args); i++ {
			if os.Args[i] == "--native" {
				if i+1 >= len(os.Args) || nativeArchivePath != "" {
					panic("--native requires exactly one archive path")
				}
				nativeArchivePath = os.Args[i+1]
				i++
				continue
			}
			if assetDirectory != "" {
				panic("only one asset directory may be provided")
			}
			assetDirectory = os.Args[i]
		}
		if err := buildBundle(os.Args[2], os.Args[3], assetDirectory, nativeArchivePath); err != nil {
			panic(err)
		}
		return

	case "--run-bundle":
		if len(os.Args) < 3 {
			panic("usage: infrared --run-bundle <executable> [program-args...]")
		}
		if err := runBundle(os.Args[2], os.Args[3:]); err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				os.Exit(exitErr.ExitCode())
			}
			panic(err)
		}
		return
	}

	compileMode := os.Args[1] == "--compile"
	bytecodeMode := os.Args[1] == "--run-bytecode"
	inputPath := os.Args[1]
	if compileMode || bytecodeMode {
		if len(os.Args) < 3 {
			panic("usage: infrared --compile <script.luau> [output.luauc] | infrared --run-bytecode <script.luauc>")
		}
		inputPath = os.Args[2]
	}

	var code []byte
	var err error
	if compileMode || bytecodeMode {
		code, err = os.ReadFile(inputPath)
		if err != nil {
			panic(err)
		}
	}

	if compileMode {
		prepared, err := prepareProject(inputPath)
		if err != nil {
			panic(fmt.Errorf("prepare Infrared project: %w", err))
		}
		bytecode, err := compileRuntimeScriptWithNativeArtifacts(string(code), prepared.Artifacts)
		if err != nil {
			panic(err)
		}
		outputPath := inputPath + ".luauc"
		if len(os.Args) > 3 {
			outputPath = os.Args[3]
		}
		if err := os.WriteFile(outputPath, bytecode, 0644); err != nil {
			panic(err)
		}
		fmt.Printf("Wrote Luau VM bytecode to %s (%d bytes)\n", outputPath, len(bytecode))
		return
	}

	var prepared *projectBuild
	if bytecodeMode {
		prepared, err = prepareProject(inputPath)
		if err != nil {
			panic(fmt.Errorf("prepare Infrared project: %w", err))
		}
	}

	if !bytecodeMode {
		if err := runSourceAsExecutable(inputPath, os.Args[2:]); err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				os.Exit(exitErr.ExitCode())
			}
			panic(err)
		}
		return
	}

	moduleFS, chunkName, err := scriptFileSystem(inputPath, bytecodeMode)
	if err != nil {
		panic(err)
	}

	v, err := vm.New(vm.WithNativeCodeGen(true))
	if err != nil {
		panic(err)
	}
	defer v.Close()

	nativeLibraries := make(map[string]string, len(prepared.Artifacts))
	for alias, artifact := range prepared.Artifacts {
		nativeLibraries[alias] = artifact.LibraryPath
	}
	if err := InstallRequireWithNativeArtifactsAndArgs(v, moduleFS, nil, nil, nativeLibraries, prepared.Artifacts, os.Args[3:]); err != nil {
		panic(err)
	}
	v.Sandbox()

	bytecode := code
	if !bytecodeMode {
		bytecode, err = compileRuntimeScript(string(code))
		if err != nil {
			panic(err)
		}
	}

	if err := runSandboxedBytecode(v.State(), bytecode, "@"+chunkName); err != nil {
		panic(err)
	}
}

func extractBundledNativeLibraries(assets fs.FS) (map[string]string, func(), error) {
	libraries := make(map[string]string)
	root := bundledNativeDirectory
	var files []string
	err := fs.WalkDir(assets, root, func(path string, entry fs.DirEntry, walkErr error) error {
		if errors.Is(walkErr, fs.ErrNotExist) {
			return nil
		}
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, err
	}
	if len(files) == 0 {
		return libraries, func() {}, nil
	}
	directory, err := os.MkdirTemp("", "infrared-native-*")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { _ = os.RemoveAll(directory) }
	for _, name := range files {
		relative := strings.TrimPrefix(name, root+"/")
		parts := strings.Split(relative, "/")
		if len(parts) < 2 || parts[0] == "" {
			cleanup()
			return nil, nil, fmt.Errorf("invalid bundled native library path %q", name)
		}
		data, err := fs.ReadFile(assets, name)
		if err != nil {
			cleanup()
			return nil, nil, err
		}
		target := filepath.Join(directory, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			cleanup()
			return nil, nil, err
		}
		if err := os.WriteFile(target, data, 0o755); err != nil {
			cleanup()
			return nil, nil, err
		}
		libraries[parts[0]] = target
	}
	return libraries, cleanup, nil
}
