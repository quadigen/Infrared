//go:build !android && !ios && !freebsd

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

type SkiaImage struct {
	mu       sync.RWMutex
	image    *goskia.Image
	released bool
}

type SkiaPath struct {
	mu       sync.RWMutex
	path     *goskia.Path
	released bool
}

func (Skia) LoadImage(path string) (*SkiaImage, error) {
	ensureSkiaInitialized()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read image %q: %w", path, err)
	}
	return decodeSkiaImage(data)
}

func (Skia) DecodeImage(encoded string) (*SkiaImage, error) {
	ensureSkiaInitialized()
	return decodeSkiaImage([]byte(encoded))
}

func decodeSkiaImage(encoded []byte) (*SkiaImage, error) {
	image, err := goskia.DecodeImage(encoded)
	if err != nil {
		return nil, err
	}
	return &SkiaImage{image: image}, nil
}

func (Skia) NewPath() (*SkiaPath, error) {
	ensureSkiaInitialized()
	return &SkiaPath{path: goskia.NewPath()}, nil
}

func (i *SkiaImage) withImage(fn func(*goskia.Image) error) error {
	if i == nil {
		return fmt.Errorf("Skia image is nil")
	}
	i.mu.RLock()
	defer i.mu.RUnlock()
	if i.released || i.image == nil {
		return fmt.Errorf("Skia image has been released")
	}
	return fn(i.image)
}

func (i *SkiaImage) Width() int {
	if i == nil {
		return 0
	}
	i.mu.RLock()
	defer i.mu.RUnlock()
	if i.released || i.image == nil {
		return 0
	}
	return i.image.Width()
}

func (i *SkiaImage) Height() int {
	if i == nil {
		return 0
	}
	i.mu.RLock()
	defer i.mu.RUnlock()
	if i.released || i.image == nil {
		return 0
	}
	return i.image.Height()
}

func (i *SkiaImage) EncodePNG() ([]byte, error) {
	var encoded []byte
	err := i.withImage(func(image *goskia.Image) error {
		var err error
		encoded, err = image.Encode(goskia.EncodedFormatPNG, 100)
		return err
	})
	return encoded, err
}

func (i *SkiaImage) SavePNG(path string) error {
	encoded, err := i.EncodePNG()
	if err != nil {
		return err
	}
	return os.WriteFile(path, encoded, 0o644)
}

