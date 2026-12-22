<div align="center">
  <img src="https://github.com/user-attachments/assets/ab316a38-d654-4f8d-9bbc-73e657e57cb3" width="180" alt="Infrared logo" />

  <h1>Infrared</h1>
  <p><strong>Luau, with room to build.</strong></p>

  [![Language](https://img.shields.io/badge/Language-Luau-blueviolet?style=flat-square)](https://luau.org/)
  [![License](https://img.shields.io/badge/License-MIT-white?style=flat-square)](LICENSE)
</div>

Infrared is a runtime for standalone Luau applications. It gives Luau scripts access to native C libraries, files, networking, audio, windows, drawing, and Vulkan resources. You write Luau, then build and run an application with the Infrared command line.

## Install

Prebuilt command-line releases are available for Windows, Linux, macOS, and FreeBSD. Android has an ARM64 Termux runtime and a debug-signed APK preview. iOS is distributed as an ARM64 static library for integration into a Swift app. You do not need Go to install a release.

**Windows PowerShell**

~~~powershell
irm https://raw.githubusercontent.com/quadigen/Infrared/main/install.ps1 | iex
~~~

**Linux and macOS**

~~~sh
curl -fsSL https://raw.githubusercontent.com/quadigen/Infrared/main/install.sh | sh
~~~

**Android with Termux (ARM64)**

~~~sh
curl -fsSL https://raw.githubusercontent.com/quadigen/Infrared/main/install.sh | sh
~~~

The installers verify the downloaded release archive with SHA-256 before installing it. They add the `infrared` command to your user PATH. Open a new terminal after installation.

See the [installation guide](docs/content/docs/install.mdx) for supported architectures, install locations, version selection, and prerequisites.

## Quick start

Create a project:

~~~sh
infrared init
~~~

This creates `infrared.toml`, `ember.toml`, `.gitignore`, and `src/main.luau`.

Put this in `src/main.luau`:

~~~lua
local fs = require("@infrared/fs")

fs.writeFile("hello.txt", "Hello from Infrared")
print(fs.readFile("hello.txt"))
~~~

Run it:

~~~sh
infrared src/main.luau
~~~

Infrared prepares project packages and native imports, compiles the Luau source to bytecode, creates a bundled executable in the entry script's `dist` directory, and launches it.

## Built-in libraries

Load libraries through Luau's `require()` function.

| Module | What it provides | Guide |
| --- | --- | --- |
| `@infrared/ffi` | Load native libraries and call their C functions. | [FFI](docs/content/docs/ffi.mdx) |
| `@infrared/fs` | Read and write files, manage directories, and watch for changes. | [File system](docs/content/docs/fs.mdx) |
| `@infrared/terminal` | Read CLI arguments and flags, manage environment and working directory, and control terminal input and output. | [Terminal](docs/content/docs/terminal.mdx) |
| `@infrared/process` | Start and manage child processes, pass input, and capture output. | [Processes](docs/content/docs/process.mdx) |
| `@infrared/serial` | Discover serial ports, configure connections, and exchange device data. | [Serial](docs/content/docs/serial.mdx) |
| `@infrared/crypto` | Hash data, generate secure randomness, encrypt with AES-GCM, and sign with Ed25519. | [Cryptography](docs/content/docs/crypto.mdx) |
| `@infrared/net` | Make HTTP requests and connect to WebSocket servers. | [Networking](docs/content/docs/net.mdx) |
| `@infrared/audio` | Load and play sounds through SDL3_mixer. | [Audio](docs/content/docs/audio.mdx) |
| `@infrared/embed` | Read files packaged with an application. | [Embedded files](docs/content/docs/embed.mdx) |
| `@infrared/luau` | Compile Luau source and create another VM. | [Luau](docs/content/docs/luau.mdx) |
| `@infrared/task` | Schedule coroutines with spawn, wait, defer, delay, and cancel. | [Task Scheduler](docs/content/docs/task.mdx) |
| `@infrared/sdl` | Create windows, draw frames, and handle input. | [SDL3](docs/content/docs/sdl3.mdx) |
| `@infrared/skia` | Draw shapes, paths, images, gradients, and text. | [Skia](docs/content/docs/skia.mdx) |
| `@infrared/vulkan` | Discover GPUs, manage buffers, and submit Vulkan commands. | [Vulkan](docs/content/docs/vulkan.mdx) |

Platform requirements and API limitations are documented on each library page. SDL3 and audio are unavailable in the Android and iOS previews; on FreeBSD they require the matching system shared libraries. SkiaSharp is not bundled for Android, iOS, or FreeBSD. Vulkan is a low-level subset rather than a complete renderer and is unavailable on iOS. The Android APK is an ARM64/API 29+ Luau runner preview. The iOS app preview runs Luau bytecode without JIT; runtime FFI and linked native objects are disabled because the header parser requires a Clang executable. FreeBSD supports the runtime and FFI on amd64 and ARM64.

## Native C and C++ libraries

Use `import()` in a Luau source file to declare a native build dependency. Infrared can clone a Git repository or use a local CMake project, build its shared library, parse its C headers, and load its supported functions through FFI.

~~~lua
local raylib = import("github.com/raysan5/raylib#6.2", {
    library = "raylib",
    build_target = "raylib",
    headers = {"raylib.h"},
    include_dirs = {"src"},
    cmake_args = {"-DBUILD_EXAMPLES=OFF"},
})

raylib.InitWindow(800, 600, "Hello from Infrared")
~~~

Header-only C libraries are supported too. Infrared generates a small C or C++ implementation file from the selected headers and builds it as a shared library:

~~~lua
local image = import("github.com/nothings/stb", {
    header_only = true,
    headers = {"stb_image.h"},
    include_dirs = {"."},
    defines = {"STB_IMAGE_IMPLEMENTATION"},
})
~~~

A header-only bridge can link to a previously imported native dependency with `link_libraries`. See the [projects and native imports guide](docs/content/docs/projects.mdx) for the full manifest, build options, caching, C++ notes, and examples. See the [FFI guide](docs/content/docs/ffi.mdx) for supported C declarations, pointers, structs, enums, and callbacks.

## Language extensions

Infrared rewrites a small set of source-level conveniences before compiling Luau:

- Interpolated strings such as `$"Hello, {name}"`.
- Null coalescing with `??`.
- Enum declarations.
- Typed struct declarations and constructor shorthand.
- FFI import declarations.

The [transpiler guide](docs/content/docs/transpiler.mdx) documents the syntax, field types, examples, and limitations.

## Command line

~~~sh
infrared src/main.luau
infrared --compile src/main.luau build/main.luauc
infrared --run-bytecode build/main.luauc
infrared --bundle src/main.luau dist/MyApp assets
infrared build --target windows/amd64
infrared build --target linux/arm64
infrared build --target freebsd/amd64
~~~

`infrared build --target <os>/<arch>` cross-compiles a project for Linux, Windows, macOS, FreeBSD, or Android on the current host. Cross-target runtime builds require a matching CGO C/C++ toolchain and, for FreeBSD, a matching sysroot; set `CC` and `CXX`, and provide `INFRARED_CMAKE_TOOLCHAIN_FILE` for native CMake dependencies when needed. You can pass `--runtime` to use an already-built target runtime.

The CLI can run scripts, compile Luau bytecode, create standalone executables, embed assets, and package precompiled native object files. It also forwards package commands to Ember.

The Android app preview lives in `android/`. It embeds the Go runtime as an ARM64 JNI shared library and runs Luau source inside the app process. The APK is built by `.github/workflows/android-apk.yml` and published as a debug-signed preview asset on version releases.

See the [command line guide](docs/content/docs/cli.mdx) for all modes and arguments.

## Runtime behavior

Entry scripts and source modules use Luau optimization level 2 by default and execute in a sandboxed Luau environment. Infrared also includes a cooperative task scheduler. Tasks run sequentially on the VM thread and yield with `task.wait()`; they are not parallel native threads.

Infrared enables Luau native code generation on supported CPUs. Luau functions selected by the native compiler are emitted as machine code when their chunks load; functions that are not compiled continue to run as bytecode. The [performance guide](docs/content/docs/performance.mdx) explains the compiler settings, sandbox behavior, scheduler model, and native-code-generation policy.

The runtime provides read-only `_RUNTIME` and `_LUAU` globals for runtime and embedded Luau version metadata.

## Documentation

Browse the [documentation index](docs/content/docs/index.mdx) or preview the documentation site locally:

~~~sh
cd docs
npm ci
npm run dev
~~~

To validate documentation changes:

~~~sh
npm run types:check
npm run build
~~~

## License

Infrared is distributed under the [MIT License](LICENSE).
