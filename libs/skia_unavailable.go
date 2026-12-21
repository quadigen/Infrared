//go:build android || ios || freebsd

package libs

import "errors"

var errSkiaUnavailable = errors.New("Skia is unavailable on this target: libSkiaSharp is not bundled")

type Skia struct{}

func (Skia) Init() {}

func (Skia) NewCanvas(width, height int) (*SkiaCanvas, error) {
	return nil, errSkiaUnavailable
}

func (Skia) LoadImage(path string) (*SkiaImage, error) {
	return nil, errSkiaUnavailable
}

func (Skia) DecodeImage(encoded string) (*SkiaImage, error) {
	return nil, errSkiaUnavailable
}

func (Skia) NewPath() (*SkiaPath, error) {
	return nil, errSkiaUnavailable
}

type SkiaCanvas struct{}
type SkiaImage struct{}
type SkiaPath struct{}

func (*SkiaCanvas) Snapshot() (*SkiaImage, error) {
	return nil, errSkiaUnavailable
}

func (*SkiaCanvas) pixelsForSDL() (int, int, []byte, error) {
	return 0, 0, nil, errSkiaUnavailable
}

func (*SkiaCanvas) Clear(red, green, blue, alpha uint8) error {
	return errSkiaUnavailable
}

func (*SkiaCanvas) DrawRect(x, y, width, height float32, red, green, blue, alpha uint8) error {
	return errSkiaUnavailable
}

func (*SkiaCanvas) DrawCircle(x, y, radius float32, red, green, blue, alpha uint8) error {
	return errSkiaUnavailable
}

func (*SkiaCanvas) Width() int  { return 0 }
func (*SkiaCanvas) Height() int { return 0 }

func (*SkiaCanvas) EncodePNG() ([]byte, error) {
	return nil, errSkiaUnavailable
}

func (*SkiaCanvas) SavePNG(path string) error {
	return errSkiaUnavailable
}

func (*SkiaCanvas) Release() {}

func (*SkiaCanvas) IsReleased() bool { return true }