func (i *SkiaImage) Release() {
	if i == nil {
		return
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if !i.released {
		if i.image != nil {
			i.image.Release()
			i.image = nil
		}
		i.released = true
	}
}

func (i *SkiaImage) IsReleased() bool {
	if i == nil {
		return true
	}
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.released
}

func (p *SkiaPath) withPath(fn func(*goskia.Path) error) error {
	if p == nil {
		return fmt.Errorf("Skia path is nil")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.released || p.path == nil {
		return fmt.Errorf("Skia path has been released")
	}
	return fn(p.path)
}

func (p *SkiaPath) MoveTo(x, y float32) error {
	return p.withPath(func(path *goskia.Path) error { path.MoveTo(x, y); return nil })
}

func (p *SkiaPath) LineTo(x, y float32) error {
	return p.withPath(func(path *goskia.Path) error { path.LineTo(x, y); return nil })
}

func (p *SkiaPath) QuadTo(cx, cy, x, y float32) error {
	return p.withPath(func(path *goskia.Path) error { path.QuadTo(cx, cy, x, y); return nil })
}

func (p *SkiaPath) CubicTo(cx1, cy1, cx2, cy2, x, y float32) error {
	return p.withPath(func(path *goskia.Path) error { path.CubicTo(cx1, cy1, cx2, cy2, x, y); return nil })
}

func (p *SkiaPath) Close() error {
	return p.withPath(func(path *goskia.Path) error { path.Close(); return nil })
}

func (p *SkiaPath) AddRect(x, y, width, height float32) error {
	return p.withPath(func(path *goskia.Path) error {
		path.AddRect(goskia.Rect{Left: x, Top: y, Right: x + width, Bottom: y + height}, goskia.PathDirectionCW)
		return nil
	})
}

func (p *SkiaPath) AddCircle(x, y, radius float32) error {
	return p.withPath(func(path *goskia.Path) error {
		path.AddCircle(x, y, radius, goskia.PathDirectionCW)
		return nil
	})
}

func (p *SkiaPath) Reset() error {
	return p.withPath(func(path *goskia.Path) error { path.Reset(); return nil })
}

func (p *SkiaPath) Contains(x, y float32) (bool, error) {
	var contains bool
	err := p.withPath(func(path *goskia.Path) error { contains = path.Contains(x, y); return nil })
	return contains, err
}

func (p *SkiaPath) PointCount() int {
	if p == nil {
		return 0
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.released || p.path == nil {
		return 0
	}
	return p.path.CountPoints()
}

func (p *SkiaPath) Release() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.released {
		if p.path != nil {
			p.path.Release()
			p.path = nil
		}
		p.released = true
	}
}

func (p *SkiaPath) IsReleased() bool {
	if p == nil {
		return true
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.released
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

func (c *SkiaCanvas) Snapshot() (*SkiaImage, error) {
	if c == nil {
		return nil, fmt.Errorf("Skia canvas is nil")
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.released || c.surface == nil || !c.surface.IsValid() {
		return nil, fmt.Errorf("Skia canvas has been released")
	}
	image := c.surface.Snapshot()
	if image == nil {
		return nil, fmt.Errorf("Skia snapshot failed")
	}
	return &SkiaImage{image: image}, nil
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

func (c *SkiaCanvas) DrawImage(image *SkiaImage, x, y float32) error {
	if image == nil {
		return fmt.Errorf("invalid Skia image")
	}
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		return image.withImage(func(source *goskia.Image) error {
			canvas.DrawImage(source, x, y, goskia.SamplingLinear, nil)
			return nil
		})
	})
}

func (c *SkiaCanvas) DrawImageRect(image *SkiaImage, srcX, srcY, srcWidth, srcHeight, dstX, dstY, dstWidth, dstHeight float32) error {
	if image == nil {
		return fmt.Errorf("invalid Skia image")
	}
	if srcWidth <= 0 || srcHeight <= 0 || dstWidth <= 0 || dstHeight <= 0 {
		return fmt.Errorf("image source and destination dimensions must be positive")
	}
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		return image.withImage(func(source *goskia.Image) error {
			sourceRect := goskia.Rect{Left: srcX, Top: srcY, Right: srcX + srcWidth, Bottom: srcY + srcHeight}
			destinationRect := goskia.Rect{Left: dstX, Top: dstY, Right: dstX + dstWidth, Bottom: dstY + dstHeight}
			canvas.DrawImageRect(source, sourceRect, destinationRect, goskia.SamplingLinear, nil)
			return nil
		})
	})
}

func (c *SkiaCanvas) DrawPath(path *SkiaPath, red, green, blue, alpha uint8) error {
	return c.drawPath(path, red, green, blue, alpha, goskia.PaintStyleFill, 0)
}

func (c *SkiaCanvas) DrawPathStroke(path *SkiaPath, strokeWidth float32, red, green, blue, alpha uint8) error {
	if strokeWidth <= 0 {
		return fmt.Errorf("stroke width must be positive")
	}
	return c.drawPath(path, red, green, blue, alpha, goskia.PaintStyleStroke, strokeWidth)
}

func (c *SkiaCanvas) drawPath(path *SkiaPath, red, green, blue, alpha uint8, style goskia.PaintStyle, strokeWidth float32) error {
	if path == nil {
		return fmt.Errorf("invalid Skia path")
	}
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		return path.withPath(func(source *goskia.Path) error {
			paint := goskia.NewPaint()
			defer paint.Release()
			paint.SetColor(goskia.RGBA(red, green, blue, alpha))
			paint.SetAntialias(true)
			paint.SetStyle(style)
			if strokeWidth > 0 {
				paint.SetStrokeWidth(strokeWidth)
			}
			canvas.DrawPath(source, paint)
			return nil
		})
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

func (c *SkiaCanvas) DrawOval(x, y, width, height float32, red, green, blue, alpha uint8) error {
	if width <= 0 || height <= 0 {
		return fmt.Errorf("oval dimensions must be positive")
	}
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		paint := goskia.NewPaint()
		defer paint.Release()
		paint.SetColor(goskia.RGBA(red, green, blue, alpha))
		paint.SetAntialias(true)
		canvas.DrawOval(goskia.Rect{Left: x, Top: y, Right: x + width, Bottom: y + height}, paint)
		return nil
	})
}

func (c *SkiaCanvas) DrawColor(red, green, blue, alpha uint8) error {
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		canvas.DrawColor(goskia.RGBA(red, green, blue, alpha), goskia.BlendModeSrcOver)
		return nil
	})
}

