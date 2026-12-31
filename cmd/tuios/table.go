package main

import (
	"image/color"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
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
	cols := len(headers)
	for _, r := range rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	if cols == 0 {
		return ""
	}
	heading := tableCell.Bold(true).Foreground(style.header)
	borderStyle := lipgloss.NewStyle().Foreground(style.border)
	bdr := lipgloss.RoundedBorder()
	vBar := borderStyle.Render(bdr.Left)
	widths := make([]int, cols)
	renderCell := func(st lipgloss.Style, s string, col int) []string {
		lines := strings.Split(st.Render(s), "\n")
		for _, ln := range lines {
			if w := lipgloss.Width(ln); w > widths[col] {
				widths[col] = w
			}
		}
		return lines
	}
	var headCells [][]string
	if len(headers) > 0 {
		headCells = make([][]string, cols)
		for j := range cols {
			text := ""
			if j < len(headers) {
				text = headers[j]
			}
			headCells[j] = renderCell(heading, text, j)
		}
	}
	bodyCells := make([][][]string, len(rows))
	for i, r := range rows {
		bodyCells[i] = make([][]string, cols)
		for j := range cols {
			text := ""
			if j < len(r) {
				text = r[j]
			}
			st := tableCell
			if style.cell != nil {
				st = style.cell(i, j)
			}
			bodyCells[i][j] = renderCell(st, text, j)
		}
	}
	rule := func(left, mid, right string) string {
		var sb strings.Builder
		sb.WriteString(left)
		for j, w := range widths {
			if j > 0 {
				sb.WriteString(mid)
			}
			sb.WriteString(strings.Repeat(bdr.Top, w))
		}
		sb.WriteString(right)
		return borderStyle.Render(sb.String())
	}
	var out strings.Builder
	out.WriteString(rule(bdr.TopLeft, bdr.MiddleTop, bdr.TopRight))
	writeRow := func(cells [][]string) {
		height := 1
		for _, c := range cells {
			if len(c) > height {
				height = len(c)
			}
		}
		for lineIdx := range height {
			out.WriteByte('\n')
			out.WriteString(vBar)
			for j, c := range cells {
				var ln string
				if lineIdx < len(c) {
					ln = c[lineIdx]
				}
				out.WriteString(ln)
				if pad := widths[j] - lipgloss.Width(ln); pad > 0 {
					out.WriteString(strings.Repeat(" ", pad))
				}
				out.WriteString(vBar)
			}
		}
	}
	if len(headCells) > 0 {
		writeRow(headCells)
		if len(bodyCells) > 0 {
			out.WriteByte('\n')
			out.WriteString(rule(bdr.MiddleLeft, bdr.Middle, bdr.MiddleRight))
		}
	}
	for _, r := range bodyCells {
		writeRow(r)
	}
	out.WriteByte('\n')
	out.WriteString(rule(bdr.BottomLeft, bdr.MiddleBottom, bdr.BottomRight))
	return out.String()
}
