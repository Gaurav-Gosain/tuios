package main

import (
	"image/color"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
)

func cliTableBorderStyle(c color.Color) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(c)
}

func cliColor(c, text string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(c)).Render(text)
}

func cliBold(c, text string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(c)).Bold(true).Render(text)
}

func cliItalic(c, text string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(c)).Italic(true).Render(text)
}

func cliTableCellStyle(fg color.Color, bold bool) lipgloss.Style {
	s := lipgloss.NewStyle().Padding(0, 1)
	if fg != nil {
		s = s.Foreground(fg)
	}
	if bold {
		s = s.Bold(true)
	}
	return s
}

func renderCLITable(headers []string, rows [][]string, accentCol int, dimMask uint32) string {
	return renderCLITableColors(headers, rows, func(row, col int) (color.Color, bool) {
		if col == accentCol {
			return lipgloss.Color("3"), true
		}
		if dimMask&(1<<uint(col)) != 0 {
			return lipgloss.Color("8"), false
		}
		return nil, false
	})
}

func renderCLITableColors(headers []string, rows [][]string, cellColor func(row, col int) (color.Color, bool)) string {
	return renderCLITableStyled(headers, rows, lipgloss.Color("8"), lipgloss.Color("12"), cellColor)
}

func renderCLITableStyled(headers []string, rows [][]string, borderColor, headerColor color.Color, cellColor func(row, col int) (color.Color, bool)) string {
	base := cliTableCellStyle(nil, false)
	header := cliTableCellStyle(headerColor, true)
	return table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(cliTableBorderStyle(borderColor)).
		Headers(headers...).
		Rows(rows...).
		StyleFunc(func(row, col int) lipgloss.Style {
			if row == table.HeaderRow {
				return header
			}
			if cellColor == nil {
				return base
			}
			fg, bold := cellColor(row, col)
			if fg == nil && !bold {
				return base
			}
			return cliTableCellStyle(fg, bold)
		}).Render()
}
