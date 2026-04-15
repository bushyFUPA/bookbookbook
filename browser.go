package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

var audioExts = map[string]bool{
	".mp3":  true,
	".ogg":  true,
	".flac": true,
	".m4a":  true,
	".m4b":  true,
}

type fileEntry struct {
	name  string
	path  string
	isDir bool
	ext   string
}

type browserKeyMap struct {
	Up     key.Binding
	Down   key.Binding
	Enter  key.Binding
	Back   key.Binding
	Quit   key.Binding
	Select key.Binding
}

var browserKeys = browserKeyMap{
	Up:     key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
	Down:   key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
	Enter:  key.NewBinding(key.WithKeys("enter", "l"), key.WithHelp("enter", "open")),
	Back:   key.NewBinding(key.WithKeys("backspace", "h"), key.WithHelp("⌫/h", "back")),
	Quit:   key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
	Select: key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "play")),
}

type browserModel struct {
	entries []fileEntry
	cursor  int
	dir     string
	width   int
	height  int
	offset  int
}

type openFileMsg struct{ path string }
type changeQueueMsg struct {
	paths    []string
	startIdx int
}

func newBrowserModel(dir string) browserModel {
	m := browserModel{dir: dir}
	m.loadDir(dir)
	return m
}

func (m *browserModel) loadDir(dir string) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return
	}
	m.dir = abs

	infos, err := os.ReadDir(abs)
	if err != nil {
		return
	}

	var entries []fileEntry
	// Add parent dir entry if not root
	parent := filepath.Dir(abs)
	if parent != abs {
		entries = append(entries, fileEntry{
			name:  "..",
			path:  parent,
			isDir: true,
		})
	}

	var dirs, files []fileEntry
	for _, info := range infos {
		name := info.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		path := filepath.Join(abs, name)
		if info.IsDir() {
			dirs = append(dirs, fileEntry{name: name, path: path, isDir: true})
		} else {
			ext := strings.ToLower(filepath.Ext(name))
			if audioExts[ext] {
				files = append(files, fileEntry{name: name, path: path, ext: ext})
			}
		}
	}

	sort.Slice(dirs, func(i, j int) bool { return dirs[i].name < dirs[j].name })
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })

	entries = append(entries, dirs...)
	entries = append(entries, files...)
	m.entries = entries
	m.cursor = 0
	m.offset = 0
}

func (m browserModel) Init() tea.Cmd { return nil }

func (m browserModel) Update(msg tea.Msg) (browserModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch {
		case key.Matches(msg, browserKeys.Up):
			if m.cursor > 0 {
				m.cursor--
				if m.cursor < m.offset {
					m.offset = m.cursor
				}
			}
		case key.Matches(msg, browserKeys.Down):
			if m.cursor < len(m.entries)-1 {
				m.cursor++
				visible := m.visibleCount()
				if m.cursor >= m.offset+visible {
					m.offset = m.cursor - visible + 1
				}
			}
		case key.Matches(msg, browserKeys.Enter):
			if len(m.entries) == 0 {
				break
			}
			entry := m.entries[m.cursor]
			if entry.isDir {
				m.loadDir(entry.path)
			} else {
				// Collect all audio files in this dir for a queue
				var queue []string
				startIdx := 0
				for _, e := range m.entries {
					if !e.isDir {
						if e.path == entry.path {
							startIdx = len(queue)
						}
						queue = append(queue, e.path)
					}
				}
				return m, func() tea.Msg {
					return changeQueueMsg{paths: queue, startIdx: startIdx}
				}
			}
		case key.Matches(msg, browserKeys.Back):
			parent := filepath.Dir(m.dir)
			if parent != m.dir {
				m.loadDir(parent)
			}
		}
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
	}
	return m, nil
}

func (m browserModel) visibleCount() int {
	// header + status bar take ~5 lines
	v := m.height - 5
	if v < 1 {
		return 1
	}
	return v
}

func (m browserModel) View() string {
	if len(m.entries) == 0 {
		return styleMuted.Render("  (no audio files found)")
	}

	visible := m.visibleCount()
	end := m.offset + visible
	if end > len(m.entries) {
		end = len(m.entries)
	}

	var lines []string
	for i := m.offset; i < end; i++ {
		e := m.entries[i]
		icon := " "
		var nameStyle lipgloss.Style

		if e.isDir {
			if e.name == ".." {
				icon = "↑"
			} else {
				icon = "▶"
			}
			nameStyle = styleDir
		} else {
			switch e.ext {
			case ".mp3":
				icon = "♪"
			case ".flac":
				icon = "◈"
			case ".ogg":
				icon = "◎"
			default:
				icon = "♫"
			}
			nameStyle = styleNormal
		}

		label := icon + " " + e.name
		if i == m.cursor {
			// pad to width
			pad := m.width - 4
			if pad < 0 {
				pad = 0
			}
			padded := label
			if lipgloss.Width(padded) < pad {
				padded = padded + strings.Repeat(" ", pad-lipgloss.Width(padded))
			}
			lines = append(lines, styleSelected.Render(" "+padded+" "))
		} else {
			lines = append(lines, "  "+nameStyle.Render(label))
		}
	}

	return strings.Join(lines, "\n")
}
