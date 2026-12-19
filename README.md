<div align="center">
  <img src="https://github.com/user-attachments/assets/ab316a38-d654-4f8d-9bbc-73e657e57cb3" width="180" alt="Infrared logo" />

  <h1>Infrared</h1>
  <p><strong>Luau, with room to build.</strong></p>

  [![Language](https://img.shields.io/badge/Language-Luau-blueviolet?style=flat-square)](https://luau.org/)
  [![License](https://img.shields.io/badge/License-MIT-white?style=flat-square)](LICENSE)
</div>

Infrared gives Luau scripts a set of practical libraries for working with native functions, files, windows, graphics, and more.

## Built-in libraries

Every library is available through Luau's require function.

| Module | What it is for | Guide |
| --- | --- | --- |
| @infrared/ffi | Load native libraries and call their C functions. | [FFI](docs/content/docs/ffi.mdx) |
| @infrared/fs | Read and write files, directories, and watch for changes. | [File system](docs/content/docs/fs.mdx) |
| @infrared/net | Make HTTP requests and connect to WebSocket servers. | [Networking](docs/content/docs/net.mdx) |
| @infrared/audio | Load and play sounds through SDL3_mixer. | [Audio](docs/content/docs/audio.mdx) |
| @infrared/embed | Read files packaged with an application. | [Embedded files](docs/content/docs/embed.mdx) |
| @infrared/luau | Compile Luau source and create another VM. | [Luau](docs/content/docs/luau.mdx) |
| @infrared/task | Schedule coroutines with spawn, wait, defer, delay, and cancel. | [Task Scheduler](docs/content/docs/task.mdx) |
| @infrared/sdl | Create windows, draw frames, and handle input. | [SDL3](docs/content/docs/sdl3.mdx) |
| @infrared/skia | Draw on canvases and save PNG images. | [Skia](docs/content/docs/skia.mdx) |
| @infrared/vulkan | Initialize the system Vulkan loader. | [Vulkan](docs/content/docs/vulkan.mdx) |

## Runtime performance

Entry scripts and required source modules use Luau optimization level 2 and sandboxed execution. See the [Luau performance guide](docs/content/docs/performance.mdx) for details and the current native-code-generation status.

## Example

Load a library with require and use its Luau API:

~~~lua
local sdl = require("@infrared/sdl")

sdl.initVideo()

local window = sdl.createWindow("Hello from Infrared", 800, 600)
local renderer = window:createRenderer()

renderer:setDrawColor(35, 38, 48, 255)
renderer:clear()
renderer:present()

renderer:destroy()
window:destroy()
sdl.quit()
~~~

## Documentation

Browse the [Infrared library reference](docs/content/docs/index.mdx) for the complete Luau API and usage examples.

## License

Infrared is distributed under the [MIT License](LICENSE).
