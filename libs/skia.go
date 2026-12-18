//go:build !android

package libs

import (
	"fmt"
	"os"
	"sync"

	goskia "github.com/hoonfeng/goskia/skia"
)

var skiaInitOnce sync.Once

func ensureSkiaInitialized() {
	skiaInitOnce.Do(goskia.Init)
}

type Skia struct{}

func (Skia) Init() {
	ensureSkiaInitialized()
}

func (Skia) NewCanvas(width, height int) (*SkiaCanvas, error) {
	ensureSkiaInitialized()
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("Skia canvas dimensions must be positive")
	}

	surface, err := goskia.NewRasterSurfaceN32Premul(width, height)
	if err != nil {
		return nil, err
	}

	return &SkiaCanvas{
		surface: surface,
		canvas:  surface.Canvas(),
	}, nil
}

type SkiaCanvas struct {
	mu       sync.RWMutex
	surface  *goskia.Surface
	canvas   *goskia.Canvas
	released bool
}

func (c *SkiaCanvas) withCanvas(fn func(*goskia.Canvas) error) error {
	if c == nil {
		return fmt.Errorf("Skia canvas is nil")
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.released || c.surface == nil || c.canvas == nil || !c.surface.IsValid() {
		return fmt.Errorf("Skia canvas has been released")
	}
	return fn(c.canvas)
}

func (c *SkiaCanvas) pixelsForSDL() (width, height int, pixels []byte, err error) {
	if c == nil {
		return 0, 0, nil, fmt.Errorf("Skia canvas is nil")
	}

	c.mu.RLock()
	defer c.mu.RUnlock()

	if c.released || c.surface == nil || !c.surface.IsValid() {
		return 0, 0, nil, fmt.Errorf("Skia canvas has been released")
	}

	width, height = c.surface.Width(), c.surface.Height()
	image := c.surface.Snapshot()
	if image == nil {
		return 0, 0, nil, fmt.Errorf("Skia snapshot failed")
	}
	defer image.Release()

	pixels, err = image.ReadPixels()
	if err != nil {
		return 0, 0, nil, err
	}
	return width, height, pixels, nil
}

func (c *SkiaCanvas) Clear(red, green, blue, alpha uint8) error {
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		canvas.Clear(goskia.RGBA(red, green, blue, alpha))
		return nil
	})
}

func (c *SkiaCanvas) DrawRect(x, y, width, height float32, red, green, blue, alpha uint8) error {
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		paint := goskia.NewPaint()
		defer paint.Release()
		paint.SetColor(goskia.RGBA(red, green, blue, alpha))

		rect := goskia.Rect{
			Left:   x,
			Top:    y,
			Right:  x + width,
			Bottom: y + height,
		}
		canvas.DrawRect(rect, paint)
		return nil
	})
}

func (c *SkiaCanvas) DrawCircle(x, y, radius float32, red, green, blue, alpha uint8) error {
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		paint := goskia.NewPaint()
		defer paint.Release()
		paint.SetColor(goskia.RGBA(red, green, blue, alpha))
		canvas.DrawCircle(x, y, radius, paint)
		return nil
	})
}

func (c *SkiaCanvas) Width() int {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.released || c.surface == nil {
		return 0
	}
	return c.surface.Width()
}

func (c *SkiaCanvas) Height() int {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.released || c.surface == nil {
		return 0
	}
	return c.surface.Height()
}

func (c *SkiaCanvas) EncodePNG() ([]byte, error) {
	if c == nil {
		return nil, fmt.Errorf("Skia canvas is nil")
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.released || c.surface == nil || !c.surface.IsValid() {
		return nil, fmt.Errorf("Skia canvas has been released")
	}
	return c.surface.EncodePNG()
}

func (c *SkiaCanvas) SavePNG(path string) error {
	data, err := c.EncodePNG()
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

func (c *SkiaCanvas) Release() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.released {
		return
	}
	if c.surface != nil {
		c.surface.Release()
	}
	c.surface = nil
	c.canvas = nil
	c.released = true
}

func (c *SkiaCanvas) IsReleased() bool {
	if c == nil {
		return true
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.released
}
