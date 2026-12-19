package main

import (
	"errors"
	"fmt"
	"infrared/bundle"
	"infrared/libs"
	"infrared/linker"
	"infrared/modulefs"
	"infrared/network"
	"infrared/processor"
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
	if modules == nil {
		modules = os.DirFS(".")
	}
	modules = modulefs.OptimizeLuauModules(modules)
	registry := processor.NewRegistry()

	if err := processor.RegisterUserdata[*libs.FileWatcher](registry, v, "FileWatcher"); err != nil {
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

	if err := registry.Register("@infrared/ffi", libs.NewFFIModuleWithImage(v, nativeImage)); err != nil {
		return err
	}
	if err := registry.Register("@infrared/fs", &libs.FileSystem{}); err != nil {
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
	return scheduler.InstallWithEventPump(v.State(), libs.SdlLib().PumpEvents)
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
	moduleFS, err := fs.Sub(executable.Assets, bundledModulesDirectory)
	if err != nil {
		return fmt.Errorf("bundle module filesystem is missing: %w", err)
	}
	entryPoint, err := fs.ReadFile(moduleFS, ".infrared-entry")
	if err != nil {
		return fmt.Errorf("bundle entry point metadata is missing: %w", err)
	}

	v, err := vm.New()
	if err != nil {
		return err
	}
	defer v.Close()

	if err := v.Set("arg", args); err != nil {
		return err
	}
	if err := InstallRequireWithNativeImage(v, moduleFS, libs.HidePath(executable.Assets, bundledModulesDirectory), nativeImage); err != nil {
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
	source, err := os.ReadFile(scriptAbs)
	if err != nil {
		return fmt.Errorf("read Luau source: %w", err)
	}
	bytecode, err := compileRuntimeScript(string(source))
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
		if asset.Name == bundledModulesDirectory || strings.HasPrefix(asset.Name, bundledModulesDirectory+"/") {
			return fmt.Errorf("asset path %q is reserved for bundled Luau modules", asset.Name)
		}
	}

	moduleRoot := filepath.Dir(scriptAbs)
	modules, err := bundle.CollectLuauModules(moduleRoot)
	if err != nil {
		return err
	}
	entryName := filepath.Base(scriptAbs)
	assets = append(assets, bundle.Asset{
		Name: bundledModulesDirectory + "/.infrared-entry",
		Data: []byte(filepath.ToSlash(entryName)),
	})
	for _, module := range modules {
		if module.Name == ".infrared-entry" {
			return fmt.Errorf("source contains reserved file .infrared-entry")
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
		panic("usage: infrared <script.luau> [args...] | infrared --compile <script.luau> [output.luauc] | infrared --run-bytecode <script.luauc> | infrared --link-native <output.irn> <object.o>... | infrared --bundle <script.luau> <output-executable> [asset-directory] [--native archive.irn] | infrared --run-bundle <executable>")
	}

	switch os.Args[1] {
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
		bytecode, err := compileRuntimeScript(string(code))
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

	v, err := vm.New()
	if err != nil {
		panic(err)
	}
	defer v.Close()

	if err := InstallRequireWithFileSystem(v, moduleFS, nil); err != nil {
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