func (c *SkiaCanvas) DrawRectStroke(x, y, width, height, strokeWidth float32, red, green, blue, alpha uint8) error {
	if width <= 0 || height <= 0 || strokeWidth <= 0 {
		return fmt.Errorf("rectangle and stroke dimensions must be positive")
	}
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		paint := goskia.NewPaint()
		defer paint.Release()
		paint.SetColor(goskia.RGBA(red, green, blue, alpha))
		paint.SetAntialias(true)
		paint.SetStyle(goskia.PaintStyleStroke)
		paint.SetStrokeWidth(strokeWidth)
		canvas.DrawRect(goskia.Rect{Left: x, Top: y, Right: x + width, Bottom: y + height}, paint)
		return nil
	})
}

func (c *SkiaCanvas) DrawCircleStroke(x, y, radius, strokeWidth float32, red, green, blue, alpha uint8) error {
	if radius <= 0 || strokeWidth <= 0 {
		return fmt.Errorf("circle radius and stroke width must be positive")
	}
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		paint := goskia.NewPaint()
		defer paint.Release()
		paint.SetColor(goskia.RGBA(red, green, blue, alpha))
		paint.SetAntialias(true)
		paint.SetStyle(goskia.PaintStyleStroke)
		paint.SetStrokeWidth(strokeWidth)
		canvas.DrawCircle(x, y, radius, paint)
		return nil
	})
}

func (c *SkiaCanvas) DrawLineWidth(x1, y1, x2, y2, strokeWidth float32, red, green, blue, alpha uint8) error {
	if strokeWidth <= 0 {
		return fmt.Errorf("stroke width must be positive")
	}
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		paint := goskia.NewPaint()
		defer paint.Release()
		paint.SetColor(goskia.RGBA(red, green, blue, alpha))
		paint.SetAntialias(true)
		paint.SetStyle(goskia.PaintStyleStroke)
		paint.SetStrokeWidth(strokeWidth)
		canvas.DrawLine(x1, y1, x2, y2, paint)
		return nil
	})
}

func (c *SkiaCanvas) DrawLinearGradientRect(x, y, width, height, startX, startY, endX, endY float32, startRed, startGreen, startBlue, startAlpha, endRed, endGreen, endBlue, endAlpha uint8) error {
	if width <= 0 || height <= 0 {
		return fmt.Errorf("gradient rectangle dimensions must be positive")
	}
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		shader := goskia.NewLinearGradient(
			goskia.Point{X: startX, Y: startY},
			goskia.Point{X: endX, Y: endY},
			[]goskia.Color{
				goskia.RGBA(startRed, startGreen, startBlue, startAlpha),
				goskia.RGBA(endRed, endGreen, endBlue, endAlpha),
			},
			nil,
			goskia.TileModeClamp,
		)
		if shader == nil {
			return fmt.Errorf("create Skia linear gradient")
		}
		defer shader.Release()
		paint := goskia.NewPaint()
		defer paint.Release()
		paint.SetAntialias(true)
		paint.SetShader(shader)
		canvas.DrawRect(goskia.Rect{Left: x, Top: y, Right: x + width, Bottom: y + height}, paint)
		return nil
	})
}

func (c *SkiaCanvas) DrawShadowRoundedRect(x, y, width, height, radius, offsetX, offsetY, blur float32, red, green, blue, alpha uint8) error {
	if width <= 0 || height <= 0 || radius < 0 || blur <= 0 {
		return fmt.Errorf("shadow rectangle dimensions and blur must be positive; radius cannot be negative")
	}
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		filter := goskia.NewBlurMaskFilter(goskia.BlurStyleNormal, blur)
		if filter == nil {
			return fmt.Errorf("create Skia blur filter")
		}
		defer filter.Release()
		paint := goskia.NewPaint()
		defer paint.Release()
		paint.SetColor(goskia.RGBA(red, green, blue, alpha))
		paint.SetAntialias(true)
		paint.SetMaskFilter(filter)
		canvas.Save()
		defer canvas.Restore()
		canvas.Translate(offsetX, offsetY)
		canvas.DrawRoundRect(goskia.Rect{Left: x, Top: y, Right: x + width, Bottom: y + height}, radius, radius, paint)
		return nil
	})
}

