//go:build !android && !ios && !freebsd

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

func TestSkiaExtendedRasterAPIs(t *testing.T) {
	skia := Skia{}
	canvas, err := skia.NewCanvas(64, 48)
	if err != nil {
		t.Fatal(err)
	}
	defer canvas.Release()

	path, err := skia.NewPath()
	if err != nil {
		t.Fatal(err)
	}
	defer path.Release()

	for _, step := range []func() error{
		func() error { return path.MoveTo(4, 4) },
		func() error { return path.LineTo(58, 4) },
		func() error { return path.QuadTo(58, 44, 32, 44) },
		func() error { return path.LineTo(4, 44) },
		func() error { return path.Close() },
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	if count := path.PointCount(); count < 4 {
		t.Fatalf("path point count = %d, want at least 4", count)
	}
	contains, err := path.Contains(30, 20)
	if err != nil {
		t.Fatal(err)
	}
	if !contains {
		t.Fatal("path should contain its interior point")
	}

	if err := canvas.Clear(14, 18, 26, 255); err != nil {
		t.Fatal(err)
	}
	if err := canvas.DrawLinearGradientRect(0, 0, 64, 48, 0, 0, 64, 48,
		20, 40, 90, 255, 100, 40, 120, 255); err != nil {
		t.Fatal(err)
	}
	if err := canvas.DrawPath(path, 220, 80, 90, 255); err != nil {
		t.Fatal(err)
	}
	if err := canvas.DrawPathStroke(path, 2, 255, 255, 255, 255); err != nil {
		t.Fatal(err)
	}
	if err := canvas.DrawRectStroke(1, 1, 62, 46, 1, 240, 240, 240, 255); err != nil {
		t.Fatal(err)
	}
	if err := canvas.DrawCircleStroke(32, 24, 8, 2, 80, 180, 240, 255); err != nil {
		t.Fatal(err)
	}
	if err := canvas.DrawLineWidth(0, 0, 63, 47, 1, 255, 220, 80, 255); err != nil {
		t.Fatal(err)
	}
	if err := canvas.DrawShadowRoundedRect(8, 8, 20, 12, 3, 1, 2, 3, 0, 0, 0, 100); err != nil {
		t.Fatal(err)
	}
	if err := canvas.ClipRoundedRect(0, 0, 64, 48, 4); err != nil {
		t.Fatal(err)
	}

	if err := canvas.Save(); err != nil {
		t.Fatal(err)
	}
	if err := canvas.Translate(2, 3); err != nil {
		t.Fatal(err)
	}
	if err := canvas.RotateAt(5, 20, 20); err != nil {
		t.Fatal(err)
	}
	if err := canvas.Scale(1, 1); err != nil {
		t.Fatal(err)
	}
	if count := canvas.SaveCount(); count != 2 {
		t.Fatalf("save count = %d, want 2", count)
	}
	if err := canvas.RestoreToCount(1); err != nil {
		t.Fatal(err)
	}
	if count := canvas.SaveCount(); count != 1 {
		t.Fatalf("restored save count = %d, want 1", count)
	}

	width, err := canvas.MeasureText("Infrared", 16)
	if err != nil {
		t.Fatal(err)
	}
	if width <= 0 {
		t.Fatalf("measured text width = %f, want positive", width)
	}
	if err := canvas.DrawTextSize("Infrared", 4, 22, 16, 255, 255, 255, 255); err != nil {
		t.Fatal(err)
	}

	sourcePath := filepath.Join(t.TempDir(), "source.png")
	if err := canvas.SavePNG(sourcePath); err != nil {
		t.Fatal(err)
	}
	image, err := skia.LoadImage(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	defer image.Release()
	if image.Width() != 64 || image.Height() != 48 {
		t.Fatalf("loaded image dimensions = %dx%d, want 64x48", image.Width(), image.Height())
	}

	target, err := skia.NewCanvas(96, 72)
	if err != nil {
		t.Fatal(err)
	}
	defer target.Release()
	if err := target.DrawImage(image, 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := target.DrawImageRect(image, 0, 0, 64, 48, 16, 12, 64, 48); err != nil {
		t.Fatal(err)
	}
	encoded, err := image.EncodePNG()
	if err != nil {
		t.Fatal(err)
	}
	config, err := png.DecodeConfig(bytes.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	if config.Width != 64 || config.Height != 48 {
		t.Fatalf("encoded image dimensions = %dx%d, want 64x48", config.Width, config.Height)
	}
	targetPath := filepath.Join(t.TempDir(), "target.png")
	if err := target.SavePNG(targetPath); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(targetPath); err != nil {
		t.Fatal(err)
	}
}

func TestSkiaPathRejectsUseAfterRelease(t *testing.T) {
	path, err := (Skia{}).NewPath()
	if err != nil {
		t.Fatal(err)
	}
	path.Release()
	path.Release()
	if !path.IsReleased() {
		t.Fatal("path should report that it has been released")
	}
	if err := path.LineTo(1, 1); err == nil {
		t.Fatal("LineTo should reject a released path")
	}
}

func TestSkiaImageAndPathBindingsFromLuau(t *testing.T) {
	runtime, err := vm.New()
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()

	registry := processor.NewRegistry()
	for _, register := range []func() error{
		func() error { return processor.RegisterUserdata[*SkiaCanvas](registry, runtime, "SkiaCanvas") },
		func() error { return processor.RegisterUserdata[*SkiaImage](registry, runtime, "SkiaImage") },
		func() error {
			return processor.RegisterUserdata[*SkiaImageFilter](registry, runtime, "SkiaImageFilter")
		},
		func() error {
			return processor.RegisterUserdata[*SkiaColorFilter](registry, runtime, "SkiaColorFilter")
		},
		func() error { return processor.RegisterUserdata[*SkiaPath](registry, runtime, "SkiaPath") },
		func() error { return registry.Register("@infrared/skia", &Skia{}) },
	} {
		if err := register(); err != nil {
			t.Fatal(err)
		}
	}
	if err := registry.InstallWithRequire(runtime, fstest.MapFS{}); err != nil {
		t.Fatal(err)
	}

	imagePath := filepath.Join(t.TempDir(), "luau-image.png")
	script := fmt.Sprintf(`
local skia = require("@infrared/skia")
local canvas = skia.newCanvas(24, 18)
canvas:clear(20, 30, 40, 255)

local path = skia.newPath()
path:moveTo(2, 2)
path:lineTo(22, 2)
path:lineTo(12, 16)
path:close()
assert(path:contains(12, 7))
canvas:drawPath(path, 240, 80, 90, 255)
canvas:drawRoundedRect({left = 1, top = 1, right = 23, bottom = 17}, 2, 2, 255, 255, 255, 180)
canvas:savePNG(%q)

local image = skia.loadImage(%q)
assert(image:width() == 24 and image:height() == 18)
local encoded = image:encodePNG()
local decoded = skia.decodeImage(encoded)
assert(decoded:width() == 24 and decoded:height() == 18)

local target = skia.newCanvas(48, 36)
target:drawImage(decoded, 0, 0)
target:drawImageRect(decoded, 0, 0, 24, 18, 24, 18, 24, 18)
target:saveLayerAlpha(0, 0, 48, 36, 128)
target:restore()
target:release()
decoded:release()
image:release()
path:release()
canvas:release()
`, imagePath, imagePath)
	if err := runtime.Do(script); err != nil {
		t.Fatal(err)
	}
}
