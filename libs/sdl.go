package libs

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/Zyko0/go-sdl3/sdl"
)

var (
	sdlLoadOnce         sync.Once
	sdlLoadErr          error
	sdlVideoInitialized atomic.Bool
)

func ensureSDLLibrary() error {
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		return fmt.Errorf("SDL3 is not available in the current %s runtime build", runtime.GOOS)
	}
	sdlLoadOnce.Do(func() {
		sdlLoadErr = sdl.LoadLibrary(sdl.Path())
	})
	return sdlLoadErr
}

type SDL struct {
	Events      map[string]uint32
	WindowFlags map[string]uint64
}

func SdlLib() *SDL {
	return &SDL{
		Events: map[string]uint32{
			"QUIT":                      uint32(sdl.EVENT_QUIT),
			"WINDOW_RESIZED":            uint32(sdl.EVENT_WINDOW_RESIZED),
			"WINDOW_PIXEL_SIZE_CHANGED": uint32(sdl.EVENT_WINDOW_PIXEL_SIZE_CHANGED),
			"WINDOW_CLOSE_REQUESTED":    uint32(sdl.EVENT_WINDOW_CLOSE_REQUESTED),
			"KEY_DOWN":                  uint32(sdl.EVENT_KEY_DOWN),
			"KEY_UP":                    uint32(sdl.EVENT_KEY_UP),
			"TEXT_INPUT":                uint32(sdl.EVENT_TEXT_INPUT),
			"MOUSE_MOTION":              uint32(sdl.EVENT_MOUSE_MOTION),
			"MOUSE_BUTTON_DOWN":         uint32(sdl.EVENT_MOUSE_BUTTON_DOWN),
			"MOUSE_BUTTON_UP":           uint32(sdl.EVENT_MOUSE_BUTTON_UP),
			"MOUSE_WHEEL":               uint32(sdl.EVENT_MOUSE_WHEEL),
		},
		WindowFlags: map[string]uint64{
			"FULLSCREEN": uint64(sdl.WINDOW_FULLSCREEN),
			"HIDDEN":     uint64(sdl.WINDOW_HIDDEN),
			"BORDERLESS": uint64(sdl.WINDOW_BORDERLESS),
			"RESIZABLE":  uint64(sdl.WINDOW_RESIZABLE),
		},
	}
}

func (SDL) Init(flags ...uint32) error {
	if err := ensureSDLLibrary(); err != nil {
		return err
	}
	value := sdl.INIT_VIDEO
	if len(flags) > 0 {
		value = sdl.InitFlags(flags[0])
	}
	if err := sdl.Init(value); err != nil {
		return err
	}
	if value&sdl.INIT_VIDEO != 0 {
		sdlVideoInitialized.Store(true)
	}
	return nil
}

func (SDL) InitVideo() error {
	if err := ensureSDLLibrary(); err != nil {
		return err
	}
	if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
		return err
	}
	sdlVideoInitialized.Store(true)
	return nil
}

// PumpEvents updates SDL's internal event queue without consuming events.
// PollEvent and PollEvents remain responsible for retrieving queued events.
func (SDL) PumpEvents() error {
	if runtime.GOOS == "ios" {
		return fmt.Errorf("SDL3 is not available in the current iOS runtime build")
	}
	if runtime.GOOS == "android" || !sdlVideoInitialized.Load() {
		return nil
	}
	if err := ensureSDLLibrary(); err != nil {
		return err
	}
	sdl.PumpEvents()
	return nil
}

func (SDL) InitAudio() error {
	if err := ensureSDLLibrary(); err != nil {
		return err
	}
	return sdl.Init(sdl.INIT_AUDIO)
}

func (SDL) Quit() error {
	if err := ensureSDLLibrary(); err != nil {
		return err
	}
	sdl.Quit()
	sdlVideoInitialized.Store(false)
	return nil
}

func (SDL) CreateWindow(title string, width, height int, flags ...uint64) (*SDLWindow, error) {
	if err := ensureSDLLibrary(); err != nil {
		return nil, err
	}

	var windowFlags sdl.WindowFlags
	if len(flags) > 0 {
		windowFlags = sdl.WindowFlags(flags[0])
	}

	window, err := sdl.CreateWindow(title, width, height, windowFlags)
	if err != nil {
		return nil, err
	}
	return &SDLWindow{window: window}, nil
}

