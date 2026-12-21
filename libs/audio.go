package libs

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"runtime"
	"strings"
	"sync"

	"github.com/Zyko0/go-sdl3/mixer"
	"github.com/Zyko0/go-sdl3/sdl"
)

var (
	mixerLibraryOnce sync.Once
	mixerLibraryErr  error

	audioGlobalMu      sync.Mutex
	audioActiveEngines int
)

type AudioLibrary struct {
	assets fs.FS
}

type AudioEngine struct {
	mu     sync.Mutex
	mixer  *mixer.Mixer
	assets fs.FS
	sounds map[*AudioSound]struct{}
	closed bool
}

type AudioSound struct {
	mu         sync.Mutex
	engine     *AudioEngine
	audio      *mixer.Audio
	track      *mixer.Track
	sourceData []byte
	destroyed  bool
}

func NewAudioLibrary(assets fs.FS) *AudioLibrary {
	return &AudioLibrary{assets: assets}
}

func (library *AudioLibrary) Open() (*AudioEngine, error) {
	return openAudioEngine(library.assets)
}

func openAudioEngine(assets fs.FS) (*AudioEngine, error) {
	if err := ensureMixerLibrary(); err != nil {
		return nil, err
	}
	if err := acquireMixer(); err != nil {
		return nil, err
	}

	deviceMixer, err := mixer.CreateMixerDevice(sdl.AUDIO_DEVICE_DEFAULT_PLAYBACK, nil)
	if err != nil {
		releaseMixer()
		return nil, fmt.Errorf("audio: open default playback device: %w", err)
	}

	return &AudioEngine{
		mixer:  deviceMixer,
		assets: assets,
		sounds: make(map[*AudioSound]struct{}),
	}, nil
}

func ensureMixerLibrary() error {
	if runtime.GOOS == "android" || runtime.GOOS == "ios" || runtime.GOOS == "js" {
		return fmt.Errorf("audio: SDL3_mixer is not available on %s in this runtime build", runtime.GOOS)
	}
	if err := ensureSDLLibrary(); err != nil {
		return fmt.Errorf("audio: load SDL3: %w", err)
	}

	mixerLibraryOnce.Do(func() {
		mixerLibraryErr = mixer.LoadLibrary(mixer.Path())
	})
	if mixerLibraryErr != nil {
		return fmt.Errorf("audio: load SDL3_mixer (%s): %w", mixer.Path(), mixerLibraryErr)
	}
	return nil
}

func acquireMixer() error {
	audioGlobalMu.Lock()
	defer audioGlobalMu.Unlock()

	if audioActiveEngines == 0 {
		if err := mixer.Init(); err != nil {
			return fmt.Errorf("audio: initialize SDL3_mixer: %w", err)
		}
	}
	audioActiveEngines++
	return nil
}

func releaseMixer() {
	audioGlobalMu.Lock()
	defer audioGlobalMu.Unlock()

	if audioActiveEngines == 0 {
		return
	}
	audioActiveEngines--
	if audioActiveEngines == 0 {
		mixer.Quit()
	}
}

func (engine *AudioEngine) Load(path string) (*AudioSound, error) {
	return engine.load(path, false)
}

func (engine *AudioEngine) LoadPredecoded(path string) (*AudioSound, error) {
	return engine.load(path, true)
}

