package main

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type tickMsg time.Time
type trackDoneMsg struct{ generation int }
type chaptersLoadedMsg struct{ chapters []Chapter }

type playerKeyMap struct {
	PlayPause key.Binding
	SeekFwd   key.Binding
	SeekBack  key.Binding
	Next      key.Binding
	Prev      key.Binding
	VolUp     key.Binding
	VolDown   key.Binding
	Mute      key.Binding
	SpeedUp   key.Binding
	SpeedDown key.Binding
	Browser   key.Binding
	Quit      key.Binding
	JumpFwd   key.Binding
	JumpBack  key.Binding
	Chapters  key.Binding
}

var playerKeys = playerKeyMap{
	PlayPause: key.NewBinding(key.WithKeys(" ", "p"), key.WithHelp("space/p", "play/pause")),
	SeekFwd:   key.NewBinding(key.WithKeys("right", "l"), key.WithHelp("→/l", "+30s")),
	SeekBack:  key.NewBinding(key.WithKeys("left", "h"), key.WithHelp("←/h", "-30s")),
	JumpFwd:   key.NewBinding(key.WithKeys("shift+right", "L"), key.WithHelp("⇧→/L", "+5m")),
	JumpBack:  key.NewBinding(key.WithKeys("shift+left", "H"), key.WithHelp("⇧←/H", "-5m")),
	Next:      key.NewBinding(key.WithKeys("n", "]"), key.WithHelp("n", "next")),
	Prev:      key.NewBinding(key.WithKeys("N", "["), key.WithHelp("N", "prev")),
	VolUp:     key.NewBinding(key.WithKeys("+", "="), key.WithHelp("+", "vol up")),
	VolDown:   key.NewBinding(key.WithKeys("-"), key.WithHelp("-", "vol down")),
	Mute:      key.NewBinding(key.WithKeys("m"), key.WithHelp("m", "mute")),
	SpeedUp:   key.NewBinding(key.WithKeys(">"), key.WithHelp(">", "speed up")),
	SpeedDown: key.NewBinding(key.WithKeys("<"), key.WithHelp("<", "speed down")),
	Browser:   key.NewBinding(key.WithKeys("b", "escape"), key.WithHelp("b", "browser")),
	Quit:      key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
	Chapters:  key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "chapters")),
}

type playerModel struct {
	audio         *AudioPlayer
	queue         []string
	queueIdx      int
	width         int
	height        int
	pos           time.Duration
	dur           time.Duration
	err           string
	chapters      []Chapter
	showChapters  bool
	chapterCursor int
	generation    int
}

func newPlayerModel(audio *AudioPlayer) playerModel {
	return playerModel{audio: audio}
}

func (m *playerModel) loadTrack(idx int) tea.Cmd {
	if idx < 0 || idx >= len(m.queue) {
		return nil
	}
	m.queueIdx = idx
	m.chapters = nil
	m.chapterCursor = 0
	m.generation++
	path := m.queue[idx]
	if err := m.audio.Load(path); err != nil {
		m.err = err.Error()
		return nil
	}
	m.err = ""
	m.audio.Play()
	gen := m.generation
	return tea.Batch(m.waitForDone(gen), loadChaptersCmd(path))
}

func loadChaptersCmd(path string) tea.Cmd {
	return func() tea.Msg {
		chapters, _ := loadChapters(path)
		return chaptersLoadedMsg{chapters: chapters}
	}
}

func (m playerModel) waitForDone(gen int) tea.Cmd {
	return func() tea.Msg {
		<-m.audio.DoneCh()
		return trackDoneMsg{generation: gen}
	}
}

