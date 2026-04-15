package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/faiface/beep"
	"github.com/faiface/beep/effects"
	"github.com/faiface/beep/flac"
	"github.com/faiface/beep/mp3"
	"github.com/faiface/beep/speaker"
	"github.com/faiface/beep/vorbis"
)

type PlayerState int

const (
	StateStopped PlayerState = iota
	StatePlaying
	StatePaused
)

const (
	volumeMin     = -4.0
	volumeMax     = 1.0
	volumeDefault = 0.0
	volumeStep    = 0.2
)

type AudioPlayer struct {
	mu       sync.Mutex
	state    PlayerState
	ctrl     *beep.Ctrl
	vol      *effects.Volume
	volLevel float64
	muted    bool
	format   beep.Format
	streamer beep.StreamSeekCloser
	file     *os.File
	path     string
	done     chan struct{}
	lastRate beep.SampleRate
}

func newAudioPlayer() *AudioPlayer {
	return &AudioPlayer{
		state:    StateStopped,
		done:     make(chan struct{}, 1),
		volLevel: volumeDefault,
	}
}

func (p *AudioPlayer) Load(path string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.closeCurrentLocked()

	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}

	ext := strings.ToLower(filepath.Ext(path))
	var streamer beep.StreamSeekCloser
	var format beep.Format

	switch ext {
	case ".mp3":
		streamer, format, err = mp3.Decode(f)
	case ".ogg":
		streamer, format, err = vorbis.Decode(f)
	case ".flac":
		streamer, format, err = flac.Decode(f)
	case ".m4b", ".m4a":
		f.Close() // ffmpegStreamer opens the file itself via ffmpeg
		f = nil
		var fs *ffmpegStreamer
		fs, format, err = newFFmpegStreamer(path)
		if err != nil {
			return fmt.Errorf("ffmpeg: %w", err)
		}
		streamer = fs
	default:
		f.Close()
		return fmt.Errorf("unsupported format: %s", ext)
	}
	if err != nil {
		if f != nil {
			f.Close()
		}
		return fmt.Errorf("decode: %w", err)
	}

	p.file = f
	p.streamer = streamer
	p.format = format
	p.path = path
	p.state = StateStopped

	if format.SampleRate != p.lastRate {
		if err := speaker.Init(format.SampleRate, format.SampleRate.N(time.Second/10)); err != nil {
			return fmt.Errorf("speaker init: %w", err)
		}
		p.lastRate = format.SampleRate
	}
	return nil
}

func (p *AudioPlayer) Play() {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.streamer == nil {
		return
	}

	if p.state == StatePlaying {
		return
	}

	if p.state == StatePaused && p.ctrl != nil {
		speaker.Lock()
		p.ctrl.Paused = false
		speaker.Unlock()
		p.state = StatePlaying
		return
	}

	p.done = make(chan struct{}, 1)
	doneCh := p.done

	p.vol = &effects.Volume{
		Streamer: p.streamer,
		Base:     2,
		Volume:   p.volLevel,
		Silent:   p.muted,
	}
	p.ctrl = &beep.Ctrl{Streamer: beep.Seq(p.vol, beep.Callback(func() {
		select {
		case doneCh <- struct{}{}:
		default:
		}
	})), Paused: false}

	speaker.Play(p.ctrl)
	p.state = StatePlaying
}

func (p *AudioPlayer) Pause() {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.state != StatePlaying || p.ctrl == nil {
		return
	}

	speaker.Lock()
	p.ctrl.Paused = true
	speaker.Unlock()
	p.state = StatePaused
}

func (p *AudioPlayer) TogglePlayPause() {
	p.mu.Lock()
	s := p.state
	p.mu.Unlock()

	if s == StatePlaying {
		p.Pause()
	} else {
		p.Play()
	}
}

func (p *AudioPlayer) Seek(d time.Duration) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.streamer == nil {
		return nil
	}

	pos := p.streamer.Position()
	delta := p.format.SampleRate.N(d)
	newPos := pos + delta

	if newPos < 0 {
		newPos = 0
	}
	if newPos >= p.streamer.Len() {
		newPos = p.streamer.Len() - 1
	}

	speaker.Lock()
	err := p.streamer.Seek(newPos)
	speaker.Unlock()
	return err
}

func (p *AudioPlayer) SeekTo(d time.Duration) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.streamer == nil {
		return nil
	}

	pos := p.format.SampleRate.N(d)
	if pos < 0 {
		pos = 0
	}
	if pos >= p.streamer.Len() {
		pos = p.streamer.Len() - 1
	}

	speaker.Lock()
	err := p.streamer.Seek(pos)
	speaker.Unlock()
	return err
}

func (p *AudioPlayer) Position() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.streamer == nil {
		return 0
	}
	return p.format.SampleRate.D(p.streamer.Position())
}

func (p *AudioPlayer) Duration() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.streamer == nil {
		return 0
	}
	return p.format.SampleRate.D(p.streamer.Len())
}

func (p *AudioPlayer) State() PlayerState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}

func (p *AudioPlayer) DoneCh() <-chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.done
}

func (p *AudioPlayer) AdjustVolume(delta float64) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.volLevel += delta
	if p.volLevel < volumeMin {
		p.volLevel = volumeMin
	}
	if p.volLevel > volumeMax {
		p.volLevel = volumeMax
	}

	if p.vol != nil {
		speaker.Lock()
		p.vol.Volume = p.volLevel
		speaker.Unlock()
	}
}

func (p *AudioPlayer) ToggleMute() {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.muted = !p.muted
	if p.vol != nil {
		speaker.Lock()
		p.vol.Silent = p.muted
		speaker.Unlock()
	}
}

func (p *AudioPlayer) Volume() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.volLevel
}

func (p *AudioPlayer) Muted() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.muted
}

func (p *AudioPlayer) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closeCurrentLocked()
}

func (p *AudioPlayer) closeCurrentLocked() {
	if p.ctrl != nil {
		speaker.Lock()
		p.ctrl.Paused = true
		speaker.Unlock()
		p.ctrl = nil
	}
	// Close done channel to unblock any waiting goroutines.
	// Safe because the ctrl is paused/nil so the beep.Callback won't fire.
	if p.done != nil {
		close(p.done)
		p.done = nil
	}
	if p.streamer != nil {
		p.streamer.Close()
		p.streamer = nil
	}
	if p.file != nil {
		p.file.Close()
		p.file = nil
	}
	p.state = StateStopped
}

func formatDuration(d time.Duration) string {
	d = d.Round(time.Second)
	h := d / time.Hour
	d -= h * time.Hour
	m := d / time.Minute
	d -= m * time.Minute
	s := d / time.Second

	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}
