package libs

import (
	"bytes"
	"image/png"
	"runtime"
	"testing"
	"testing/fstest"

	"infrared/processor"

	"github.com/Leoj030/go-luau/vm"
)

func TestGraphicsModulesRegisterWithProcessor(t *testing.T) {
	if runtime.GOOS == "ios" {
		t.Skip("Vulkan is unavailable on iOS")
	}
	runtime, err := vm.New()
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()

	registry := processor.NewRegistry()
	if err := processor.RegisterUserdata[*SDLWindow](registry, runtime, "SDLWindow"); err != nil {
		t.Fatal(err)
	}
	if err := processor.RegisterUserdata[*SDLRenderer](registry, runtime, "SDLRenderer"); err != nil {
		t.Fatal(err)
	}
	if err := processor.RegisterUserdata[*SkiaCanvas](registry, runtime, "SkiaCanvas"); err != nil {
		t.Fatal(err)
	}
	if err := processor.RegisterUserdata[*SkiaImage](registry, runtime, "SkiaImage"); err != nil {
		t.Fatal(err)
	}
	if err := processor.RegisterUserdata[*SkiaImageFilter](registry, runtime, "SkiaImageFilter"); err != nil {
		t.Fatal(err)
	}
	if err := processor.RegisterUserdata[*SkiaColorFilter](registry, runtime, "SkiaColorFilter"); err != nil {
		t.Fatal(err)
	}
	if err := processor.RegisterUserdata[*SkiaPath](registry, runtime, "SkiaPath"); err != nil {
		t.Fatal(err)
	}
	if err := processor.RegisterUserdata[*VulkanInstance](registry, runtime, "VulkanInstance"); err != nil {
		t.Fatal(err)
	}
	if err := processor.RegisterUserdata[*VulkanPhysicalDevice](registry, runtime, "VulkanPhysicalDevice"); err != nil {
		t.Fatal(err)
	}
	if err := processor.RegisterUserdata[*VulkanDevice](registry, runtime, "VulkanDevice"); err != nil {
		t.Fatal(err)
	}
	if err := processor.RegisterUserdata[*VulkanQueue](registry, runtime, "VulkanQueue"); err != nil {
		t.Fatal(err)
	}
	if err := processor.RegisterUserdata[*VulkanBuffer](registry, runtime, "VulkanBuffer"); err != nil {
		t.Fatal(err)
	}
	if err := processor.RegisterUserdata[*VulkanCommandPool](registry, runtime, "VulkanCommandPool"); err != nil {
		t.Fatal(err)
	}
	if err := processor.RegisterUserdata[*VulkanCommandBuffer](registry, runtime, "VulkanCommandBuffer"); err != nil {
		t.Fatal(err)
	}
	if err := processor.RegisterUserdata[*VulkanFence](registry, runtime, "VulkanFence"); err != nil {
		t.Fatal(err)
	}

	for name, library := range map[string]any{
		"@infrared/sdl":    SdlLib(),
		"@infrared/skia":   &Skia{},
		"@infrared/vulkan": VulkanLib(),
	} {
		if err := registry.Register(name, library); err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
	}
	if err := registry.InstallWithRequire(runtime, fstest.MapFS{}); err != nil {
		t.Fatal(err)
	}

	script := `
local sdl = require("@infrared/sdl")
local skia = require("@infrared/skia")
local vulkan = require("@infrared/vulkan")

assert(sdl.events.QUIT ~= nil)
assert(sdl.windowFlags.RESIZABLE ~= nil)
assert(type(sdl.initVideo) == "function")
assert(type(sdl.createWindow) == "function")
assert(type(skia.newCanvas) == "function")
assert(type(vulkan.init) == "function")
assert(type(vulkan.isInitialized) == "function")
assert(type(vulkan.createInstance) == "function")
assert(type(vulkan.queueFlags) == "table")
assert(type(vulkan.bufferUsage) == "table")
assert(type(vulkan.memoryProperties) == "table")
assert(type(vulkan.commandBufferUsage) == "table")
assert(vulkan.queueFlags.COMPUTE ~= nil)
assert(vulkan.bufferUsage.TRANSFER_DST ~= nil)
assert(vulkan.memoryProperties.HOST_VISIBLE ~= nil)
`
	if err := runtime.Do(script); err != nil {
		t.Fatal(err)
	}
}

func TestSkiaCanvasPixelsForSDL(t *testing.T) {
	if runtime.GOOS == "android" || runtime.GOOS == "ios" || runtime.GOOS == "freebsd" {
		t.Skip("SkiaSharp is not bundled for this target")
	}
	canvas, err := (Skia{}).NewCanvas(2, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer canvas.Release()

	if err := canvas.Clear(16, 20, 28, 255); err != nil {
		t.Fatal(err)
	}

	width, height, pixels, err := canvas.pixelsForSDL()
	if err != nil {
		t.Fatal(err)
	}
	if width != 2 || height != 2 {
		t.Fatalf("pixel dimensions = %dx%d, want 2x2", width, height)
	}
	if len(pixels) != 2*2*4 {
		t.Fatalf("pixel buffer length = %d, want 16", len(pixels))
	}
	if got := pixels[:4]; !bytes.Equal(got, []byte{16, 20, 28, 255}) {
		t.Fatalf("first pixel = %v, want [16 20 28 255]", got)
	}
}

func TestSkiaCanvasCanEncodePNG(t *testing.T) {
	if runtime.GOOS == "android" || runtime.GOOS == "ios" || runtime.GOOS == "freebsd" {
		t.Skip("SkiaSharp is not bundled for this target")
	}
	canvas, err := (Skia{}).NewCanvas(32, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer canvas.Release()

	if err := canvas.Clear(16, 20, 28, 255); err != nil {
		t.Fatal(err)
	}
	if err := canvas.DrawRect(4, 4, 12, 10, 240, 80, 90, 255); err != nil {
		t.Fatal(err)
	}

	data, err := canvas.EncodePNG()
	if err != nil {
		t.Fatal(err)
	}
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if config.Width != 32 || config.Height != 24 {
		t.Fatalf("PNG dimensions = %dx%d, want 32x24", config.Width, config.Height)
	}
}