func (c *SkiaCanvas) Translate(x, y float32) error {
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		canvas.Translate(x, y)
		return nil
	})
}

func (c *SkiaCanvas) Scale(x, y float32) error {
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		canvas.Scale(x, y)
		return nil
	})
}

func (c *SkiaCanvas) Rotate(degrees float32) error {
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		canvas.Rotate(degrees)
		return nil
	})
}

func (c *SkiaCanvas) RotateAt(degrees, centerX, centerY float32) error {
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		canvas.Translate(centerX, centerY)
		canvas.Rotate(degrees)
		canvas.Translate(-centerX, -centerY)
		return nil
	})
}

func (c *SkiaCanvas) ClipRect(x, y, width, height float32) error {
	if width <= 0 || height <= 0 {
		return fmt.Errorf("clip rectangle dimensions must be positive")
	}
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		canvas.ClipRect(goskia.Rect{Left: x, Top: y, Right: x + width, Bottom: y + height}, goskia.ClipOpIntersect, true)
		return nil
	})
}

func (c *SkiaCanvas) ClipRoundedRect(x, y, width, height, radius float32) error {
	if width <= 0 || height <= 0 || radius < 0 {
		return fmt.Errorf("clip rectangle dimensions must be positive and radius must not be negative")
	}
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		rounded := goskia.NewRRect()
		defer rounded.Release()
		rounded.SetRectXY(goskia.Rect{Left: x, Top: y, Right: x + width, Bottom: y + height}, radius, radius)
		canvas.ClipRRect(rounded, goskia.ClipOpIntersect, true)
		return nil
	})
}

func (c *SkiaCanvas) ResetMatrix() error {
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		canvas.ResetMatrix()
		return nil
	})
}

func (c *SkiaCanvas) SaveCount() int {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.released || c.canvas == nil {
		return 0
	}
	return c.canvas.SaveCount()
}

func (c *SkiaCanvas) RestoreToCount(count int) error {
	if count < 1 {
		return fmt.Errorf("restore count must be at least 1")
	}
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		if count > canvas.SaveCount() {
			return fmt.Errorf("restore count %d exceeds current save count %d", count, canvas.SaveCount())
		}
		canvas.RestoreToCount(count)
		return nil
	})
}

func (c *SkiaCanvas) SaveLayerAlpha(x, y, width, height float32, alpha uint8) (int, error) {
	if width <= 0 || height <= 0 {
		return 0, fmt.Errorf("layer dimensions must be positive")
	}
	var count int
	err := c.withCanvas(func(canvas *goskia.Canvas) error {
		paint := goskia.NewPaint()
		defer paint.Release()
		paint.SetColor(goskia.RGBA(255, 255, 255, alpha))
		bounds := goskia.Rect{Left: x, Top: y, Right: x + width, Bottom: y + height}
		count = canvas.SaveLayer(&bounds, paint)
		return nil
	})
	return count, err
}

func (c *SkiaCanvas) DrawTextSize(text string, x, y, size float32, red, green, blue, alpha uint8) error {
	if size <= 0 {
		return fmt.Errorf("font size must be positive")
	}
	return c.withCanvas(func(canvas *goskia.Canvas) error {
		paint := goskia.NewPaint()
		defer paint.Release()
		paint.SetColor(goskia.RGBA(red, green, blue, alpha))
		font := goskia.NewFont(nil, size)
		defer font.Release()
		font.SetEdging(goskia.FontEdgingAntialias)
		canvas.DrawText(text, x, y, font, paint)
		return nil
	})
}

func (c *SkiaCanvas) MeasureText(text string, size float32) (float32, error) {
	if size <= 0 {
		return 0, fmt.Errorf("font size must be positive")
	}
	var width float32
	err := c.withCanvas(func(_ *goskia.Canvas) error {
		font := goskia.NewFont(nil, size)
		defer font.Release()
		paint := goskia.NewPaint()
		defer paint.Release()
		width, _ = font.MeasureText(text, paint)
		return nil
	})
	return width, err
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
