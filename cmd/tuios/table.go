package main

import (
	"image/color"
	"slices"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
)

var (
	tableCell  = lipgloss.NewStyle().Padding(0, 1)
	tableName  = tableCell.Foreground(lipgloss.Color("3")).Bold(true)
	tableMuted = tableCell.Foreground(lipgloss.Color("8"))
)

type tableStyle struct {
	border, header color.Color
	cell           func(row, col int) lipgloss.Style
}

func tableColumns(name int, muted ...int) tableStyle {
	return tableStyle{cell: func(_, col int) lipgloss.Style {
		if col == name {
			return tableName
		}
		if slices.Contains(muted, col) {
			return tableMuted
		}
		return tableCell
	}}
}

func renderTable(headers []string, rows [][]string, style tableStyle) string {
	if style.border == nil {
		style.border = lipgloss.Color("8")
	}
	if style.header == nil {
		style.header = lipgloss.Color("12")
	}
	heading := tableCell.Bold(true).Foreground(style.header)
	return table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(style.border)).
		Headers(headers...).
		Rows(rows...).
		StyleFunc(func(row, col int) lipgloss.Style {
			if row == table.HeaderRow {
				return heading
			}
			if style.cell != nil {
				return style.cell(row, col)
			}
			return tableCell
		}).Render()
}