func (SDL) PollEvent() (*SDLEvent, error) {
	if err := ensureSDLLibrary(); err != nil {
		return nil, err
	}

	var event sdl.Event
	if !sdl.PollEvent(&event) {
		return nil, nil
	}
	return newSDLEvent(&event), nil
}

func (SDL) PollEvents() ([]*SDLEvent, error) {
	if err := ensureSDLLibrary(); err != nil {
		return nil, err
	}

	events := make([]*SDLEvent, 0, 8)
	for {
		var event sdl.Event
		if !sdl.PollEvent(&event) {
			break
		}
		events = append(events, newSDLEvent(&event))
	}
	return events, nil
}

func (SDL) Delay(milliseconds uint32) error {
	if err := ensureSDLLibrary(); err != nil {
		return err
	}
	sdl.Delay(milliseconds)
	return nil
}

func (SDL) TicksNS() (uint64, error) {
	if err := ensureSDLLibrary(); err != nil {
		return 0, err
	}
	return sdl.TicksNS(), nil
}

func (SDL) WasInit(flags uint32) (uint32, error) {
	if err := ensureSDLLibrary(); err != nil {
		return 0, err
	}
	return uint32(sdl.WasInit(sdl.InitFlags(flags))), nil
}

func (SDL) GetKeyboardState() ([]bool, error) {
	if err := ensureSDLLibrary(); err != nil {
		return nil, err
	}
	state := sdl.GetKeyboardState()
	result := make([]bool, len(state))
	copy(result, state)
	return result, nil
}

func (SDL) GetMouseState() (SDLMouseState, error) {
	if err := ensureSDLLibrary(); err != nil {
		return SDLMouseState{}, err
	}
	buttons, x, y := sdl.GetMouseState()
	return SDLMouseState{Buttons: uint32(buttons), X: x, Y: y}, nil
}

type SDLMouseState struct {
	Buttons uint32  `luau:"buttons"`
	X       float32 `luau:"x"`
	Y       float32 `luau:"y"`
}

type SDLEvent struct {
	Type      uint32  `luau:"type"`
	Timestamp uint64  `luau:"timestamp"`
	Name      string  `luau:"name"`
	WindowID  uint32  `luau:"windowID"`
	Data1     int32   `luau:"data1"`
	Data2     int32   `luau:"data2"`
	Key       int32   `luau:"key"`
	Scancode  int32   `luau:"scancode"`
	Modifiers uint16  `luau:"modifiers"`
	Down      bool    `luau:"down"`
	Repeat    bool    `luau:"repeat"`
	Text      string  `luau:"text"`
	X         float32 `luau:"x"`
	Y         float32 `luau:"y"`
	XRel      float32 `luau:"xrel"`
	YRel      float32 `luau:"yrel"`
	State     uint32  `luau:"state"`
	Button    uint8   `luau:"button"`
	Clicks    uint8   `luau:"clicks"`
	MouseX    float32 `luau:"mouseX"`
	MouseY    float32 `luau:"mouseY"`
}

