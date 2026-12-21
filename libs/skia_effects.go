//go:build !android && !ios && !freebsd

package libs

import (
	"fmt"
	"strings"
	"sync"

	goskia "github.com/hoonfeng/goskia/skia"
)

// SkiaImageFilter is a reusable, reference-counted Skia image effect.
type SkiaImageFilter struct {
	mu       sync.RWMutex
	filter   *goskia.ImageFilter
	released bool
}

func (f *SkiaImageFilter) withFilter(fn func(*goskia.ImageFilter) error) error {
	if f == nil {
		return fmt.Errorf("Skia image filter is nil")
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	if f.released || f.filter == nil {
		return fmt.Errorf("Skia image filter has been released")
	}
	return fn(f.filter)
}

func (f *SkiaImageFilter) Release() {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.released {
		if f.filter != nil {
			f.filter.Release()
			f.filter = nil
		}
		f.released = true
	}
}

func (f *SkiaImageFilter) IsReleased() bool {
	if f == nil {
		return true
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.released
}

// SkiaColorFilter remaps the colors produced by a draw operation.
type SkiaColorFilter struct {
	mu       sync.RWMutex
	filter   *goskia.ColorFilter
	released bool
}

func (f *SkiaColorFilter) withFilter(fn func(*goskia.ColorFilter) error) error {
	if f == nil {
		return fmt.Errorf("Skia color filter is nil")
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	if f.released || f.filter == nil {
		return fmt.Errorf("Skia color filter has been released")
	}
	return fn(f.filter)
}

func (f *SkiaColorFilter) Release() {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.released {
		if f.filter != nil {
			f.filter.Release()
			f.filter = nil
		}
		f.released = true
	}
}

func (f *SkiaColorFilter) IsReleased() bool {
	if f == nil {
		return true
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.released
}

func wrapSkiaImageFilter(filter *goskia.ImageFilter) (*SkiaImageFilter, error) {
	if filter == nil {
		return nil, fmt.Errorf("Skia could not create the image filter")
	}
	return &SkiaImageFilter{filter: filter}, nil
}

func wrapSkiaColorFilter(filter *goskia.ColorFilter) (*SkiaColorFilter, error) {
	if filter == nil {
		return nil, fmt.Errorf("Skia could not create the color filter")
	}
	return &SkiaColorFilter{filter: filter}, nil
}

// NewBlurImageFilter creates a Gaussian image blur. Sigma is measured in pixels;
// either axis may be zero, but both cannot be zero.
func (Skia) NewBlurImageFilter(sigmaX, sigmaY float32) (*SkiaImageFilter, error) {
	if sigmaX < 0 || sigmaY < 0 || (sigmaX == 0 && sigmaY == 0) {
		return nil, fmt.Errorf("blur sigma values must be non-negative and at least one must be positive")
	}
	filter := goskia.NewBlurImageFilter(sigmaX, sigmaY, goskia.TileModeDecal, nil)
	return wrapSkiaImageFilter(filter)
}

// NewDropShadowImageFilter creates a blurred shadow while keeping the source.
func (Skia) NewDropShadowImageFilter(dx, dy, sigmaX, sigmaY float32, red, green, blue, alpha uint8) (*SkiaImageFilter, error) {
	if sigmaX < 0 || sigmaY < 0 {
		return nil, fmt.Errorf("drop-shadow sigma values cannot be negative")
	}
	filter := goskia.NewDropShadowImageFilter(dx, dy, sigmaX, sigmaY, goskia.RGBA(red, green, blue, alpha), nil)
	return wrapSkiaImageFilter(filter)
}

// NewDropShadowOnlyImageFilter creates only the shadow, without the source.
func (Skia) NewDropShadowOnlyImageFilter(dx, dy, sigmaX, sigmaY float32, red, green, blue, alpha uint8) (*SkiaImageFilter, error) {
	if sigmaX < 0 || sigmaY < 0 {
		return nil, fmt.Errorf("drop-shadow sigma values cannot be negative")
	}
	filter := goskia.NewDropShadowOnlyImageFilter(dx, dy, sigmaX, sigmaY, goskia.RGBA(red, green, blue, alpha), nil)
	return wrapSkiaImageFilter(filter)
}

// NewOffsetImageFilter translates the rendered image.
func (Skia) NewOffsetImageFilter(dx, dy float32) (*SkiaImageFilter, error) {
	return wrapSkiaImageFilter(goskia.NewOffsetImageFilter(dx, dy, nil))
}

// NewColorFilterImageFilter adapts a color filter so it can be composed with
// blur, shadow, and other image filters.
func (Skia) NewColorFilterImageFilter(colorFilter *SkiaColorFilter) (*SkiaImageFilter, error) {
	if colorFilter == nil {
		return nil, fmt.Errorf("color filter is nil")
	}
	var result *goskia.ImageFilter
	err := colorFilter.withFilter(func(filter *goskia.ColorFilter) error {
		result = goskia.NewColorFilterImageFilter(filter, nil)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return wrapSkiaImageFilter(result)
}

// ComposeImageFilters returns outer(inner(source)).
func (Skia) ComposeImageFilters(outer, inner *SkiaImageFilter) (*SkiaImageFilter, error) {
	if outer == nil || inner == nil {
		return nil, fmt.Errorf("both image filters are required")
	}
	if outer == inner {
		return nil, fmt.Errorf("an image filter cannot be composed with itself")
	}
	var result *goskia.ImageFilter
	err := outer.withFilter(func(outerFilter *goskia.ImageFilter) error {
		return inner.withFilter(func(innerFilter *goskia.ImageFilter) error {
			result = goskia.NewComposeImageFilter(outerFilter, innerFilter)
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	return wrapSkiaImageFilter(result)
}

// Lighting image filters use the input alpha channel as a height map and
// shade it to produce embossed or 3D-style lighting effects.
func (Skia) NewDistantLitDiffuseImageFilter(directionX, directionY, directionZ float32, red, green, blue, alpha uint8, surfaceScale, kd float32) (*SkiaImageFilter, error) {
	direction := goskia.Point3{X: directionX, Y: directionY, Z: directionZ}
	filter := goskia.NewDistantLitDiffuseImageFilter(direction, goskia.RGBA(red, green, blue, alpha), surfaceScale, kd, nil)
	return wrapSkiaImageFilter(filter)
}

func (Skia) NewPointLitDiffuseImageFilter(locationX, locationY, locationZ float32, red, green, blue, alpha uint8, surfaceScale, kd float32) (*SkiaImageFilter, error) {
	location := goskia.Point3{X: locationX, Y: locationY, Z: locationZ}
	filter := goskia.NewPointLitDiffuseImageFilter(location, goskia.RGBA(red, green, blue, alpha), surfaceScale, kd, nil)
	return wrapSkiaImageFilter(filter)
}

func (Skia) NewSpotLitDiffuseImageFilter(locationX, locationY, locationZ, targetX, targetY, targetZ, specularExponent, cutoffAngle float32, red, green, blue, alpha uint8, surfaceScale, kd float32) (*SkiaImageFilter, error) {
	location := goskia.Point3{X: locationX, Y: locationY, Z: locationZ}
	target := goskia.Point3{X: targetX, Y: targetY, Z: targetZ}
	filter := goskia.NewSpotLitDiffuseImageFilter(location, target, specularExponent, cutoffAngle, goskia.RGBA(red, green, blue, alpha), surfaceScale, kd, nil)
	return wrapSkiaImageFilter(filter)
}

func (Skia) NewDistantLitSpecularImageFilter(directionX, directionY, directionZ float32, red, green, blue, alpha uint8, surfaceScale, ks, shininess float32) (*SkiaImageFilter, error) {
	direction := goskia.Point3{X: directionX, Y: directionY, Z: directionZ}
	filter := goskia.NewDistantLitSpecularImageFilter(direction, goskia.RGBA(red, green, blue, alpha), surfaceScale, ks, shininess, nil)
	return wrapSkiaImageFilter(filter)
}

func (Skia) NewPointLitSpecularImageFilter(locationX, locationY, locationZ float32, red, green, blue, alpha uint8, surfaceScale, ks, shininess float32) (*SkiaImageFilter, error) {
	location := goskia.Point3{X: locationX, Y: locationY, Z: locationZ}
	filter := goskia.NewPointLitSpecularImageFilter(location, goskia.RGBA(red, green, blue, alpha), surfaceScale, ks, shininess, nil)
	return wrapSkiaImageFilter(filter)
}

func (Skia) NewSpotLitSpecularImageFilter(locationX, locationY, locationZ, targetX, targetY, targetZ, specularExponent, cutoffAngle float32, red, green, blue, alpha uint8, surfaceScale, ks, shininess float32) (*SkiaImageFilter, error) {
	location := goskia.Point3{X: locationX, Y: locationY, Z: locationZ}
	target := goskia.Point3{X: targetX, Y: targetY, Z: targetZ}
	filter := goskia.NewSpotLitSpecularImageFilter(location, target, specularExponent, cutoffAngle, goskia.RGBA(red, green, blue, alpha), surfaceScale, ks, shininess, nil)
	return wrapSkiaImageFilter(filter)
}

// NewGrayscaleColorFilter converts RGB to luminance-weighted grayscale.
func (Skia) NewGrayscaleColorFilter() (*SkiaColorFilter, error) {
	return wrapSkiaColorFilter(goskia.GrayscaleColorFilter())
}

// NewSepiaColorFilter applies a warm sepia tone.
func (Skia) NewSepiaColorFilter() (*SkiaColorFilter, error) {
	return wrapSkiaColorFilter(goskia.NewColorMatrixFilter([20]float32{
		0.393, 0.769, 0.189, 0, 0,
		0.349, 0.686, 0.168, 0, 0,
		0.272, 0.534, 0.131, 0, 0,
		0, 0, 0, 1, 0,
	}))
}

// NewInvertColorFilter inverts RGB while preserving alpha.
func (Skia) NewInvertColorFilter() (*SkiaColorFilter, error) {
	return wrapSkiaColorFilter(goskia.NewColorMatrixFilter([20]float32{
		-1, 0, 0, 0, 1,
		0, -1, 0, 0, 1,
		0, 0, -1, 0, 1,
		0, 0, 0, 1, 0,
	}))
}

// NewSaturationColorFilter adjusts saturation. 0 is grayscale and 1 is unchanged.
func (Skia) NewSaturationColorFilter(saturation float32) (*SkiaColorFilter, error) {
	if saturation < 0 {
		return nil, fmt.Errorf("saturation cannot be negative")
	}
	const r, g, b = float32(0.2126), float32(0.7152), float32(0.0722)
	desaturate := 1 - saturation
	return wrapSkiaColorFilter(goskia.NewColorMatrixFilter([20]float32{
		r*desaturate + saturation, g * desaturate, b * desaturate, 0, 0,
		r * desaturate, g*desaturate + saturation, b * desaturate, 0, 0,
		r * desaturate, g * desaturate, b*desaturate + saturation, 0, 0,
		0, 0, 0, 1, 0,
	}))
}

// NewBrightnessColorFilter adds a normalized amount to RGB. Values range -1..1.
func (Skia) NewBrightnessColorFilter(brightness float32) (*SkiaColorFilter, error) {
	if brightness < -1 || brightness > 1 {
		return nil, fmt.Errorf("brightness must be between -1 and 1")
	}
	return wrapSkiaColorFilter(goskia.NewColorMatrixFilter([20]float32{
		1, 0, 0, 0, brightness,
		0, 1, 0, 0, brightness,
		0, 0, 1, 0, brightness,
		0, 0, 0, 1, 0,
	}))
}

// NewContrastColorFilter adjusts contrast around the midpoint. 1 is unchanged.
func (Skia) NewContrastColorFilter(contrast float32) (*SkiaColorFilter, error) {
	if contrast < 0 {
		return nil, fmt.Errorf("contrast cannot be negative")
	}
	offset := 0.5 * (1 - contrast)
	return wrapSkiaColorFilter(goskia.NewColorMatrixFilter([20]float32{
		contrast, 0, 0, 0, offset,
		0, contrast, 0, 0, offset,
		0, 0, contrast, 0, offset,
		0, 0, 0, 1, 0,
	}))
}

// NewTintColorFilter multiplies each RGB channel by the corresponding tint
// channel. 255 leaves that channel unchanged; 0 removes it.
func (Skia) NewTintColorFilter(red, green, blue uint8) (*SkiaColorFilter, error) {
	r, g, b := float32(red)/255, float32(green)/255, float32(blue)/255
	return wrapSkiaColorFilter(goskia.NewColorMatrixFilter([20]float32{
		r, 0, 0, 0, 0,
		0, g, 0, 0, 0,
		0, 0, b, 0, 0,
		0, 0, 0, 1, 0,
	}))
}

var skiaBlendModes = map[string]goskia.BlendMode{
	"clear":      goskia.BlendModeClear,
	"src":        goskia.BlendModeSrc,
	"dst":        goskia.BlendModeDst,
	"srcover":    goskia.BlendModeSrcOver,
	"dstover":    goskia.BlendModeDstOver,
	"srcin":      goskia.BlendModeSrcIn,
	"dstin":      goskia.BlendModeDstIn,
	"srcout":     goskia.BlendModeSrcOut,
	"dstout":     goskia.BlendModeDstOut,
	"srcatop":    goskia.BlendModeSrcATop,
	"dstatop":    goskia.BlendModeDstATop,
	"xor":        goskia.BlendModeXor,
	"plus":       goskia.BlendModePlus,
	"modulate":   goskia.BlendModeModulate,
	"screen":     goskia.BlendModeScreen,
	"overlay":    goskia.BlendModeOverlay,
	"darken":     goskia.BlendModeDarken,
	"lighten":    goskia.BlendModeLighten,
	"colordodge": goskia.BlendModeColorDodge,
	"colorburn":  goskia.BlendModeColorBurn,
	"hardlight":  goskia.BlendModeHardLight,
	"softlight":  goskia.BlendModeSoftLight,
	"difference": goskia.BlendModeDifference,
	"exclusion":  goskia.BlendModeExclusion,
	"multiply":   goskia.BlendModeMultiply,
	"hue":        goskia.BlendModeHue,
	"saturation": goskia.BlendModeSaturation,
	"color":      goskia.BlendModeColor,
	"luminosity": goskia.BlendModeLuminosity,
}

// NewBlendColorFilter blends a solid color over the source with a named Skia blend mode.
func (Skia) NewBlendColorFilter(red, green, blue, alpha uint8, mode string) (*SkiaColorFilter, error) {
	blendMode, ok := skiaBlendModes[strings.ToLower(strings.TrimSpace(mode))]
	if !ok {
		return nil, fmt.Errorf("unsupported Skia blend mode %q", mode)
	}
	return wrapSkiaColorFilter(goskia.NewBlendColorFilter(goskia.RGBA(red, green, blue, alpha), blendMode))
}

// NewLightingColorFilter multiplies the source by one RGBA color and adds another.
func (Skia) NewLightingColorFilter(mulRed, mulGreen, mulBlue, mulAlpha, addRed, addGreen, addBlue, addAlpha uint8) (*SkiaColorFilter, error) {
	multiply := goskia.RGBA(mulRed, mulGreen, mulBlue, mulAlpha)
	add := goskia.RGBA(addRed, addGreen, addBlue, addAlpha)
	return wrapSkiaColorFilter(goskia.NewLightingColorFilter(multiply, add))
}

// NewColorMatrixFilter creates a color filter from a row-major 4x5 matrix.
func (Skia) NewColorMatrixFilter(values []float32) (*SkiaColorFilter, error) {
	if len(values) != 20 {
		return nil, fmt.Errorf("color matrix must contain exactly 20 values, got %d", len(values))
	}
	var matrix [20]float32
	copy(matrix[:], values)
	return wrapSkiaColorFilter(goskia.NewColorMatrixFilter(matrix))
}

// ComposeColorFilters returns outer(inner(color)).
func (Skia) ComposeColorFilters(outer, inner *SkiaColorFilter) (*SkiaColorFilter, error) {
	if outer == nil || inner == nil {
		return nil, fmt.Errorf("both color filters are required")
	}
	if outer == inner {
		return nil, fmt.Errorf("a color filter cannot be composed with itself")
	}
	var result *goskia.ColorFilter
	err := outer.withFilter(func(outerFilter *goskia.ColorFilter) error {
		return inner.withFilter(func(innerFilter *goskia.ColorFilter) error {
			result = goskia.NewComposeColorFilter(outerFilter, innerFilter)
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	return wrapSkiaColorFilter(result)
}

// DrawImageWithEffects draws an image with optional native Skia image and color
// filters. Passing nil for either filter leaves that stage unchanged.
func (c *SkiaCanvas) DrawImageWithEffects(image *SkiaImage, x, y float32, imageFilter *SkiaImageFilter, colorFilter *SkiaColorFilter) error {
	if image == nil {
		return fmt.Errorf("invalid Skia image")
	}
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		return image.withImage(func(source *goskia.Image) error {
			paint := goskia.NewPaint()
			defer paint.Release()
			paint.SetColor(goskia.RGBA(255, 255, 255, 255))
			draw := func() error {
				canvas.DrawImage(source, x, y, goskia.SamplingLinear, paint)
				return nil
			}
			withColor := func() error {
				if colorFilter == nil {
					return draw()
				}
				return colorFilter.withFilter(func(filter *goskia.ColorFilter) error {
					paint.SetColorFilter(filter)
					return draw()
				})
			}
			if imageFilter == nil {
				return withColor()
			}
			return imageFilter.withFilter(func(filter *goskia.ImageFilter) error {
				paint.SetImageFilter(filter)
				return withColor()
			})
		})
	})
}

// DrawImageRectWithEffects draws a source image rectangle into a destination
// rectangle with optional image and color filters.
func (c *SkiaCanvas) DrawImageRectWithEffects(image *SkiaImage, srcX, srcY, srcWidth, srcHeight, dstX, dstY, dstWidth, dstHeight float32, imageFilter *SkiaImageFilter, colorFilter *SkiaColorFilter) error {
	if image == nil {
		return fmt.Errorf("invalid Skia image")
	}
	if srcWidth <= 0 || srcHeight <= 0 || dstWidth <= 0 || dstHeight <= 0 {
		return fmt.Errorf("image source and destination dimensions must be positive")
	}
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		return image.withImage(func(source *goskia.Image) error {
			paint := goskia.NewPaint()
			defer paint.Release()
			paint.SetColor(goskia.RGBA(255, 255, 255, 255))
			sourceRect := goskia.Rect{Left: srcX, Top: srcY, Right: srcX + srcWidth, Bottom: srcY + srcHeight}
			destinationRect := goskia.Rect{Left: dstX, Top: dstY, Right: dstX + dstWidth, Bottom: dstY + dstHeight}
			draw := func() error {
				canvas.DrawImageRect(source, sourceRect, destinationRect, goskia.SamplingLinear, paint)
				return nil
			}
			withColor := func() error {
				if colorFilter == nil {
					return draw()
				}
				return colorFilter.withFilter(func(filter *goskia.ColorFilter) error {
					paint.SetColorFilter(filter)
					return draw()
				})
			}
			if imageFilter == nil {
				return withColor()
			}
			return imageFilter.withFilter(func(filter *goskia.ImageFilter) error {
				paint.SetImageFilter(filter)
				return withColor()
			})
		})
	})
}

// DrawImageWithImageFilter draws an image with only an image filter.
func (c *SkiaCanvas) DrawImageWithImageFilter(image *SkiaImage, x, y float32, imageFilter *SkiaImageFilter) error {
	if imageFilter == nil {
		return fmt.Errorf("image filter is required")
	}
	return c.DrawImageWithEffects(image, x, y, imageFilter, nil)
}

// DrawImageWithColorFilter draws an image with only a color filter.
func (c *SkiaCanvas) DrawImageWithColorFilter(image *SkiaImage, x, y float32, colorFilter *SkiaColorFilter) error {
	if colorFilter == nil {
		return fmt.Errorf("color filter is required")
	}
	return c.DrawImageWithEffects(image, x, y, nil, colorFilter)
}

// DrawImageRectWithImageFilter draws a source image rectangle with an image filter.
func (c *SkiaCanvas) DrawImageRectWithImageFilter(image *SkiaImage, srcX, srcY, srcWidth, srcHeight, dstX, dstY, dstWidth, dstHeight float32, imageFilter *SkiaImageFilter) error {
	if imageFilter == nil {
		return fmt.Errorf("image filter is required")
	}
	return c.DrawImageRectWithEffects(image, srcX, srcY, srcWidth, srcHeight, dstX, dstY, dstWidth, dstHeight, imageFilter, nil)
}

// DrawImageRectWithColorFilter draws a source image rectangle with a color filter.
func (c *SkiaCanvas) DrawImageRectWithColorFilter(image *SkiaImage, srcX, srcY, srcWidth, srcHeight, dstX, dstY, dstWidth, dstHeight float32, colorFilter *SkiaColorFilter) error {
	if colorFilter == nil {
		return fmt.Errorf("color filter is required")
	}
	return c.DrawImageRectWithEffects(image, srcX, srcY, srcWidth, srcHeight, dstX, dstY, dstWidth, dstHeight, nil, colorFilter)
}
