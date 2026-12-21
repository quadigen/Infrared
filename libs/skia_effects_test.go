//go:build !android && !ios && !freebsd

package libs

import "testing"

func TestSkiaColorFilterChangesRenderedPixels(t *testing.T) {
	source, err := (Skia{}).NewCanvas(8, 8)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Release()
	if err := source.Clear(20, 22, 28, 255); err != nil {
		t.Fatal(err)
	}

	encoded, err := source.EncodePNG()
	if err != nil {
		t.Fatal(err)
	}
	image, err := decodeSkiaImage(encoded)
	if err != nil {
		t.Fatal(err)
	}
	defer image.Release()

	grayscale, err := (Skia{}).NewGrayscaleColorFilter()
	if err != nil {
		t.Fatal(err)
	}
	defer grayscale.Release()

	target, err := (Skia{}).NewCanvas(8, 8)
	if err != nil {
		t.Fatal(err)
	}
	defer target.Release()
	if err := target.DrawImageWithColorFilter(image, 0, 0, grayscale); err != nil {
		t.Fatal(err)
	}

	width, height, pixels, err := target.pixelsForSDL()
	if err != nil {
		t.Fatal(err)
	}
	if width != 8 || height != 8 || len(pixels) != 8*8*4 {
		t.Fatalf("unexpected rendered image: %dx%d with %d bytes", width, height, len(pixels))
	}
	if pixels[0] != pixels[1] || pixels[1] != pixels[2] {
		t.Fatalf("grayscale filter left colored pixel channels: %v", pixels[:4])
	}
}

func TestSkiaImageFiltersComposeAndDraw(t *testing.T) {
	source, err := (Skia{}).NewCanvas(16, 16)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Release()
	if err := source.Clear(180, 80, 40, 255); err != nil {
		t.Fatal(err)
	}
	encoded, err := source.EncodePNG()
	if err != nil {
		t.Fatal(err)
	}
	image, err := decodeSkiaImage(encoded)
	if err != nil {
		t.Fatal(err)
	}
	defer image.Release()

	blur, err := (Skia{}).NewBlurImageFilter(2, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer blur.Release()
	shadow, err := (Skia{}).NewDropShadowImageFilter(0, 3, 2, 2, 0, 0, 0, 160)
	if err != nil {
		t.Fatal(err)
	}
	defer shadow.Release()
	imageFilter, err := (Skia{}).ComposeImageFilters(shadow, blur)
	if err != nil {
		t.Fatal(err)
	}
	defer imageFilter.Release()

	grayscale, err := (Skia{}).NewGrayscaleColorFilter()
	if err != nil {
		t.Fatal(err)
	}
	defer grayscale.Release()
	sepia, err := (Skia{}).NewSepiaColorFilter()
	if err != nil {
		t.Fatal(err)
	}
	defer sepia.Release()
	colorFilter, err := (Skia{}).ComposeColorFilters(sepia, grayscale)
	if err != nil {
		t.Fatal(err)
	}
	defer colorFilter.Release()

	target, err := (Skia{}).NewCanvas(32, 32)
	if err != nil {
		t.Fatal(err)
	}
	defer target.Release()
	if err := target.DrawImageWithEffects(image, 8, 8, imageFilter, colorFilter); err != nil {
		t.Fatal(err)
	}
	if data, err := target.EncodePNG(); err != nil || len(data) == 0 {
		t.Fatalf("failed to encode filtered output: %v", err)
	}
}

func TestSkiaLightingAndBlendFiltersConstruct(t *testing.T) {
	skia := Skia{}
	filters := make([]*SkiaImageFilter, 0, 6)

	distantDiffuse, err := skia.NewDistantLitDiffuseImageFilter(0, 0, 1, 255, 255, 255, 255, 4, 1)
	if err != nil {
		t.Fatal(err)
	}
	filters = append(filters, distantDiffuse)

	pointDiffuse, err := skia.NewPointLitDiffuseImageFilter(8, 8, 32, 255, 255, 255, 255, 4, 1)
	if err != nil {
		t.Fatal(err)
	}
	filters = append(filters, pointDiffuse)

	spotDiffuse, err := skia.NewSpotLitDiffuseImageFilter(8, 8, 32, 8, 8, 0, 1, 45, 255, 255, 255, 255, 4, 1)
	if err != nil {
		t.Fatal(err)
	}
	filters = append(filters, spotDiffuse)

	distantSpecular, err := skia.NewDistantLitSpecularImageFilter(0, 0, 1, 255, 255, 255, 255, 4, 1, 16)
	if err != nil {
		t.Fatal(err)
	}
	filters = append(filters, distantSpecular)

	pointSpecular, err := skia.NewPointLitSpecularImageFilter(8, 8, 32, 255, 255, 255, 255, 4, 1, 16)
	if err != nil {
		t.Fatal(err)
	}
	filters = append(filters, pointSpecular)

	spotSpecular, err := skia.NewSpotLitSpecularImageFilter(8, 8, 32, 8, 8, 0, 1, 45, 255, 255, 255, 255, 4, 1, 16)
	if err != nil {
		t.Fatal(err)
	}
	filters = append(filters, spotSpecular)

	for _, filter := range filters {
		if filter == nil {
			t.Fatal("Skia returned a nil lighting image filter")
		}
		filter.Release()
	}

	blend, err := skia.NewBlendColorFilter(255, 40, 20, 128, "multiply")
	if err != nil {
		t.Fatal(err)
	}
	defer blend.Release()

	lighting, err := skia.NewLightingColorFilter(255, 255, 255, 255, 0, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer lighting.Release()

	if _, err := skia.NewBlendColorFilter(255, 255, 255, 255, "not-a-mode"); err == nil {
		t.Fatal("expected an error for an unsupported blend mode")
	}
}