func newSDLEvent(event *sdl.Event) *SDLEvent {
	if event == nil {
		return nil
	}

	result := &SDLEvent{
		Type: uint32(event.Type),
		Name: "unknown",
	}

	switch event.Type {
	case sdl.EVENT_QUIT:
		result.Name = "quit"
		if value := event.QuitEvent(); value != nil {
			result.Timestamp = value.Timestamp
		}

	case sdl.EVENT_WINDOW_RESIZED, sdl.EVENT_WINDOW_PIXEL_SIZE_CHANGED,
		sdl.EVENT_WINDOW_MOVED, sdl.EVENT_WINDOW_CLOSE_REQUESTED:
		result.Name = "window"
		if value := event.WindowEvent(); value != nil {
			result.WindowID = uint32(value.WindowID)
			result.Data1 = value.Data1
			result.Data2 = value.Data2
			result.Timestamp = value.Timestamp
		}

	case sdl.EVENT_KEY_DOWN, sdl.EVENT_KEY_UP:
		result.Name = "keyboard"
		if value := event.KeyboardEvent(); value != nil {
			result.WindowID = uint32(value.WindowID)
			result.Key = int32(value.Key)
			result.Scancode = int32(value.Scancode)
			result.Modifiers = uint16(value.Mod)
			result.Down = value.Down
			result.Repeat = value.Repeat
			result.Timestamp = value.Timestamp
		}

	case sdl.EVENT_TEXT_INPUT:
		result.Name = "textInput"
		if value := event.TextInputEvent(); value != nil {
			result.WindowID = uint32(value.WindowID)
			result.Text = value.Text
			result.Timestamp = value.Timestamp
		}

	case sdl.EVENT_MOUSE_MOTION:
		result.Name = "mouseMotion"
		if value := event.MouseMotionEvent(); value != nil {
			result.WindowID = uint32(value.WindowID)
			result.X = value.X
			result.Y = value.Y
			result.XRel = value.Xrel
			result.YRel = value.Yrel
			result.State = uint32(value.State)
			result.Timestamp = value.Timestamp
		}

	case sdl.EVENT_MOUSE_BUTTON_DOWN, sdl.EVENT_MOUSE_BUTTON_UP:
		result.Name = "mouseButton"
		if value := event.MouseButtonEvent(); value != nil {
			result.WindowID = uint32(value.WindowID)
			result.Button = value.Button
			result.Down = value.Down
			result.Clicks = value.Clicks
			result.X = value.X
			result.Y = value.Y
			result.Timestamp = value.Timestamp
		}

	case sdl.EVENT_MOUSE_WHEEL:
		result.Name = "mouseWheel"
		if value := event.MouseWheelEvent(); value != nil {
			result.WindowID = uint32(value.WindowID)
			result.X = value.X
			result.Y = value.Y
			result.MouseX = value.MouseX
			result.MouseY = value.MouseY
			result.Timestamp = value.Timestamp
		}
	}

	return result
}

type SDLWindow struct {
	mu        sync.RWMutex
	window    *sdl.Window
	destroyed bool
}

func (w *SDLWindow) withWindow(fn func(*sdl.Window) error) error {
	if w == nil {
		return fmt.Errorf("SDL window is nil")
	}
	w.mu.RLock()
	defer w.mu.RUnlock()

	if w.destroyed || w.window == nil {
		return fmt.Errorf("SDL window has been destroyed")
	}
	return fn(w.window)
}

func (w *SDLWindow) ID() (uint32, error) {
	var id uint32
	err := w.withWindow(func(window *sdl.Window) error {
		rawID, err := window.ID()
		id = uint32(rawID)
		return err
	})
	return id, err
}

func (w *SDLWindow) Title() (string, error) {
	var title string
	err := w.withWindow(func(window *sdl.Window) error {
		title = window.Title()
		return nil
	})
	return title, err
}

func (w *SDLWindow) GetSize() (int32, int32, error) {
	var width, height int32
	err := w.withWindow(func(window *sdl.Window) error {
		var err error
		width, height, err = window.Size()
		return err
	})
	return width, height, err
}

func (w *SDLWindow) SetTitle(title string) error {
	return w.withWindow(func(window *sdl.Window) error { return window.SetTitle(title) })
}

func (w *SDLWindow) SetIconPNG(data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("window icon PNG is empty")
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("decode window icon PNG: %w", err)
	}
	bounds := decoded.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return fmt.Errorf("window icon PNG has invalid dimensions %dx%d", width, height)
	}
	rgba := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(rgba, rgba.Bounds(), decoded, bounds.Min, draw.Src)
	return w.withWindow(func(window *sdl.Window) error {
		surface, err := sdl.CreateSurfaceFrom(width, height, sdl.PIXELFORMAT_RGBA32, rgba.Pix, rgba.Stride)
		if err != nil {
			return fmt.Errorf("create SDL window icon surface: %w", err)
		}
		defer surface.Destroy()
		err = window.SetIcon(surface)
		runtime.KeepAlive(rgba)
		return err
	})
}

func (w *SDLWindow) SetSize(width, height int32) error {
	return w.withWindow(func(window *sdl.Window) error { return window.SetSize(width, height) })
}

