package main

import "charm.land/lipgloss/v2"

func cliColor(c, text string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(c)).Render(text)
}

func cliBold(c, text string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(c)).Bold(true).Render(text)
}

func cliItalic(c, text string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(c)).Italic(true).Render(text)
}
