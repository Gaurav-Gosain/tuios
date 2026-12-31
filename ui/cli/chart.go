package cli

import (
	"bufio"
	"fmt"
	"strconv"
	"strings"

	"tuios.dev/cellstr"
	"tuios.dev/plot"
	"tuios.dev/ui"
	uichart "tuios.dev/ui/chart"
)

func runChart(args []string, sio IO) int {
	fs := newFlags("chart", "chart [FLAGS] < NUMBERS",
		"Draw a chart of the numbers on standard input and print it. Give one number\n"+
			"a line, or a label and a number, such as \"mon 12\". Numbers on one line\n"+
			"separated by spaces or commas also work.", sio)
	kind := fs.String("kind", "line", "the chart: line, area, bar, or spark")
	title := fs.String("title", "", "a title above the chart")
	height := fs.Int("height", 10, "the rows the chart takes")
	if code, ok := fs.parse(args); !ok {
		return code
	}
	sc := bufio.NewScanner(sio.In)
	labels, values := readNumbers(sc)
	if err := sc.Err(); err != nil {
		fmt.Fprintf(sio.Err, "kit chart: Cannot read all the numbers (%v). Check the input and use shorter lines.\n", err)
		return Usage
	}
	if len(values) == 0 {
		fmt.Fprintln(sio.Err, "kit chart: there are no numbers on standard input")
		return Usage
	}
	h := max(*height, 1)
	horizontal := *kind == "bar" && len(labels) > 0
	switch *kind {
	case "line", "bar", "area", "spark":
	default:
		fmt.Fprintln(sio.Err, "The chart type is invalid. Use line, area, bar or spark.")
		return Usage
	}
	switch {
	case *kind == "spark":
		h = 1
	case horizontal:
		h = len(values)
	}
	top := 0
	if *title != "" {
		top = 1
	}
	return printFrame(sio, *fs.accent, h+top, func(f *ui.Frame) {
		if top > 0 {
			f.TextCut(1, 0, *title, f.Style(ui.TextStrong, 0), f.Buf.W-2)
		}
		w := f.Buf.W - 2
		var g *plot.Grid
		switch *kind {
		case "bar":
			if horizontal {
				hbars(f, 1, top, w, labels, values)
				return
			}
			g = plot.Bar{Values: values, Labels: labels, Axis: true}.DrawTo(nil, w, h, uichart.Mode(f))
		case "spark":
			uichart.Sparkline(f, 1, top, w, values, ui.Accent)
			return
		default:
			g = plot.Line{Series: []plot.Series{{Values: values}}, Axis: true, Labels: labels,
				Fill: *kind == "area", Fade: *kind == "area", Thick: true}.DrawTo(nil, w, h, uichart.Mode(f))
		}
		uichart.Draw(f, 1, top, g)
	})
}

func readNumbers(sc *bufio.Scanner) (labels []string, values []float64) {
	labelled := false
	for sc.Scan() {
		fields := strings.FieldsFunc(sc.Text(), func(r rune) bool { return r == ' ' || r == '\t' || r == ',' })
		if len(fields) == 0 {
			continue
		}
		last, err := strconv.ParseFloat(fields[len(fields)-1], 64)
		if err != nil {
			continue
		}
		if len(fields) > 1 {
			if _, err := strconv.ParseFloat(fields[0], 64); err == nil {
				for _, s := range fields {
					if v, err := strconv.ParseFloat(s, 64); err == nil {
						values = append(values, v)
						labels = append(labels, "")
					}
				}
				continue
			}
			labelled = true
			labels = append(labels, strings.Join(fields[:len(fields)-1], " "))
		} else {
			labels = append(labels, "")
		}
		values = append(values, last)
	}
	if !labelled {
		labels = nil
	}
	return labels, values
}

func hbars(f *ui.Frame, x, y, w int, labels []string, values []float64) {
	lw, vw, top := 0, 0, 0.0
	texts := make([]string, len(values))
	for i, v := range values {
		lw = max(lw, cellstr.Width(labels[i]))
		texts[i] = plot.Compact(v)
		vw = max(vw, len(texts[i]))
		top = max(top, v)
	}
	if top <= 0 {
		top = 1
	}
	lw = min(lw, w/3)
	room := max(w-lw-vw-2, 1)
	bar, ink, label := f.Style(ui.TextTone, 0), f.Style(ui.TextInk, 0), f.Style(ui.TextMuted, 0)
	full, half := "▄", "▖"
	for i, v := range values {
		row := y + i
		f.TextCut(x, row, labels[i], label, lw)
		halves := int(max(v, 0)/top*float64(room*2) + 0.5)
		bx := x + lw + 1
		for k := 0; k < halves/2; k++ {
			f.Text(bx+k, row, full, bar, 1)
		}
		end := bx + halves/2
		if halves%2 == 1 {
			f.Text(end, row, half, bar, 1)
			end++
		}
		f.Text(end+1, row, texts[i], ink, vw)
	}
}