func (w *SDLWindow) Show() error {
	return w.withWindow(func(window *sdl.Window) error { return window.Show() })
}

func (w *SDLWindow) Hide() error {
	return w.withWindow(func(window *sdl.Window) error { return window.Hide() })
}

func (w *SDLWindow) SetResizable(enabled bool) error {
	return w.withWindow(func(window *sdl.Window) error { return window.SetResizable(enabled) })
}

func (w *SDLWindow) SetPosition(x, y int32) error {
	return w.withWindow(func(window *sdl.Window) error { return window.SetPosition(x, y) })
}

func (w *SDLWindow) GetPosition() (int32, int32, error) {
	var x, y int32
	err := w.withWindow(func(window *sdl.Window) error {
		var err error
		x, y, err = window.Position()
		return err
	})
	return x, y, err
}

func (w *SDLWindow) SetMinimumSize(width, height int32) error {
	return w.withWindow(func(window *sdl.Window) error { return window.SetMinimumSize(width, height) })
}

func (w *SDLWindow) SetMaximumSize(width, height int32) error {
	return w.withWindow(func(window *sdl.Window) error { return window.SetMaximumSize(width, height) })
}

func (w *SDLWindow) SetFullscreen(enabled bool) error {
	return w.withWindow(func(window *sdl.Window) error { return window.SetFullscreen(enabled) })
}

func (w *SDLWindow) Maximize() error {
	return w.withWindow(func(window *sdl.Window) error { return window.Maximize() })
}

func (w *SDLWindow) Minimize() error {
	return w.withWindow(func(window *sdl.Window) error { return window.Minimize() })
}

func (w *SDLWindow) Restore() error {
	return w.withWindow(func(window *sdl.Window) error { return window.Restore() })
}

func (w *SDLWindow) SetOpacity(opacity float32) error {
	return w.withWindow(func(window *sdl.Window) error { return window.SetOpacity(opacity) })
}

func (w *SDLWindow) StartTextInput() error {
	return w.withWindow(func(window *sdl.Window) error { return window.StartTextInput() })
}

func (w *SDLWindow) StopTextInput() error {
	return w.withWindow(func(window *sdl.Window) error { return window.StopTextInput() })
}

func (w *SDLWindow) Flags() (uint64, error) {
	var flags uint64
	err := w.withWindow(func(window *sdl.Window) error {
		flags = uint64(window.Flags())
		return nil
	})
	return flags, err
}

