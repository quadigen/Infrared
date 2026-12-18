package libs

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"infrared/processor"

	"github.com/Leoj030/go-luau/vm"
)

func TestSkiaCanvasUserdataFromLuau(t *testing.T) {
	runtime, err := vm.New()
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()

	registry := processor.NewRegistry()
	if err := processor.RegisterUserdata[*SkiaCanvas](registry, runtime, "SkiaCanvas"); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("@infrared/skia", &Skia{}); err != nil {
		t.Fatal(err)
	}
	if err := registry.InstallWithRequire(runtime, fstest.MapFS{}); err != nil {
		t.Fatal(err)
	}

	outputPath := filepath.Join(t.TempDir(), "from-luau.png")
	script := fmt.Sprintf(`
local skia = require("@infrared/skia")
local canvas = skia.newCanvas(40, 30)

assert(canvas:width() == 40)
assert(canvas:height() == 30)
canvas:clear(20, 22, 28, 255)
canvas:drawRect(5, 5, 15, 12, 240, 80, 90, 255)
canvas:drawCircle(28, 15, 5, 80, 180, 240, 255)
canvas:savePNG(%q)
canvas:release()
assert(canvas:isReleased())
`, outputPath)
	if err := runtime.Do(script); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if config.Width != 40 || config.Height != 30 {
		t.Fatalf("PNG dimensions = %dx%d, want 40x30", config.Width, config.Height)
	}
}
