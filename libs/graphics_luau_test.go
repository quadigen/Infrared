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
	if err := registry.Register("@infrared/skia", &Skia{}); err != nil {
		t.Fatal(err)
	}
	if err := registry.InstallWithRequire(runtime, fstest.MapFS{}); err != nil {
		t.Fatal(err)
	}

	outputPath := filepath.Join(t.TempDir(), "from-luau.png")
	targetPath := filepath.Join(t.TempDir(), "from-luau-target.png")
	effectsPath := filepath.Join(t.TempDir(), "from-luau-effects.png")
	script := fmt.Sprintf(`
local skia = require("@infrared/skia")
local canvas = skia.newCanvas(40, 30)

assert(canvas:width() == 40)
assert(canvas:height() == 30)
canvas:clear(20, 22, 28, 255)

local path = skia.newPath()
path:moveTo(4, 4)
path:lineTo(35, 4)
path:lineTo(20, 26)
path:close()
assert(path:pointCount() == 3)
assert(path:contains(20, 10))
canvas:drawPath(path, 240, 80, 90, 255)
canvas:drawRectStroke(1, 1, 38, 28, 1, 255, 255, 255, 255)
canvas:drawCircleStroke(20, 15, 7, 2, 80, 180, 240, 255)
canvas:drawLineWidth(0, 0, 39, 29, 1, 255, 220, 80, 255)
canvas:drawLinearGradientRect(0, 20, 40, 10, 0, 20, 40, 20,
    10, 20, 30, 255, 80, 120, 200, 255)
canvas:drawTextSize("Skia", 2, 15, 12, 255, 255, 255, 255)
assert(canvas:measureText("Skia", 12) > 0)

canvas:save()
canvas:translate(1, 1)
canvas:rotate(1)
canvas:restore()
assert(canvas:saveCount() == 1)
canvas:savePNG(%q)

local image = skia.loadImage(%q)
assert(image:width() == 40)
assert(image:height() == 30)

local target = skia.newCanvas(80, 60)
target:clipRoundedRect(0, 0, 80, 60, 8)
target:drawImage(image, 0, 0)
target:drawImageRect(image, 0, 0, 40, 30, 20, 10, 50, 40)
target:drawShadowRoundedRect(8, 8, 24, 14, 4, 1, 2, 3, 0, 0, 0, 120)
target:savePNG(%q)

-- Native Skia image and color filters are reusable and compose in order.
local blur = skia.newBlurImageFilter(3, 2)
local shadow = skia.newDropShadowImageFilter(0, 4, 3, 3, 0, 0, 0, 150)
local blurAndShadow = skia.composeImageFilters(shadow, blur)
local gray = skia.newGrayscaleColorFilter()
local tint = skia.newTintColorFilter(255, 220, 180)
local grayTint = skia.composeColorFilters(tint, gray)
local sepia = skia.newSepiaColorFilter()
local invert = skia.newInvertColorFilter()
local saturation = skia.newSaturationColorFilter(1.5)
local brightness = skia.newBrightnessColorFilter(0.1)
local contrast = skia.newContrastColorFilter(1.2)
local matrix = skia.newColorMatrixFilter({
    1, 0, 0, 0, 0,
    0, 1, 0, 0, 0,
    0, 0, 1, 0, 0,
    0, 0, 0, 1, 0,
})
local matrixAsImage = skia.newColorFilterImageFilter(matrix)
local distantDiffuse = skia.newDistantLitDiffuseImageFilter(
    0, 0, 1, 255, 255, 255, 255, 4, 1)
local spotSpecular = skia.newSpotLitSpecularImageFilter(
    8, 8, 32, 8, 8, 0, 1, 45, 255, 255, 255, 255, 4, 1, 16)
local blend = skia.newBlendColorFilter(255, 70, 40, 128, "multiply")
local lighting = skia.newLightingColorFilter(255, 255, 255, 255, 0, 0, 0, 0)

local effects = skia.newCanvas(120, 40)
effects:drawImage(image, 0, 0)
effects:drawImageWithEffects(image, 40, 0, blurAndShadow, grayTint)
effects:drawImageWithImageFilter(image, 80, 0, matrixAsImage)
effects:drawImageWithColorFilter(image, 80, 0, sepia)
effects:drawImageRectWithColorFilter(image, 0, 0, 40, 30, 0, 0, 40, 30, invert)
effects:savePNG(%q)

assert(not blur:isReleased())
assert(not gray:isReleased())
blurAndShadow:release()
shadow:release()
blur:release()
grayTint:release()
tint:release()
gray:release()
sepia:release()
invert:release()
saturation:release()
brightness:release()
contrast:release()
matrixAsImage:release()
matrix:release()
distantDiffuse:release()
spotSpecular:release()
blend:release()
lighting:release()
effects:release()

image:release()
path:release()
canvas:release()
target:release()
assert(image:isReleased())
assert(path:isReleased())
assert(canvas:isReleased())
`, outputPath, outputPath, targetPath, effectsPath)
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

	effectsData, err := os.ReadFile(effectsPath)
	if err != nil {
		t.Fatal(err)
	}
	sourcePixels, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	effectedPixels, err := png.Decode(bytes.NewReader(effectsData))
	if err != nil {
		t.Fatal(err)
	}
	sourceR, sourceG, sourceB, _ := sourcePixels.At(10, 10).RGBA()
	effectedR, effectedG, effectedB, _ := effectedPixels.At(50, 10).RGBA()
	if sourceR == effectedR && sourceG == effectedG && sourceB == effectedB {
		t.Fatal("combined Skia image and color filters did not change the rendered pixels")
	}

	targetData, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatal(err)
	}
	targetConfig, err := png.DecodeConfig(bytes.NewReader(targetData))
	if err != nil {
		t.Fatal(err)
	}
	if targetConfig.Width != 80 || targetConfig.Height != 60 {
		t.Fatalf("target PNG dimensions = %dx%d, want 80x60", targetConfig.Width, targetConfig.Height)
	}
}
