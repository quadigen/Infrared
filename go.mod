module infrared

go 1.27.5

require (
	github.com/Leoj030/go-luau v0.1.0-dev.12
	github.com/Zyko0/go-sdl3 v0.1.4
	github.com/coder/websocket v1.8.17
	github.com/ebitengine/purego v0.10.2
	github.com/fsnotify/fsnotify v1.10.1
	github.com/go-webgpu/goffi v0.6.10
	github.com/hoonfeng/goskia v0.0.0-20261025111959-bfdfcde209eb
	github.com/pelletier/go-toml/v2 v2.2.4
	github.com/vulkan-go/vulkan v0.0.0-20221209234627-c0a353ae26c8
	go.bug.st/serial v1.8.0
	golang.org/x/sys v0.51.0
	golang.org/x/term v0.49.0
)

require github.com/Zyko0/purego-gen v0.0.2 // indirect

replace github.com/go-webgpu/goffi => ./third_party/goffi

replace github.com/Leoj030/go-luau => ./third_party/go-luau
