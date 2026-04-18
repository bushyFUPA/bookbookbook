package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"github.com/faiface/beep"
)

// ffmpegStreamer implements beep.StreamSeekCloser by spawning ffmpeg processes.
// Seeking kills the current process and restarts with -ss at the new offset.
type ffmpegStreamer struct {
	mu           sync.Mutex
	path         string
	format       beep.Format
	totalSamples int

	speed       float64 // atempo factor (1.0 = normal)
	seekBase    int     // original-audio sample position of last seek/start
	outputCount int     // samples read from ffmpeg output since last seek/start
	cmd         *exec.Cmd
	pipe        io.ReadCloser
	readBuf     []byte
}

// ffprobeInfo is the subset of ffprobe JSON output we need.
type ffprobeInfo struct {
	Streams []struct {
		CodecType  string `json:"codec_type"`
		SampleRate string `json:"sample_rate"`
		Channels   int    `json:"channels"`
	} `json:"streams"`
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
	Chapters []struct {
		StartTime string            `json:"start_time"`
		EndTime   string            `json:"end_time"`
		Tags      map[string]string `json:"tags"`
	} `json:"chapters"`
}

// Chapter represents a single chapter in an audio file.
type Chapter struct {
	Title string
	Start time.Duration
	End   time.Duration
}

func loadChapters(path string) ([]Chapter, error) {
	info, err := ffprobe(path)
	if err != nil {
		return nil, err
	}
	chapters := make([]Chapter, 0, len(info.Chapters))
	for i, c := range info.Chapters {
		start, _ := strconv.ParseFloat(c.StartTime, 64)
		end, _ := strconv.ParseFloat(c.EndTime, 64)
		title := c.Tags["title"]
		if title == "" {
			title = fmt.Sprintf("Chapter %d", i+1)
		}
		chapters = append(chapters, Chapter{
			Title: title,
			Start: time.Duration(start * float64(time.Second)),
			End:   time.Duration(end * float64(time.Second)),
		})
	}
	return chapters, nil
}

func newFFmpegStreamer(path string, speed float64) (*ffmpegStreamer, beep.Format, error) {
	info, err := ffprobe(path)
	if err != nil {
		return nil, beep.Format{}, fmt.Errorf("ffprobe: %w", err)
	}

	sampleRate := 44100
	channels := 2
	for _, s := range info.Streams {
		if s.CodecType == "audio" {
			if r, err := strconv.Atoi(s.SampleRate); err == nil && r > 0 {
				sampleRate = r
			}
			if s.Channels > 0 {
				channels = s.Channels
			}
			break
		}
	}

	durSec := 0.0
	if info.Format.Duration != "" {
		durSec, _ = strconv.ParseFloat(info.Format.Duration, 64)
	}
	totalSamples := int(math.Round(durSec * float64(sampleRate)))

	format := beep.Format{
		SampleRate:  beep.SampleRate(sampleRate),
		NumChannels: channels,
		Precision:   2,
	}

	if speed < 1.0 {
		speed = 1.0
	}

	s := &ffmpegStreamer{
		path:         path,
		format:       format,
		totalSamples: totalSamples,
		speed:        speed,
		readBuf:      make([]byte, 4096),
	}

	if err := s.startAt(0); err != nil {
		return nil, beep.Format{}, err
	}
	return s, format, nil
}

func ffprobe(path string) (*ffprobeInfo, error) {
	out, err := exec.Command("ffprobe",
		"-v", "quiet",
		"-print_format", "json",
		"-show_streams",
		"-show_format",
		"-show_chapters",
		path,
	).Output()
	if err != nil {
		return nil, err
	}
	var info ffprobeInfo
	if err := json.Unmarshal(out, &info); err != nil {
		return nil, err
	}
	return &info, nil
}

func (s *ffmpegStreamer) startAt(samplePos int) error {
	s.stopProcess()

	offsetSec := float64(samplePos) / float64(s.format.SampleRate)

	args := []string{
		"-v", "quiet",
		"-ss", strconv.FormatFloat(offsetSec, 'f', 6, 64),
		"-i", s.path,
	}
	if s.speed != 1.0 {
		args = append(args, "-filter:a", fmt.Sprintf("atempo=%.2f", s.speed))
	}
	args = append(args,
		"-f", "s16le",
		"-ar", strconv.Itoa(int(s.format.SampleRate)),
		"-ac", strconv.Itoa(s.format.NumChannels),
		"pipe:1",
	)
	cmd := exec.Command("ffmpeg", args...)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	s.cmd = cmd
	s.pipe = pipe
	s.seekBase = samplePos
	s.outputCount = 0
	return nil
}

func (s *ffmpegStreamer) stopProcess() {
	if s.cmd != nil {
		if s.cmd.Process != nil {
			s.cmd.Process.Kill()
		}
		s.cmd.Wait()
		s.cmd = nil
	}
	if s.pipe != nil {
		s.pipe.Close()
		s.pipe = nil
	}
}

// Stream implements beep.Streamer.
func (s *ffmpegStreamer) Stream(samples [][2]float64) (n int, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.pipe == nil || s.currentPos() >= s.totalSamples {
		return 0, false
	}

	bytesPerSample := s.format.NumChannels * s.format.Precision // 2ch * 2bytes = 4
	needed := len(samples) * bytesPerSample

	// Grow read buffer if needed
	if cap(s.readBuf) < needed {
		s.readBuf = make([]byte, needed)
	}
	buf := s.readBuf[:needed]

	totalRead := 0
	for totalRead < needed {
		nr, err := s.pipe.Read(buf[totalRead:])
		totalRead += nr
		if err != nil {
			break
		}
	}

	completeSamples := totalRead / bytesPerSample
	for i := 0; i < completeSamples; i++ {
		offset := i * bytesPerSample
		if s.format.NumChannels == 2 {
			l := int16(buf[offset]) | int16(buf[offset+1])<<8
			r := int16(buf[offset+2]) | int16(buf[offset+3])<<8
			samples[i][0] = float64(l) / 32768.0
			samples[i][1] = float64(r) / 32768.0
		} else {
			m := int16(buf[offset]) | int16(buf[offset+1])<<8
			v := float64(m) / 32768.0
			samples[i][0] = v
			samples[i][1] = v
		}
	}

	s.outputCount += completeSamples
	if completeSamples == 0 {
		return 0, false
	}
	return completeSamples, true
}

// Err implements beep.Streamer.
func (s *ffmpegStreamer) Err() error { return nil }

// currentPos returns the estimated position in original-audio samples.
func (s *ffmpegStreamer) currentPos() int {
	return s.seekBase + int(float64(s.outputCount)*s.speed)
}

// Len returns total samples.
func (s *ffmpegStreamer) Len() int { return s.totalSamples }

// Position returns current sample position in original-audio space.
func (s *ffmpegStreamer) Position() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.currentPos()
}

// SetSpeed restarts ffmpeg at the current position with a new atempo value.
func (s *ffmpegStreamer) SetSpeed(speed float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	pos := s.currentPos()
	s.speed = speed
	return s.startAt(pos)
}

// Seek restarts ffmpeg at the given sample position.
func (s *ffmpegStreamer) Seek(p int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p < 0 {
		p = 0
	}
	if p >= s.totalSamples {
		p = s.totalSamples - 1
	}
	return s.startAt(p)
}

// Close kills the ffmpeg process.
func (s *ffmpegStreamer) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopProcess()
	return nil
}
