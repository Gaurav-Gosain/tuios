package review

import "strings"

const (
	moveMinLines   = 3
	moveMinChars   = 24
	moveAnchorMin  = 4
	moveCandidates = 16
	moveMaxLines   = 50000
)

type movePos struct {
	f, h, l int
	run     int
	key     string
}

// MarkMoves finds blocks of removed lines that come back as added lines
// somewhere else in the diff, in the same file or another, and marks both
// ends with Moved and MovedPath. A block is at least three lines whose text,
// leading and trailing space aside, is the same on both sides. Lines removed
// and added in the same place, re-indented, are an edit, not a move.
func MarkMoves(files []File) {
	var dels, adds []movePos
	type run struct{ f, h, first, last int }
	var delRuns, addRuns []run
	total := 0
	for fi := range files {
		for hi := range files[fi].Hunks {
			lines := files[fi].Hunks[hi].Lines
			total += len(lines)
			for li := 0; li < len(lines); {
				op := lines[li].Op
				if op == OpContext {
					li++
					continue
				}
				start := li
				for li < len(lines) && lines[li].Op == op {
					li++
				}
				r := run{fi, hi, start, li - 1}
				for k := start; k < li; k++ {
					p := movePos{f: fi, h: hi, l: k, key: strings.TrimSpace(lines[k].Text)}
					if op == OpDelete {
						p.run = len(delRuns)
						dels = append(dels, p)
					} else {
						p.run = len(addRuns)
						adds = append(adds, p)
					}
				}
				if op == OpDelete {
					delRuns = append(delRuns, r)
				} else {
					addRuns = append(addRuns, r)
				}
			}
		}
	}
	if len(dels) < moveMinLines || len(adds) < moveMinLines || total > moveMaxLines {
		return
	}
	byKey := map[string][]int{}
	for i, d := range dels {
		if len(d.key) >= moveAnchorMin && len(byKey[d.key]) < moveCandidates {
			byKey[d.key] = append(byKey[d.key], i)
		}
	}
	inPlace := func(d, a movePos) bool {
		dr, ar := delRuns[d.run], addRuns[a.run]
		return dr.f == ar.f && dr.h == ar.h && dr.last+1 == ar.first
	}
	used := make([]bool, len(dels))
	for j := 0; j < len(adds); {
		a := adds[j]
		best, bestAt, bestChars := 0, -1, 0
		for _, d := range byKey[a.key] {
			if used[d] || inPlace(dels[d], a) {
				continue
			}
			n, chars := 0, 0
			for j+n < len(adds) && d+n < len(dels) && adds[j+n].run == a.run && dels[d+n].run == dels[d].run && !used[d+n] && adds[j+n].key == dels[d+n].key {
				chars += len(adds[j+n].key)
				n++
			}
			if n > best {
				best, bestAt, bestChars = n, d, chars
			}
		}
		if best < moveMinLines || bestChars < moveMinChars {
			j++
			continue
		}
		for k := range best {
			dp, ap := dels[bestAt+k], adds[j+k]
			used[bestAt+k] = true
			dl := &files[dp.f].Hunks[dp.h].Lines[dp.l]
			al := &files[ap.f].Hunks[ap.h].Lines[ap.l]
			dl.Moved, al.Moved = al.New, dl.Old
			if dp.f != ap.f {
				dl.MovedPath, al.MovedPath = files[ap.f].Path, files[dp.f].Path
			}
		}
		j += best
	}
}