func tickCmd() tea.Cmd {
	return tea.Tick(time.Second/4, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func (m playerModel) Init() tea.Cmd {
	return tickCmd()
}

func (m playerModel) Update(msg tea.Msg) (playerModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

	case tickMsg:
		m.pos = m.audio.Position()
		m.dur = m.audio.Duration()
		return m, tickCmd()

	case trackDoneMsg:
		// Ignore stale messages from previous tracks
		if msg.generation != m.generation {
			return m, nil
		}
		// Auto-advance
		if m.queueIdx < len(m.queue)-1 {
			return m, m.loadTrack(m.queueIdx + 1)
		}

	case chaptersLoadedMsg:
		m.chapters = msg.chapters
		m.chapterCursor = m.currentChapterIdx()

	case changeQueueMsg:
		m.queue = msg.paths
		return m, m.loadTrack(msg.startIdx)

	case tea.KeyMsg:
		// Chapter overlay gets keys first when open
		if m.showChapters {
			switch msg.String() {
			case "up", "k":
				if m.chapterCursor > 0 {
					m.chapterCursor--
				}
			case "down", "j":
				if m.chapterCursor < len(m.chapters)-1 {
					m.chapterCursor++
				}
			case "enter":
				if m.chapterCursor < len(m.chapters) {
					m.audio.SeekTo(m.chapters[m.chapterCursor].Start)
				}
				m.showChapters = false
			case "c", "escape":
				m.showChapters = false
			}
			return m, nil
		}

		switch {
		case key.Matches(msg, playerKeys.Chapters):
			if len(m.chapters) > 0 {
				m.chapterCursor = m.currentChapterIdx()
				m.showChapters = true
			}

		case key.Matches(msg, playerKeys.PlayPause):
			m.audio.TogglePlayPause()

		case key.Matches(msg, playerKeys.SeekFwd):
			m.audio.Seek(30 * time.Second)

		case key.Matches(msg, playerKeys.SeekBack):
			m.audio.Seek(-30 * time.Second)

		case key.Matches(msg, playerKeys.JumpFwd):
			m.audio.Seek(5 * time.Minute)

		case key.Matches(msg, playerKeys.JumpBack):
			m.audio.Seek(-5 * time.Minute)

		case key.Matches(msg, playerKeys.Next):
			if m.queueIdx < len(m.queue)-1 {
				return m, m.loadTrack(m.queueIdx + 1)
			}

		case key.Matches(msg, playerKeys.Prev):
			if m.queueIdx > 0 {
				return m, m.loadTrack(m.queueIdx - 1)
			}

		case key.Matches(msg, playerKeys.VolUp):
			m.audio.AdjustVolume(volumeStep)

		case key.Matches(msg, playerKeys.VolDown):
			m.audio.AdjustVolume(-volumeStep)

		case key.Matches(msg, playerKeys.Mute):
			m.audio.ToggleMute()

		case key.Matches(msg, playerKeys.SpeedUp):
			m.audio.AdjustSpeed(speedStep)

		case key.Matches(msg, playerKeys.SpeedDown):
			m.audio.AdjustSpeed(-speedStep)
		}
	}
	return m, nil
}

// currentChapterIdx returns the index of the chapter containing m.pos.
func (m playerModel) currentChapterIdx() int {
	for i := len(m.chapters) - 1; i >= 0; i-- {
		if m.pos >= m.chapters[i].Start {
			return i
		}
	}
	return 0
}

func (m playerModel) currentTitle() string {
	if len(m.queue) == 0 {
		return "No file loaded"
	}
	return filepath.Base(m.queue[m.queueIdx])
}

func (m playerModel) View() string {
	w := m.width
	if w < 20 {
		w = 80
	}

	inner := w - 4 // account for box border + padding

	var b strings.Builder

	// Title
	title := truncate(m.currentTitle(), inner)
	b.WriteString(styleTitle.Render(title))
	b.WriteString("\n\n")

	// State icon
	state := m.audio.State()
	stateIcon := "⏸"
	stateLabel := "paused"
	if state == StatePlaying {
		stateIcon = "▶"
		stateLabel = "playing"
	} else if state == StateStopped {
		stateIcon = "■"
		stateLabel = "stopped"
	}

	stateStr := styleAccent.Render(stateIcon) + " " + styleMuted.Render(stateLabel)
	trackInfo := ""
	if len(m.queue) > 0 {
		trackInfo = styleMuted.Render(
			fmt.Sprintf("  track %d/%d", m.queueIdx+1, len(m.queue)),
		)
	}
	volStr := "  " + renderVolumeBar(m.audio.Volume(), m.audio.Muted(), 12)
	speedStr := "  " + styleMuted.Render(fmt.Sprintf("%.1fx", m.audio.Speed()))
	b.WriteString("  " + stateStr + trackInfo + volStr + speedStr)
	b.WriteString("\n\n")

	// Progress bar
	pct := 0.0
	if m.dur > 0 {
		pct = float64(m.pos) / float64(m.dur)
	}

	posText := formatDuration(m.pos)
	durText := formatDuration(m.dur)
	posStr := styleAccent.Render(posText)
	durStr := styleMuted.Render(durText)
	// 2 (left pad) + len(pos) + 1 (space) + bar + 1 (space) + len(dur)
	barWidth := inner - len(posText) - len(durText) - 4
	if barWidth < 8 {
		barWidth = 8
	}
	bar := renderProgressBar(pct, barWidth)

	b.WriteString("  " + posStr + " " + bar + " " + durStr)
	b.WriteString("\n")

	// Current chapter
	if len(m.chapters) > 0 {
		idx := m.currentChapterIdx()
		ch := m.chapters[idx]
		chLabel := fmt.Sprintf("  chapter %d/%d: %s", idx+1, len(m.chapters), truncate(ch.Title, inner-20))
		b.WriteString(styleMuted.Render(chLabel))
		b.WriteString("\n")
	}
	b.WriteString("\n")

	// Queue list
	if len(m.queue) > 0 {
		b.WriteString(styleMuted.Render("  ── queue ─────────────────"))
		b.WriteString("\n")
		start := m.queueIdx - 2
		if start < 0 {
			start = 0
		}
		end := start + 6
		if end > len(m.queue) {
			end = len(m.queue)
		}
		for i := start; i < end; i++ {
			name := truncate(filepath.Base(m.queue[i]), inner-4)
			if i == m.queueIdx {
				pad := inner - 4 - visibleLen(name)
				if pad < 0 {
					pad = 0
				}
				b.WriteString(styleSelected.Render("  " + styleAccent.Render("▶") + " " + name + strings.Repeat(" ", pad)))
			} else {
				b.WriteString("    " + styleNormal.Render(name))
			}
			b.WriteString("\n")
		}
	}

	// Error
	if m.err != "" {
		b.WriteString("\n  " + lipgloss.NewStyle().Foreground(lipgloss.Color("#E06C75")).Render("✗ "+m.err))
	}

	// Help
	b.WriteString("\n")
	chHelp := ""
	if len(m.chapters) > 0 {
		chHelp = "  c chapters"
	}
	help := styleMuted.Render("  space play/pause  ←/→ ±30s  H/L ±5m  +/- volume  m mute  </> speed  n/N next/prev  b browser  q quit" + chHelp)
	b.WriteString(help)

	playerView := stylePlayerBox.Width(w - 2).Render(b.String())

	if m.showChapters {
		return lipgloss.JoinVertical(lipgloss.Left, playerView, m.chapterOverlay(w))
	}
	return playerView
}

func (m playerModel) chapterOverlay(w int) string {
	var b strings.Builder
	b.WriteString(styleTitle.Render("chapters") + "\n\n")

	// Show up to 12 chapters, scrolled around cursor
	visible := 12
	start := m.chapterCursor - visible/2
	if start < 0 {
		start = 0
	}
	end := start + visible
	if end > len(m.chapters) {
		end = len(m.chapters)
		start = end - visible
		if start < 0 {
			start = 0
		}
	}

	inner := w - 8
	currentIdx := m.currentChapterIdx()

	for i := start; i < end; i++ {
		ch := m.chapters[i]
		marker := "  "
		if i == currentIdx {
			marker = styleAccent.Render("▶ ")
		}
		ts := styleMuted.Render(formatDuration(ch.Start))
		name := truncate(ch.Title, inner-12)

		line := marker + ts + "  " + name
		if i == m.chapterCursor {
			pad := w - 6 - visibleLen(marker) - visibleLen(formatDuration(ch.Start)) - 2 - visibleLen(name)
			if pad < 0 {
				pad = 0
			}
			b.WriteString(styleSelected.Render("  "+marker+ts+"  "+name+strings.Repeat(" ", pad)) + "\n")
		} else {
			b.WriteString("  " + line + "\n")
		}
	}

	b.WriteString("\n" + styleMuted.Render("  ↑/↓ navigate  enter: jump  esc/c: close"))
	return styleBorder.Width(w - 2).Render(b.String())
}

func renderVolumeBar(vol float64, muted bool, width int) string {
	icon := "♪"
	if muted {
		icon = "✕"
		return styleMuted.Render(icon + " " + strings.Repeat("─", width))
	}
	pct := (vol - volumeMin) / (volumeMax - volumeMin)
	bar := renderProgressBar(pct, width)
	pctLabel := fmt.Sprintf("%d%%", int(pct*100))
	return styleMuted.Render(icon+" ") + bar + styleMuted.Render(" "+pctLabel)
}

func renderProgressBar(pct float64, width int) string {
	if pct < 0 {
		pct = 0
	}
	if pct > 1 {
		pct = 1
	}

	filled := int(math.Round(pct * float64(width)))
	if filled > width {
		filled = width
	}

	bar := strings.Repeat("━", filled)
	empty := strings.Repeat("─", width-filled)

	return styleAccent.Render(bar) + styleMuted.Render(empty)
}

func truncate(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if visibleLen(s) <= max {
		return s
	}
	// trim runes
	runes := []rune(s)
	for visibleLen(string(runes)) > max-1 {
		runes = runes[:len(runes)-1]
	}
	return string(runes) + "…"
}

func visibleLen(s string) int {
	return lipgloss.Width(s)
}
