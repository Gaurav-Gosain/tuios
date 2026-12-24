package linediff

import "strconv"

// Hunk is one hunk of an edit script: the line it starts on in each text,
// counted from 1, how many lines of each text it covers, and its lines.
type Hunk struct {
	AStart, ACount, BStart, BCount int
	Ops                            []Op
}

// Header is the hunk's @@ line. A side with no lines starts at the line
// before it, as git writes it.
func (h Hunk) Header() string {
	a, b := h.AStart, h.BStart
	if h.ACount == 0 {
		a--
	}
	if h.BCount == 0 {
		b--
	}
	return "@@ -" + strconv.Itoa(a) + "," + strconv.Itoa(h.ACount) +
		" +" + strconv.Itoa(b) + "," + strconv.Itoa(h.BCount) + " @@"
}

// Hunks splits an edit script into hunks with context lines of context
// around every change, as git does: two changes with at most 2*context kept
// lines between them share a hunk. It returns nil when nothing changed.
func Hunks(ops []Op, context int) []Hunk {
	show := make([]bool, len(ops))
	changed := false
	last := -1
	for i, op := range ops {
		if op.Op == ' ' {
			continue
		}
		changed = true
		for k := max(0, i-context, last+1); k <= min(len(ops)-1, i+context); k++ {
			show[k] = true
		}
		last = min(len(ops)-1, i+context)
	}
	if !changed {
		return nil
	}
	var out []Hunk
	aLine, bLine := 1, 1
	for i := 0; i < len(ops); {
		if !show[i] {
			if ops[i].Op != '+' {
				aLine++
			}
			if ops[i].Op != '-' {
				bLine++
			}
			i++
			continue
		}
		h := Hunk{AStart: aLine, BStart: bLine}
		start := i
		for i < len(ops) && show[i] {
			if ops[i].Op != '+' {
				h.ACount++
				aLine++
			}
			if ops[i].Op != '-' {
				h.BCount++
				bLine++
			}
			i++
		}
		h.Ops = ops[start:i]
		out = append(out, h)
	}
	return out
}
