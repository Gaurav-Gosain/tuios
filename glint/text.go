package glint

import (
	"runtime"
	"strings"
	"sync"
)

// Doc holds the tokens of a whole text: the tokens of line i are
// Toks[Lines[i]:Lines[i+1]], with ends relative to the line start, and
// States[i] is the state at the start of line i. A Doc keeps the states so
// an edit can rescan from the changed line until the state matches again.
type Doc struct {
	Toks   []Token
	Lines  []int32 // len(Lines) == line count + 1
	States []State // the state at the start of each line
}

// Line returns the tokens of line i.
func (d *Doc) Line(i int) []Token { return d.Toks[d.Lines[i]:d.Lines[i+1]] }

// Text scans text, split at "\n", from the state st, into d, which it
// reuses. A "\r" before a "\n" stays in its line.
func (l Lang) Text(st State, text string, d *Doc) State {
	d.Toks, d.Lines, d.States = d.Toks[:0], d.Lines[:0], d.States[:0]
	return l.appendText(st, text, d)
}

func (l Lang) appendText(st State, text string, d *Doc) State {
	for {
		i := strings.IndexByte(text, '\n')
		line := text
		if i >= 0 {
			line = text[:i]
		}
		d.Lines = append(d.Lines, int32(len(d.Toks)))
		d.States = append(d.States, st)
		st, d.Toks = l.Line(st, line, d.Toks)
		if i < 0 {
			break
		}
		text = text[i+1:]
	}
	d.Lines = append(d.Lines, int32(len(d.Toks)))
	return st
}

// minChunk is the fewest bytes a worker of TextParallel takes.
const minChunk = 32 << 10

// TextParallel scans text like Text with up to workers goroutines. It
// splits text at line starts, scans every chunk from the zero state at
// once, then walks the chunks in order: where the true state at a chunk
// start differs from the zero state, it rescans that chunk's lines until
// the state at a line start matches what the guess gave. It returns the
// end state and the number of lines it scanned twice.
func (l Lang) TextParallel(st State, text string, d *Doc, workers int) (State, int) {
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	n := min(workers, len(text)/minChunk)
	if n <= 1 {
		return l.Text(st, text, d), 0
	}
	// Chunk bounds at line starts.
	bounds := make([]int, 0, n+1)
	bounds = append(bounds, 0)
	for k := 1; k < n; k++ {
		at := len(text) * k / n
		if nl := strings.IndexByte(text[at:], '\n'); nl >= 0 && at+nl+1 > bounds[len(bounds)-1] {
			bounds = append(bounds, at+nl+1)
		}
	}
	bounds = append(bounds, len(text)+1)
	parts := make([]Doc, len(bounds)-1)
	ends := make([]State, len(parts))
	var wg sync.WaitGroup
	for k := range parts {
		wg.Add(1)
		go func(k int) {
			defer wg.Done()
			start := State{}
			if k == 0 {
				start = st
			}
			ends[k] = l.Text(start, text[bounds[k]:bounds[k+1]-1], &parts[k])
		}(k)
	}
	wg.Wait()
	// Fix up in order and join.
	redo := 0
	cur := ends[0]
	for k := 1; k < len(parts); k++ {
		p := &parts[k]
		if cur != (State{}) {
			lines := strings.Split(text[bounds[k]:bounds[k+1]-1], "\n")
			s := cur
			var toks []Token
			i := 0
			for ; i < len(lines); i++ {
				if i > 0 && s == p.States[i] {
					break
				}
				p.States[i] = s
				toks = toks[:0]
				s, toks = l.Line(s, lines[i], toks)
				redo++
				p.replace(i, toks)
			}
			if i == len(lines) {
				ends[k] = s
			}
		}
		cur = ends[k]
	}
	d.Toks, d.Lines, d.States = d.Toks[:0], d.Lines[:0], d.States[:0]
	for k := range parts {
		p := &parts[k]
		base := int32(len(d.Toks))
		d.Toks = append(d.Toks, p.Toks...)
		for _, x := range p.Lines[:len(p.Lines)-1] {
			d.Lines = append(d.Lines, x+base)
		}
		d.States = append(d.States, p.States...)
	}
	d.Lines = append(d.Lines, int32(len(d.Toks)))
	return cur, redo
}

// replace sets the tokens of line i.
func (d *Doc) replace(i int, toks []Token) {
	a, b := int(d.Lines[i]), int(d.Lines[i+1])
	delta := len(toks) - (b - a)
	if delta != 0 {
		rest := append([]Token(nil), d.Toks[b:]...)
		d.Toks = append(append(d.Toks[:a], toks...), rest...)
		for j := i + 1; j < len(d.Lines); j++ {
			d.Lines[j] += int32(delta)
		}
		return
	}
	copy(d.Toks[a:b], toks)
}
