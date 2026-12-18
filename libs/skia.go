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

func (c *SkiaCanvas) DrawText(text string, x, y float32, red, green, blue, alpha uint8) error {
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		paint := goskia.NewPaint()
		defer paint.Release()
		paint.SetColor(goskia.RGBA(red, green, blue, alpha))

		font := goskia.NewFont(nil, 24)
		defer font.Release()
		font.SetEdging(goskia.FontEdgingAntialias)
		canvas.DrawText(text, x, y, font, paint)
		return nil
	})
}

func (c *SkiaCanvas) DrawLine(x1, y1, x2, y2 float32, red, green, blue, alpha uint8) error {
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		paint := goskia.NewPaint()
		defer paint.Release()
		paint.SetColor(goskia.RGBA(red, green, blue, alpha))
		paint.SetAntialias(true)
		paint.SetStyle(goskia.PaintStyleStroke)
		paint.SetStrokeWidth(2) // Default stroke width
		canvas.DrawLine(x1, y1, x2, y2, paint)
		return nil
	})
}

func (c *SkiaCanvas) DrawImage(image *goskia.Image, x, y float32) error {
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		if image == nil {
			return fmt.Errorf("invalid Skia image")
		}
		canvas.DrawImage(image, x, y, goskia.SamplingLinear, nil)
		return nil
	})
}

func (c *SkiaCanvas) DrawImageRect(image *goskia.Image, srcRect, dstRect goskia.Rect) error {
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		if image == nil {
			return fmt.Errorf("invalid Skia image")
		}
		canvas.DrawImageRect(image, srcRect, dstRect, goskia.SamplingLinear, nil)
		return nil
	})
}

func (c *SkiaCanvas) DrawPath(path *goskia.Path, red, green, blue, alpha uint8) error {
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		if path == nil {
			return fmt.Errorf("invalid Skia path")
		}
		paint := goskia.NewPaint()
		defer paint.Release()
		paint.SetColor(goskia.RGBA(red, green, blue, alpha))
		paint.SetAntialias(true)
		canvas.DrawPath(path, paint)
		return nil
	})
}

func (c *SkiaCanvas) DrawPolygon(points []goskia.Point, red, green, blue, alpha uint8) error {
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		if len(points) < 3 {
			return fmt.Errorf("polygon must have at least 3 points")
		}
		path := goskia.NewPath()
		defer path.Release()
		path.MoveTo(points[0].X, points[0].Y)
		for _, pt := range points[1:] {
			path.LineTo(pt.X, pt.Y)
		}
		path.Close()
		paint := goskia.NewPaint()
		defer paint.Release()
		paint.SetColor(goskia.RGBA(red, green, blue, alpha))
		paint.SetAntialias(true)
		canvas.DrawPath(path, paint)
		return nil
	})
}

func (c *SkiaCanvas) DrawBezierCurve(p0, p1, p2, p3 goskia.Point, red, green, blue, alpha uint8) error {
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		path := goskia.NewPath()
		defer path.Release()
		path.MoveTo(p0.X, p0.Y)
		path.CubicTo(p1.X, p1.Y, p2.X, p2.Y, p3.X, p3.Y)
		paint := goskia.NewPaint()
		defer paint.Release()
		paint.SetColor(goskia.RGBA(red, green, blue, alpha))
		paint.SetAntialias(true)
		paint.SetStyle(goskia.PaintStyleStroke)
		paint.SetStrokeWidth(2)
		canvas.DrawPath(path, paint)
		return nil
	})
}

func (c *SkiaCanvas) DrawArc(center goskia.Point, radius float32, startAngle, sweepAngle float32, red, green, blue, alpha uint8) error {
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		paint := goskia.NewPaint()
		defer paint.Release()
		paint.SetColor(goskia.RGBA(red, green, blue, alpha))
		paint.SetAntialias(true)
		paint.SetStyle(goskia.PaintStyleStroke)
		paint.SetStrokeWidth(2)

		oval := goskia.Rect{
			Left:   center.X - radius,
			Top:    center.Y - radius,
			Right:  center.X + radius,
			Bottom: center.Y + radius,
		}
		canvas.DrawArc(oval, startAngle, sweepAngle, false, paint)
		return nil
	})
}

func (c *SkiaCanvas) DrawEllipse(center goskia.Point, radiusX, radiusY float32, red, green, blue, alpha uint8) error {
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		paint := goskia.NewPaint()
		defer paint.Release()
		paint.SetColor(goskia.RGBA(red, green, blue, alpha))
		paint.SetAntialias(true)
		oval := goskia.Rect{
			Left:   center.X - radiusX,
			Top:    center.Y - radiusY,
			Right:  center.X + radiusX,
			Bottom: center.Y + radiusY,
		}
		canvas.DrawOval(oval, paint)
		return nil
	})
}

func (c *SkiaCanvas) DrawRoundedRect(rect goskia.Rect, rx, ry float32, red, green, blue, alpha uint8) error {
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		paint := goskia.NewPaint()
		defer paint.Release()
		paint.SetColor(goskia.RGBA(red, green, blue, alpha))
		paint.SetAntialias(true)
		canvas.DrawRoundRect(rect, rx, ry, paint)
		return nil
	})
}

func (c *SkiaCanvas) Save() error {
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		canvas.Save()
		return nil
	})
}

func (c *SkiaCanvas) Restore() error {
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		canvas.Restore()
		return nil
	})
}

func (c *SkiaCanvas) DrawTextFont(text string, x, y float32, font *goskia.Font, red, green, blue, alpha uint8) error {
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		if font == nil {
			return fmt.Errorf("invalid Skia font")
		}
		paint := goskia.NewPaint()
		defer paint.Release()
		paint.SetColor(goskia.RGBA(red, green, blue, alpha))
		canvas.DrawText(text, x, y, font, paint)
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
