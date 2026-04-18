package main

import (
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type view int

const (
	viewBrowser view = iota
	viewPlayer
)

type rootModel struct {
	browser   browserModel
	player    playerModel
	audio     *AudioPlayer
	current   view
	width     int
	height    int
	resumeCmd tea.Cmd
}

func newRootModel(startDir string) rootModel {
	audio := newAudioPlayer()
	m := rootModel{
		browser: newBrowserModel(startDir),
		player:  newPlayerModel(audio),
		audio:   audio,
		current: viewBrowser,
	}

	if state, ok := loadState(); ok {
		if state.BrowserDir != "" {
			m.browser.loadDir(state.BrowserDir)
		}
		if len(state.Queue) > 0 {
			m.current = viewPlayer
			m.resumeCmd = func() tea.Msg {
				return resumeStateMsg{state: state}
			}
		}
	}

	return m
}

type resumeStateMsg struct{ state savedState }

func (m rootModel) Init() tea.Cmd {
	return tea.Batch(
		m.browser.Init(),
		m.player.Init(),
		m.resumeCmd,
	)
}

func (m rootModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.browser.width = msg.Width
		m.browser.height = msg.Height
		m.player.width = msg.Width
		m.player.height = msg.Height

	case resumeStateMsg:
		m.player.queue = msg.state.Queue
		m.player.queueIdx = msg.state.QueueIdx
		// Restore speed before loading so ffmpeg starts with the right atempo.
		speed := msg.state.Speed
		if speed < speedMin {
			speed = speedDefault
		}
		m.audio.SetSpeed(speed)
		cmd := m.player.loadTrack(msg.state.QueueIdx)
		// Seek to saved position after load completes via a follow-up
		pos := msg.state.Position
		return m, tea.Batch(cmd, func() tea.Msg {
			return seekAfterLoadMsg{pos: pos}
		})

	case seekAfterLoadMsg:
		m.audio.SeekTo(msg.pos)
		m.audio.Pause()
		return m, nil

	case tea.KeyMsg:
		// Global quit
		if key.Matches(msg, key.NewBinding(key.WithKeys("ctrl+c"))) {
			return m, m.quitCmd()
		}
		if m.current == viewBrowser {
			if key.Matches(msg, key.NewBinding(key.WithKeys("q"))) {
				return m, m.quitCmd()
			}
			if key.Matches(msg, key.NewBinding(key.WithKeys("p"))) && len(m.player.queue) > 0 {
				m.current = viewPlayer
				return m, nil
			}
		}
		if m.current == viewPlayer {
			if key.Matches(msg, playerKeys.Quit) {
				return m, m.quitCmd()
			}
			if key.Matches(msg, playerKeys.Browser) {
				m.current = viewBrowser
				return m, nil
			}
		}

	case changeQueueMsg:
		// Queue changed: switch to player view and load
		m.current = viewPlayer
		var cmd tea.Cmd
		m.player, cmd = m.player.Update(msg)
		return m, cmd
	}

	// Route messages to active view (and player always gets ticks)
	switch m.current {
	case viewBrowser:
		var cmd tea.Cmd
		m.browser, cmd = m.browser.Update(msg)
		cmds = append(cmds, cmd)

		// Only forward tick and window-size messages to player when browser is active
		switch msg.(type) {
		case tickMsg, tea.WindowSizeMsg:
			var pcmd tea.Cmd
			m.player, pcmd = m.player.Update(msg)
			cmds = append(cmds, pcmd)
		}

	case viewPlayer:
		var cmd tea.Cmd
		m.player, cmd = m.player.Update(msg)
		cmds = append(cmds, cmd)
	}

	return m, tea.Batch(cmds...)
}

func (m rootModel) View() string {
	header := m.headerView()

	switch m.current {
	case viewBrowser:
		return lipgloss.JoinVertical(lipgloss.Left,
			header,
			m.browserView(),
			m.miniPlayerView(),
		)
	case viewPlayer:
		return lipgloss.JoinVertical(lipgloss.Left,
			header,
			m.player.View(),
		)
	}
	return ""
}

func (m rootModel) headerView() string {
	tabs := ""
	if m.current == viewBrowser {
		tabs = styleAccent.Render("[browser]") + " " + styleMuted.Render("[player]")
	} else {
		tabs = styleMuted.Render("[browser]") + " " + styleAccent.Render("[player]")
	}

	// Use plain (unstyled) strings for width calculations
	plainTabs := "[browser] [player]"
	plainDir := " " + m.browser.dir
	plainLogo := "  bookbookbook"

	rightWidth := len(plainTabs) + 2 // tabs + "  "
	leftMax := m.width - rightWidth - 1
	if leftMax < 0 {
		leftMax = 0
	}

	plainLeft := truncate(plainLogo+plainDir, leftMax)
	gap := m.width - lipgloss.Width(plainLeft) - rightWidth
	if gap < 0 {
		gap = 0
	}

	// Now render with styles
	leftStyled := styleTitle.Render("bookbookbook") + styleMuted.Render(truncate(plainDir, leftMax-len(plainLogo)))
	line := leftStyled + strings.Repeat(" ", gap) + tabs + "  "
	return styleStatusBar.Width(m.width).Render(line)
}

func (m rootModel) browserView() string {
	content := m.browser.View()
	dirHeader := styleSubtitle.Padding(0, 1).Render("  " + m.browser.dir)

	return lipgloss.JoinVertical(lipgloss.Left,
		dirHeader,
		content,
	)
}

func (m rootModel) miniPlayerView() string {
	if len(m.player.queue) == 0 {
		hint := styleMuted.Render("  select a file to play  •  enter: open dir/play  •  ←→/h/j/k/l: navigate")
		return styleStatusBar.Width(m.width).Render(hint)
	}

	state := m.audio.State()
	icon := "⏸"
	if state == StatePlaying {
		icon = "▶"
	}

	title := truncate(m.player.currentTitle(), 40)
	pos := formatDuration(m.player.pos)
	dur := formatDuration(m.player.dur)

	pct := 0.0
	if m.player.dur > 0 {
		pct = float64(m.player.pos) / float64(m.player.dur)
	}
	bar := renderProgressBar(pct, 20)

	// Calculate gap using plain-text lengths only
	plainRight := pos + " / " + dur + "  " + strings.Repeat("━", 20) + "  " + "p: player"
	plainLeft := icon + " " + title
	gap := m.width - lipgloss.Width(plainLeft) - lipgloss.Width(plainRight)
	if gap < 1 {
		gap = 1
	}

	left := styleAccent.Render(icon) + " " + styleBright.Render(title)
	right := styleMuted.Render(pos+" / "+dur) + "  " + bar + "  " + styleAccent.Render("p: player")

	return styleStatusBar.Width(m.width).Render(
		left + strings.Repeat(" ", gap) + right,
	)
}

type seekAfterLoadMsg struct{ pos time.Duration }

func (m rootModel) quitCmd() tea.Cmd {
	return func() tea.Msg {
		m.audio.Stop()
		if len(m.player.queue) > 0 {
			saveState(savedState{
				Queue:      m.player.queue,
				QueueIdx:   m.player.queueIdx,
				Position:   m.player.pos,
				BrowserDir: m.browser.dir,
				Speed:      m.audio.Speed(),
			})
		}
		return tea.Quit()
	}
}