func (engine *AudioEngine) load(path string, predecode bool) (*AudioSound, error) {
	if engine == nil {
		return nil, fmt.Errorf("audio: engine is nil")
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, fmt.Errorf("audio: audio path cannot be empty")
	}

	engine.mu.Lock()
	defer engine.mu.Unlock()
	if engine.closed || engine.mixer == nil {
		return nil, fmt.Errorf("audio: engine is closed")
	}

	var (
		decodedAudio *mixer.Audio
		sourceData   []byte
		fromAssets   bool
		err          error
	)

	if engine.assets != nil && fs.ValidPath(path) {
		sourceData, err = fs.ReadFile(engine.assets, path)
		if err == nil {
			fromAssets = true
			stream, streamErr := sdl.IOFromConstMem(sourceData)
			if streamErr != nil {
				return nil, fmt.Errorf("audio: open embedded asset %q: %w", path, streamErr)
			}
			decodedAudio, err = engine.mixer.LoadAudio_IO(stream, predecode, true)
			if err != nil {
				return nil, fmt.Errorf("audio: decode embedded asset %q: %w", path, err)
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("audio: read embedded asset %q: %w", path, err)
		}
	}

	if !fromAssets {
		decodedAudio, err = engine.mixer.LoadAudio(path, predecode)
		if err != nil {
			return nil, fmt.Errorf("audio: load %q: %w", path, err)
		}
	}

	track, err := engine.mixer.CreateTrack()
	if err != nil {
		decodedAudio.Destroy()
		return nil, fmt.Errorf("audio: create playback track: %w", err)
	}
	if err := track.SetAudio(decodedAudio); err != nil {
		track.Destroy()
		decodedAudio.Destroy()
		return nil, fmt.Errorf("audio: assign sound to playback track: %w", err)
	}
	if err := track.SetTag("infrared.all"); err != nil {
		track.Destroy()
		decodedAudio.Destroy()
		return nil, fmt.Errorf("audio: tag playback track: %w", err)
	}

	sound := &AudioSound{
		engine:     engine,
		audio:      decodedAudio,
		track:      track,
		sourceData: sourceData,
	}
	engine.sounds[sound] = struct{}{}
	runtime.KeepAlive(sourceData)
	return sound, nil
}

func (engine *AudioEngine) SetVolume(volume float64) error {
	if engine == nil {
		return fmt.Errorf("audio: engine is nil")
	}
	if math.IsNaN(volume) || math.IsInf(volume, 0) || volume < 0 || volume > 1 {
		return fmt.Errorf("audio: volume must be between 0 and 1")
	}

	engine.mu.Lock()
	defer engine.mu.Unlock()
	if engine.closed || engine.mixer == nil {
		return fmt.Errorf("audio: engine is closed")
	}
	return engine.mixer.SetTagGain("infrared.all", float32(volume))
}

func (engine *AudioEngine) Close() error {
	if engine == nil {
		return nil
	}

	engine.mu.Lock()
	if engine.closed {
		engine.mu.Unlock()
		return nil
	}
	engine.closed = true
	deviceMixer := engine.mixer
	engine.mixer = nil

	sounds := make([]*AudioSound, 0, len(engine.sounds))
	for sound := range engine.sounds {
		sounds = append(sounds, sound)
	}
	clear(engine.sounds)
	engine.mu.Unlock()

	for _, sound := range sounds {
		sound.destroyInternal()
	}
	if deviceMixer != nil {
		deviceMixer.Destroy()
		releaseMixer()
	}
	return nil
}

func (sound *AudioSound) Play() error {
	return sound.PlayWithLoops(0)
}

func (sound *AudioSound) PlayLooped() error {
	return sound.PlayWithLoops(-1)
}

func (sound *AudioSound) PlayWithLoops(loops int32) error {
	if loops < -1 {
		return fmt.Errorf("audio: loops must be -1 or greater")
	}

	sound.mu.Lock()
	defer sound.mu.Unlock()
	if sound.destroyed || sound.track == nil {
		return fmt.Errorf("audio: sound is destroyed")
	}
	if err := sound.track.SetLoops(loops); err != nil {
		return fmt.Errorf("audio: set loop count: %w", err)
	}
	if err := sound.track.Play(0); err != nil {
		return fmt.Errorf("audio: play sound: %w", err)
	}
	return nil
}

func (sound *AudioSound) Stop() error {
	return sound.withTrack("stop", func(track *mixer.Track) error {
		return track.Stop(0)
	})
}

func (sound *AudioSound) Pause() error {
	return sound.withTrack("pause", func(track *mixer.Track) error {
		return track.Pause()
	})
}

func (sound *AudioSound) Resume() error {
	return sound.withTrack("resume", func(track *mixer.Track) error {
		return track.Resume()
	})
}

func (sound *AudioSound) SetVolume(volume float64) error {
	if math.IsNaN(volume) || math.IsInf(volume, 0) || volume < 0 || volume > 1 {
		return fmt.Errorf("audio: volume must be between 0 and 1")
	}
	return sound.withTrack("set volume", func(track *mixer.Track) error {
		return track.SetGain(float32(volume))
	})
}

func (sound *AudioSound) Volume() float64 {
	sound.mu.Lock()
	defer sound.mu.Unlock()
	if sound.destroyed || sound.track == nil {
		return 0
	}
	return float64(sound.track.Gain())
}

func (sound *AudioSound) SetPitch(ratio float64) error {
	if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio < 0.1 || ratio > 4 {
		return fmt.Errorf("audio: pitch ratio must be between 0.1 and 4")
	}
	return sound.withTrack("set pitch", func(track *mixer.Track) error {
		return track.SetFrequencyRatio(float32(ratio))
	})
}

func (sound *AudioSound) IsPlaying() bool {
	sound.mu.Lock()
	defer sound.mu.Unlock()
	return !sound.destroyed && sound.track != nil && sound.track.Playing()
}

func (sound *AudioSound) IsPaused() bool {
	sound.mu.Lock()
	defer sound.mu.Unlock()
	return !sound.destroyed && sound.track != nil && sound.track.Paused()
}

func (sound *AudioSound) DurationMilliseconds() (int64, error) {
	sound.mu.Lock()
	defer sound.mu.Unlock()
	if sound.destroyed || sound.audio == nil {
		return 0, fmt.Errorf("audio: sound is destroyed")
	}

	var spec sdl.AudioSpec
	if err := sound.audio.Format(&spec); err != nil {
		return 0, fmt.Errorf("audio: get sound format: %w", err)
	}
	if spec.Freq <= 0 {
		return 0, fmt.Errorf("audio: sound has an invalid sample rate")
	}
	return mixer.FramesToMS(spec.Freq, sound.audio.Duration()), nil
}

func (sound *AudioSound) Destroy() error {
	if sound == nil {
		return nil
	}
	sound.destroyInternal()
	if sound.engine != nil {
		sound.engine.mu.Lock()
		delete(sound.engine.sounds, sound)
		sound.engine.mu.Unlock()
	}
	return nil
}

func (sound *AudioSound) IsDestroyed() bool {
	if sound == nil {
		return true
	}
	sound.mu.Lock()
	defer sound.mu.Unlock()
	return sound.destroyed
}

func (sound *AudioSound) withTrack(operation string, callback func(*mixer.Track) error) error {
	if sound == nil {
		return fmt.Errorf("audio: sound is nil")
	}
	sound.mu.Lock()
	defer sound.mu.Unlock()
	if sound.destroyed || sound.track == nil {
		return fmt.Errorf("audio: cannot %s a destroyed sound", operation)
	}
	if err := callback(sound.track); err != nil {
		return fmt.Errorf("audio: %s: %w", operation, err)
	}
	return nil
}

func (sound *AudioSound) destroyInternal() {
	if sound == nil {
		return
	}
	sound.mu.Lock()
	defer sound.mu.Unlock()
	if sound.destroyed {
		return
	}
	sound.destroyed = true
	if sound.track != nil {
		sound.track.Destroy()
		sound.track = nil
	}
	if sound.audio != nil {
		sound.audio.Destroy()
		sound.audio = nil
	}
	sound.sourceData = nil
}
