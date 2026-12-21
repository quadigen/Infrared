//go:build android || ios || freebsd

package libs

import "errors"

var errSkiaEffectsUnavailable = errors.New("Skia image effects are unavailable because the Skia backend is not bundled")

type SkiaImageFilter struct{}
type SkiaColorFilter struct{}

func (*SkiaImageFilter) Release()         {}
func (*SkiaImageFilter) IsReleased() bool { return true }
func (*SkiaColorFilter) Release()         {}
func (*SkiaColorFilter) IsReleased() bool { return true }

func (Skia) NewBlurImageFilter(sigmaX, sigmaY float32) (*SkiaImageFilter, error) {
	return nil, errSkiaEffectsUnavailable
}
func (Skia) NewDropShadowImageFilter(dx, dy, sigmaX, sigmaY float32, red, green, blue, alpha uint8) (*SkiaImageFilter, error) {
	return nil, errSkiaEffectsUnavailable
}
func (Skia) NewDropShadowOnlyImageFilter(dx, dy, sigmaX, sigmaY float32, red, green, blue, alpha uint8) (*SkiaImageFilter, error) {
	return nil, errSkiaEffectsUnavailable
}
func (Skia) NewOffsetImageFilter(dx, dy float32) (*SkiaImageFilter, error) {
	return nil, errSkiaEffectsUnavailable
}
func (Skia) NewDistantLitDiffuseImageFilter(directionX, directionY, directionZ float32, red, green, blue, alpha uint8, surfaceScale, kd float32) (*SkiaImageFilter, error) {
	return nil, errSkiaEffectsUnavailable
}
func (Skia) NewPointLitDiffuseImageFilter(locationX, locationY, locationZ float32, red, green, blue, alpha uint8, surfaceScale, kd float32) (*SkiaImageFilter, error) {
	return nil, errSkiaEffectsUnavailable
}
func (Skia) NewSpotLitDiffuseImageFilter(locationX, locationY, locationZ, targetX, targetY, targetZ, specularExponent, cutoffAngle float32, red, green, blue, alpha uint8, surfaceScale, kd float32) (*SkiaImageFilter, error) {
	return nil, errSkiaEffectsUnavailable
}
func (Skia) NewDistantLitSpecularImageFilter(directionX, directionY, directionZ float32, red, green, blue, alpha uint8, surfaceScale, ks, shininess float32) (*SkiaImageFilter, error) {
	return nil, errSkiaEffectsUnavailable
}
func (Skia) NewPointLitSpecularImageFilter(locationX, locationY, locationZ float32, red, green, blue, alpha uint8, surfaceScale, ks, shininess float32) (*SkiaImageFilter, error) {
	return nil, errSkiaEffectsUnavailable
}
func (Skia) NewSpotLitSpecularImageFilter(locationX, locationY, locationZ, targetX, targetY, targetZ, specularExponent, cutoffAngle float32, red, green, blue, alpha uint8, surfaceScale, ks, shininess float32) (*SkiaImageFilter, error) {
	return nil, errSkiaEffectsUnavailable
}
func (Skia) NewColorFilterImageFilter(colorFilter *SkiaColorFilter) (*SkiaImageFilter, error) {
	return nil, errSkiaEffectsUnavailable
}
func (Skia) ComposeImageFilters(outer, inner *SkiaImageFilter) (*SkiaImageFilter, error) {
	return nil, errSkiaEffectsUnavailable
}

func (Skia) NewGrayscaleColorFilter() (*SkiaColorFilter, error) {
	return nil, errSkiaEffectsUnavailable
}
func (Skia) NewSepiaColorFilter() (*SkiaColorFilter, error) {
	return nil, errSkiaEffectsUnavailable
}
func (Skia) NewInvertColorFilter() (*SkiaColorFilter, error) {
	return nil, errSkiaEffectsUnavailable
}
func (Skia) NewSaturationColorFilter(saturation float32) (*SkiaColorFilter, error) {
	return nil, errSkiaEffectsUnavailable
}
func (Skia) NewBrightnessColorFilter(brightness float32) (*SkiaColorFilter, error) {
	return nil, errSkiaEffectsUnavailable
}
func (Skia) NewContrastColorFilter(contrast float32) (*SkiaColorFilter, error) {
	return nil, errSkiaEffectsUnavailable
}
func (Skia) NewTintColorFilter(red, green, blue uint8) (*SkiaColorFilter, error) {
	return nil, errSkiaEffectsUnavailable
}
func (Skia) NewBlendColorFilter(red, green, blue, alpha uint8, mode string) (*SkiaColorFilter, error) {
	return nil, errSkiaEffectsUnavailable
}
func (Skia) NewLightingColorFilter(mulRed, mulGreen, mulBlue, mulAlpha, addRed, addGreen, addBlue, addAlpha uint8) (*SkiaColorFilter, error) {
	return nil, errSkiaEffectsUnavailable
}
func (Skia) NewColorMatrixFilter(values []float32) (*SkiaColorFilter, error) {
	return nil, errSkiaEffectsUnavailable
}
func (Skia) ComposeColorFilters(outer, inner *SkiaColorFilter) (*SkiaColorFilter, error) {
	return nil, errSkiaEffectsUnavailable
}

func (*SkiaCanvas) DrawImageWithEffects(image *SkiaImage, x, y float32, imageFilter *SkiaImageFilter, colorFilter *SkiaColorFilter) error {
	return errSkiaEffectsUnavailable
}
func (*SkiaCanvas) DrawImageRectWithEffects(image *SkiaImage, srcX, srcY, srcWidth, srcHeight, dstX, dstY, dstWidth, dstHeight float32, imageFilter *SkiaImageFilter, colorFilter *SkiaColorFilter) error {
	return errSkiaEffectsUnavailable
}

func (*SkiaCanvas) DrawImageWithImageFilter(image *SkiaImage, x, y float32, imageFilter *SkiaImageFilter) error {
	return errSkiaEffectsUnavailable
}
func (*SkiaCanvas) DrawImageWithColorFilter(image *SkiaImage, x, y float32, colorFilter *SkiaColorFilter) error {
	return errSkiaEffectsUnavailable
}
func (*SkiaCanvas) DrawImageRectWithImageFilter(image *SkiaImage, srcX, srcY, srcWidth, srcHeight, dstX, dstY, dstWidth, dstHeight float32, imageFilter *SkiaImageFilter) error {
	return errSkiaEffectsUnavailable
}
func (*SkiaCanvas) DrawImageRectWithColorFilter(image *SkiaImage, srcX, srcY, srcWidth, srcHeight, dstX, dstY, dstWidth, dstHeight float32, colorFilter *SkiaColorFilter) error {
	return errSkiaEffectsUnavailable
}
