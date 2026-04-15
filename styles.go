package main

import "github.com/charmbracelet/lipgloss"

var (
	colorPrimary   = lipgloss.Color("#C9A96E") // warm gold
	colorSecondary = lipgloss.Color("#8B7355") // muted brown
	colorMuted     = lipgloss.Color("#5C5244") // dark muted
	colorBright    = lipgloss.Color("#F5E6C8") // cream
	colorAccent    = lipgloss.Color("#E8A87C") // orange-ish
	colorBg        = lipgloss.Color("#1A1612") // very dark brown
	colorBgAlt     = lipgloss.Color("#231E19") // slightly lighter bg
	colorSelected  = lipgloss.Color("#3D3228") // selection bg

	styleTitle = lipgloss.NewStyle().
			Foreground(colorPrimary).
			Bold(true).
			Padding(0, 1)

	styleSubtitle = lipgloss.NewStyle().
			Foreground(colorSecondary)

	styleMuted = lipgloss.NewStyle().
			Foreground(colorMuted)

	styleBright = lipgloss.NewStyle().
			Foreground(colorBright)

	styleSelected = lipgloss.NewStyle().
			Background(colorSelected).
			Foreground(colorBright).
			Bold(true)

	styleNormal = lipgloss.NewStyle().
			Foreground(colorSecondary)

	styleDir = lipgloss.NewStyle().
			Foreground(colorAccent).
			Bold(true)

	styleAccent = lipgloss.NewStyle().
			Foreground(colorAccent)

	styleBorder = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorMuted)

	stylePlayerBox = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorSecondary).
			Padding(0, 1)

	styleStatusBar = lipgloss.NewStyle().
			Background(colorBgAlt).
			Foreground(colorMuted).
			Padding(0, 1)
)
