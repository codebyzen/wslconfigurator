package tui

import (
	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
)

var (
	colAccent = lipgloss.AdaptiveColor{Light: "#5A3FC0", Dark: "#9D8CFF"}
	colSubtle = lipgloss.AdaptiveColor{Light: "#6B6B6B", Dark: "#8A8A8A"}
	colOK     = lipgloss.AdaptiveColor{Light: "#1E7F3C", Dark: "#5FD787"}
	colErr    = lipgloss.AdaptiveColor{Light: "#B3261E", Dark: "#FF6B6B"}
	colWarn   = lipgloss.AdaptiveColor{Light: "#8A5A00", Dark: "#FFC857"}

	titleStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(colAccent)
	subtleStyle  = lipgloss.NewStyle().Foreground(colSubtle)
	headerStyle  = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	selStyle     = lipgloss.NewStyle().Reverse(true)
	runningStyle = lipgloss.NewStyle().Foreground(colOK)
	labelStyle   = lipgloss.NewStyle().Foreground(colSubtle)
	boxStyle     = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colSubtle).Padding(0, 1)
	keyStyle     = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	flashStyle   = lipgloss.NewStyle().Foreground(colWarn)
	errStyle     = lipgloss.NewStyle().Foreground(colErr)
	okStyle      = lipgloss.NewStyle().Foreground(colOK)
	boldStyle    = lipgloss.NewStyle().Bold(true)
	logStyle     = lipgloss.NewStyle().Foreground(colSubtle)

	theme = huh.ThemeCharm()
)