func (w *SDLWindow) CreateRenderer(name ...string) (*SDLRenderer, error) {
	rendererName := ""
	if len(name) > 0 {
		rendererName = name[0]
	}

	var renderer *sdl.Renderer
	err := w.withWindow(func(window *sdl.Window) error {
		var err error
		renderer, err = window.CreateRenderer(rendererName)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &SDLRenderer{renderer: renderer}, nil
}

func (w *SDLWindow) Destroy() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.destroyed && w.window != nil {
		w.window.Destroy()
		w.window = nil
		w.destroyed = true
	}
}

func (w *SDLWindow) IsDestroyed() bool {
	if w == nil {
		return true
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.destroyed
}

type SDLRenderer struct {
	mu                sync.RWMutex
	renderer          *sdl.Renderer
	skiaTexture       *sdl.Texture
	skiaTextureWidth  int
	skiaTextureHeight int
	destroyed         bool
}

func (r *SDLRenderer) withRenderer(fn func(*sdl.Renderer) error) error {
	if r == nil {
		return fmt.Errorf("SDL renderer is nil")
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	if r.destroyed || r.renderer == nil {
		return fmt.Errorf("SDL renderer has been destroyed")
	}
	return fn(r.renderer)
}

func (r *SDLRenderer) SetDrawColor(red, green, blue, alpha uint8) error {
	return r.withRenderer(func(renderer *sdl.Renderer) error {
		return renderer.SetDrawColor(red, green, blue, alpha)
	})
}

func (r *SDLRenderer) Clear() error {
	return r.withRenderer(func(renderer *sdl.Renderer) error { return renderer.Clear() })
}

func (r *SDLRenderer) FillRect(x, y, width, height float32) error {
	return r.withRenderer(func(renderer *sdl.Renderer) error {
		rect := sdl.FRect{X: x, Y: y, W: width, H: height}
		return renderer.RenderFillRect(&rect)
	})
}

func (r *SDLRenderer) DrawRect(x, y, width, height float32) error {
	return r.withRenderer(func(renderer *sdl.Renderer) error {
		rect := sdl.FRect{X: x, Y: y, W: width, H: height}
		return renderer.RenderRect(&rect)
	})
}

func (r *SDLRenderer) DrawLine(x1, y1, x2, y2 float32) error {
	return r.withRenderer(func(renderer *sdl.Renderer) error {
		return renderer.RenderLine(x1, y1, x2, y2)
	})
}

func (r *SDLRenderer) Present() error {
	return r.withRenderer(func(renderer *sdl.Renderer) error { return renderer.Present() })
}

func (r *SDLRenderer) SetVSync(value int32) error {
	return r.withRenderer(func(renderer *sdl.Renderer) error { return renderer.SetVSync(value) })
}

func (r *SDLRenderer) GetOutputSize() (int32, int32, error) {
	var width, height int32
	err := r.withRenderer(func(renderer *sdl.Renderer) error {
		var err error
		width, height, err = renderer.RenderOutputSize()
		return err
	})
	return width, height, err
}

func (r *SDLRenderer) DebugText(x, y float32, text string) error {
	return r.withRenderer(func(renderer *sdl.Renderer) error {
		return renderer.DebugText(x, y, text)
	})
}

func (r *SDLRenderer) DrawSkia(canvas *SkiaCanvas) error {
	width, height, pixels, err := canvas.pixelsForSDL()
	if err != nil {
		return err
	}
	if width <= 0 || height <= 0 || int64(width)*4 > int64(^uint32(0)>>1) {
		return fmt.Errorf("invalid Skia canvas dimensions %dx%d", width, height)
	}
	if expected := width * height * 4; len(pixels) != expected {
		return fmt.Errorf("Skia pixel buffer has %d bytes; expected %d", len(pixels), expected)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.destroyed || r.renderer == nil {
		return fmt.Errorf("SDL renderer has been destroyed")
	}

	if r.skiaTexture == nil || r.skiaTextureWidth != width || r.skiaTextureHeight != height {
		texture, createErr := r.renderer.CreateTexture(
			sdl.PIXELFORMAT_RGBA32,
			sdl.TEXTUREACCESS_STREAMING,
			width,
			height,
		)
		if createErr != nil {
			return fmt.Errorf("create SDL texture for Skia canvas: %w", createErr)
		}
		if blendErr := texture.SetBlendMode(sdl.BLENDMODE_BLEND_PREMULTIPLIED); blendErr != nil {
			texture.Destroy()
			return fmt.Errorf("set SDL Skia texture blend mode: %w", blendErr)
		}
		if r.skiaTexture != nil {
			r.skiaTexture.Destroy()
		}
		r.skiaTexture = texture
		r.skiaTextureWidth = width
		r.skiaTextureHeight = height
	}

	if err := r.skiaTexture.Update(nil, pixels, int32(width*4)); err != nil {
		return fmt.Errorf("upload Skia pixels to SDL texture: %w", err)
	}

	outputWidth, outputHeight, err := r.renderer.RenderOutputSize()
	if err != nil {
		return fmt.Errorf("get SDL render output size: %w", err)
	}
	if outputWidth <= 0 || outputHeight <= 0 {
		return fmt.Errorf("SDL render output has invalid size %dx%d", outputWidth, outputHeight)
	}

	destination := sdl.FRect{
		X: 0,
		Y: 0,
		W: float32(outputWidth),
		H: float32(outputHeight),
	}
	if err := r.renderer.RenderTexture(r.skiaTexture, nil, &destination); err != nil {
		return fmt.Errorf("draw Skia texture with SDL: %w", err)
	}
	return nil
}

func (r *SDLRenderer) Destroy() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.destroyed && r.renderer != nil {
		if r.skiaTexture != nil {
			r.skiaTexture.Destroy()
			r.skiaTexture = nil
		}
		r.renderer.Destroy()
		r.renderer = nil
		r.destroyed = true
	}
}

func (r *SDLRenderer) IsDestroyed() bool {
	if r == nil {
		return true
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.destroyed
}
