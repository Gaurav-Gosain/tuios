package app

import (
	"math"
	"math/rand/v2"
	"strconv"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/layout"
	"tuios.dev/ui/motion"
	"tuios.dev/ui/token"
)

func init() {
	register(Page{Name: "music", Order: -80, New: newMusicDemo, App: true, Icon: 0xf001, Label: "Music player"})
}

var (
	musicArt = [4]ui.Slot{
		ui.DefineSlot("gallery.music.art.a", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Accent}),
		ui.DefineSlot("gallery.music.art.b", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Info}),
		ui.DefineSlot("gallery.music.art.c", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Danger}),
		ui.DefineSlot("gallery.music.art.d", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Warning}),
	}
	musicBar   = ui.DefineSlot("gallery.music.bar", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Accent})
	musicPeak  = ui.DefineSlot("gallery.music.peak", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Info})
	musicHot   = ui.DefineSlot("gallery.music.hot", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Warning})
	musicLyric = ui.DefineSlot("gallery.music.lyric", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Attrs: cell.Bold})
	musicNow   = ui.DefineSlot("gallery.music.now", ui.Spec{Bg: ui.Fill, Fg: ui.Text, Tone: ui.Accent, Attrs: cell.Bold})
	musicDrag  = ui.DefineSlot("gallery.music.drag", ui.Spec{Bg: ui.Fill, Fg: ui.Ink, Attrs: cell.Bold})
	musicLevel = []rune(" ▁▂▃▄▅▆▇█")
)

type track struct {
	title, artist string
	secs          int
	seed          float64
	durS          string
}

var musicTracks = []track{
	{"Night Shift", "Lumen Drive", 232, 1, "3:52"},
	{"Paper Satellites", "The Quiet Fold", 198, 2, "3:18"},
	{"Glass Harbour", "Mira Vale", 254, 3, "4:14"},
	{"Low Tide Static", "Cobalt Rooms", 181, 4, "3:01"},
	{"Northbound", "Lumen Drive", 219, 5, "3:39"},
	{"Small Hours", "Ada Kestrel", 243, 6, "4:03"},
	{"Signal Fire", "The Quiet Fold", 205, 7, "3:25"},
	{"Afterglow Loop", "Mira Vale", 267, 8, "4:27"},
}

var musicColItems = [2]layout.Item{{Min: 40, Grow: 3, Priority: 2}, {Min: 30, Grow: 2, Priority: 1}}

const musicBands = 48

type musicDemo struct {
	queue      []int
	playing    bool
	cur        int
	pos        time.Duration
	at         time.Time
	cursor     int
	scrub      kit.Slider
	volume     kit.Slider
	levels     [musicBands]motion.Spring
	levelsOn   bool
	rows       []cell.Rect
	drag       int
	dragTo     int
	btns       [5]cell.Rect
	cols       []cell.Rect
	clock      [2]string
	clockAt    [2]int
	metaPlay   bool
	metaCur    int
	metaLen    int
	metaText   string
	artBuf     *cell.Buffer
	artTheme   *token.Fitted
	artTab     *cell.Table
	artGen     uint32
	artSeed    float64
	artW, artH int
	shuffle    bool
	now        time.Time
}

func newMusicDemo() Demo {
	d := &musicDemo{cursor: 0, drag: -1, playing: true, clockAt: [2]int{-1, -1}, metaCur: -1}
	for i := range musicTracks {
		d.queue = append(d.queue, i)
	}
	d.pos = 84 * time.Second
	d.scrub = kit.Slider{ID: hit.Key("gallery.music.scrub"), Min: 0, Max: 1, Step: 0.01, Name: "position", Format: func(float64) string { return "" }}
	d.volume = kit.Slider{ID: hit.Key("gallery.music.volume"), Min: 0, Max: 100, Step: 5, Value: 70, Name: "volume", Format: func(v float64) string { return strconv.Itoa(int(v)) + "%" }}
	for i := range d.levels {
		d.levels[i] = motion.NewSpring(motion.Snappy, 0)
	}
	return d
}

func (d *musicDemo) track() track { return musicTracks[d.queue[d.cur]] }

func (d *musicDemo) position(now time.Time) time.Duration {
	if !d.playing || d.at.IsZero() {
		return d.pos
	}
	return d.pos + now.Sub(d.at)
}

func (d *musicDemo) setPlaying(on bool) {
	d.pos = d.position(d.now)
	d.at = d.now
	d.playing = on
}

func (d *musicDemo) nextTrack(n int, pick func(int) int) int {
	if d.shuffle && n > 0 && len(d.queue) > 1 {
		n = 1 + pick(len(d.queue)-1)
	}
	return (d.cur + n + len(d.queue)) % len(d.queue)
}

func (d *musicDemo) skip(n int) {
	d.cur = d.nextTrack(n, rand.IntN)
	d.pos, d.at = 0, d.now
}

func (d *musicDemo) Update(ev ui.Event) ui.Action {
	if !ev.Is("left", "right", "up", "down") {
		if a := d.volume.Update(ev); a.Used() {
			return ui.Action{Kind: ui.Handled}
		}
		if a := d.scrub.Update(ev); a.Used() {
			if a.Kind == ui.Change {
				d.pos = time.Duration(d.scrub.Value * float64(d.track().secs) * float64(time.Second))
				d.at = d.now
			}
			return ui.Action{Kind: ui.Handled}
		}
	}
	if ev.Kind == ui.MouseEvent {
		return d.mouse(ev.Mouse)
	}
	switch {
	case ev.Is("space"):
		d.setPlaying(!d.playing)
	case ev.Is("n", "]"):
		d.skip(1)
	case ev.Is("p", "["):
		d.skip(-1)
	case ev.Is("right"):
		d.seek(5 * time.Second)
	case ev.Is("left"):
		d.seek(-5 * time.Second)
	case ev.Is("down", "j"):
		d.cursor = min(d.cursor+1, len(d.queue)-1)
	case ev.Is("up", "k"):
		d.cursor = max(d.cursor-1, 0)
	case ev.Is("shift+down", "J"):
		d.move(d.cursor, d.cursor+1)
	case ev.Is("shift+up", "K"):
		d.move(d.cursor, d.cursor-1)
	case ev.Is("enter"):
		d.cur, d.pos, d.at = d.cursor, 0, d.now
		d.playing = true
	case ev.Is("s"):
		d.shuffle = !d.shuffle
	case ev.Is("+", "="):
		d.volume.Value = min(d.volume.Value+5, 100)
	case ev.Is("-"):
		d.volume.Value = max(d.volume.Value-5, 0)
	default:
		return ui.Action{}
	}
	return ui.Action{Kind: ui.Handled}
}

func (d *musicDemo) seek(by time.Duration) {
	p := d.position(d.now) + by
	p = min(max(p, 0), time.Duration(d.track().secs)*time.Second)
	d.pos, d.at = p, d.now
}

func (d *musicDemo) move(i, j int) {
	if i < 0 || j < 0 || i >= len(d.queue) || j >= len(d.queue) || i == j {
		return
	}
	playing := d.queue[d.cur]
	v := d.queue[i]
	if i < j {
		copy(d.queue[i:j], d.queue[i+1:j+1])
	} else {
		copy(d.queue[j+1:i+1], d.queue[j:i])
	}
	d.queue[j] = v
	for k, q := range d.queue {
		if q == playing {
			d.cur = k
		}
	}
	d.cursor = j
}

func (d *musicDemo) rowAt(x, y int) int {
	for i, r := range d.rows {
		if inRect(r, x, y) {
			return i
		}
	}
	return -1
}

func (d *musicDemo) mouse(m ui.Mouse) ui.Action {
	switch m.Action {
	case ui.Press:
		if m.Button != ui.Left {
			return ui.Action{}
		}
		for i, b := range d.btns {
			if inRect(b, m.X, m.Y) {
				switch i {
				case 0:
					d.shuffle = !d.shuffle
				case 1:
					d.skip(-1)
				case 2:
					d.setPlaying(!d.playing)
				case 3:
					d.skip(1)
				}
				return ui.Action{Kind: ui.Handled}
			}
		}
		if i := d.rowAt(m.X, m.Y); i >= 0 {
			d.cursor, d.drag, d.dragTo = i, i, i
			if m.Count >= 2 {
				d.cur, d.pos, d.at, d.playing = i, 0, d.now, true
				d.drag = -1
			}
			return ui.Action{Kind: ui.Handled}
		}
	case ui.Motion:
		if d.drag >= 0 {
			if i := d.rowAt(m.X, m.Y); i >= 0 && i != d.dragTo {
				d.dragTo = i
				return ui.Action{Kind: ui.Handled}
			}
		}
	case ui.Release:
		if d.drag >= 0 {
			d.move(d.drag, d.dragTo)
			d.drag = -1
			return ui.Action{Kind: ui.Handled}
		}
	}
	return ui.Action{}
}

func clockText(d time.Duration) string {
	s := int(d / time.Second)
	sec := s % 60
	return strconv.Itoa(s/60) + ":" + string([]byte{byte('0' + sec/10), byte('0' + sec%10)})
}

func (d *musicDemo) Draw(f *ui.Frame, r cell.Rect) {
	d.now = f.Now
	if d.at.IsZero() {
		d.at = f.Now
	}
	t := d.track()
	length := time.Duration(t.secs) * time.Second
	pos := d.position(f.Now)
	if pos >= length {
		d.skip(1)
		pos = 0
		t = d.track()
		length = time.Duration(t.secs) * time.Second
	}
	in := layout.Inset(r, 1, 2, 0, 2)
	if in.W < 40 || in.H < 10 {
		return
	}
	d.cols = layout.Row(in, 2, musicColItems[:], d.cols)
	d.drawPlayer(f, d.cols[0], t, pos, length)
	if !d.cols[1].Empty() {
		d.drawQueue(f, d.cols[1])
	}
}

func (d *musicDemo) drawPlayer(f *ui.Frame, r cell.Rect, t track, pos, length time.Duration) {
	prev := kit.Card(f, r, token.Surface)
	defer f.Restore(prev)
	in := layout.Inset(r, 1, 3, 1, 3)
	artH := min(in.H/2-2, 14)
	artW := min(artH*2, in.W/2)
	if artH >= 4 {
		d.drawArt(f, cell.Rect{X: in.X, Y: in.Y, W: artW, H: artH}, t.seed)
	}
	tx := in.X + artW + 3
	if artH < 4 {
		tx = in.X
	}
	f.Text(tx, in.Y, "Now playing", f.Style(ui.TextFaint, 0), 20)
	f.TextCut(tx, in.Y+2, t.title, f.Style(musicNow, 0), in.X+in.W-tx)
	f.TextCut(tx, in.Y+3, t.artist, f.Style(ui.TextMuted, 0), in.X+in.W-tx)
	if d.metaText == "" || d.metaPlay != d.playing || d.metaCur != d.cur || d.metaLen != len(d.queue) {
		state := "Playing"
		if !d.playing {
			state = "Paused"
		}
		d.metaPlay, d.metaCur, d.metaLen = d.playing, d.cur, len(d.queue)
		d.metaText = state + " · track " + strconv.Itoa(d.cur+1) + " of " + strconv.Itoa(len(d.queue))
	}
	f.TextCut(tx, in.Y+5, d.metaText, f.Style(ui.TextFaint, 0), in.X+in.W-tx)
	if artH >= 9 {
		f.Text(tx, in.Y+artH-3, "Volume", f.Style(ui.TextMuted, 0), 8)
		d.volume.Draw(f, cell.Rect{X: tx + 8, Y: in.Y + artH - 3, W: min(in.X+in.W-tx-8, 40), H: 1})
	}
	if artH >= 12 && in.X+in.W-tx >= 30 {
		d.drawLyrics(f, cell.Rect{X: tx, Y: in.Y + 7, W: in.X + in.W - tx, H: artH - 11}, pos)
	}
	vy := in.Y + max(artH, 6) + 1
	vh := in.Y + in.H - vy - 4
	if vh >= 3 {
		d.drawLevels(f, cell.Rect{X: in.X, Y: vy, W: in.W, H: vh}, t.seed)
	}
	sy := in.Y + in.H - 3
	d.scrub.Value = float64(pos) / float64(length)
	posSec := int(pos / time.Second)
	if d.clockAt[0] != posSec {
		d.clockAt[0] = posSec
		d.clock[0] = clockText(pos)
	}
	d.clock[1] = t.durS
	f.Text(in.X, sy, d.clock[0], f.Style(ui.TextInk, 0), 6)
	f.TextR(in.X+in.W, sy, d.clock[1], f.Style(ui.TextMuted, 0))
	d.scrub.Draw(f, cell.Rect{X: in.X + 6, Y: sy, W: in.W - 12, H: 1})
	d.drawControls(f, cell.Rect{X: in.X, Y: sy + 2, W: in.W, H: 1})
}

var musicLines = []string{
	"Streetlights hum a minor key",
	"The last train folds into the dark",
	"I keep the window open wide",
	"So the city finds its way inside",
	"Night shift, night shift",
	"Counting signals on the glass",
	"Every echo coming back",
	"Like a song I used to know",
}

func (d *musicDemo) drawLyrics(f *ui.Frame, r cell.Rect, pos time.Duration) {
	if r.H < 1 {
		return
	}
	cur := int(pos/(6*time.Second)) % len(musicLines)
	for k := range r.H {
		i := cur - 1 + k
		if i < 0 {
			continue
		}
		slot := ui.TextFaint
		switch {
		case i == cur:
			slot = musicLyric
		case i == cur+1:
			slot = ui.TextMuted
		}
		f.TextCut(r.X, r.Y+k, musicLines[i%len(musicLines)], f.Style(slot, 0), r.W)
	}
}

func (d *musicDemo) drawArt(f *ui.Frame, r cell.Rect, seed float64) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	full := r.Intersect(f.ClipRect()) == r
	tabGen := f.Buf.Tab.Gen()
	if full && d.artBuf != nil && d.artTheme == f.Theme && d.artTab == f.Buf.Tab &&
		d.artGen == tabGen && d.artSeed == seed && d.artW == r.W && d.artH == r.H {
		d.artBuf.Blit(f.Buf, r.X, r.Y, cell.Rect{W: r.W, H: r.H})
		return
	}
	horizon := r.H * 3 / 5
	sunX, sunY := float64(r.W)/2+float64(int(seed)%3-1)*float64(r.W)/6, float64(horizon)
	rad := float64(r.H) * 0.32
	for y := range r.H {
		for x := range r.W {
			dx, dy := (float64(x)-sunX)/2, float64(y)-sunY+0.5
			g := '█'
			var slot ui.Slot
			switch {
			case y < horizon && dx*dx+dy*dy <= rad*rad:
				slot = musicArt[3]
				if y%2 == 1 && y > horizon-int(rad/2) {
					g = '▀'
				}
			case y < horizon:
				slot = musicArt[[...]int{0, 0, 2, 2, 3}[min(y*5/max(horizon, 1), 4)]]
				if y*5/max(horizon, 1) == 1 || y*5/max(horizon, 1) == 3 {
					g = '▓'
				}
			default:
				slot = musicArt[1]
				g = '▒'
				if (x+y)%5 == 0 {
					g = '░'
				}
				if math.Abs(float64(x)-sunX) < rad*(1.6-float64(y-horizon)/float64(r.H)) && (x+y*3)%4 != 0 {
					slot, g = musicArt[3], '▬'
				}
			}
			f.Set(r.X+x, r.Y+y, g, f.Style(slot, 0))
		}
	}
	if full {
		if d.artBuf == nil || d.artTab != f.Buf.Tab {
			d.artBuf = cell.NewBuffer(r.W, r.H, f.Buf.Tab)
			d.artTab = f.Buf.Tab
		} else if d.artBuf.W != r.W || d.artBuf.H != r.H {
			d.artBuf.Resize(r.W, r.H)
		}
		f.Buf.Blit(d.artBuf, 0, 0, r)
		d.artTheme, d.artGen, d.artSeed, d.artW, d.artH = f.Theme, tabGen, seed, r.W, r.H
	}
}

func (d *musicDemo) drawLevels(f *ui.Frame, r cell.Rect, seed float64) {
	gap := 3
	n := min(musicBands, (r.W+1)/gap)
	x0 := r.X + (r.W-(n*gap-1))/2
	t := float64(d.position(f.Now)) / float64(time.Second)
	barSt := f.Style(musicBar, 0)
	peakSt := f.Style(musicPeak, 0)
	hotSt := f.Style(musicHot, 0)
	hotCut := r.H / 6
	peakCut := r.H / 2
	for i := range n {
		target := 0.0
		if d.playing {
			b := float64(i) / float64(n)
			target = wave(seed*3+float64(i)*0.61, t*2.3) * (1.1 - b*0.6)
			target = target * (0.55 + 0.45*wave(seed, t*6+float64(i)*0.2))
		}
		s := &d.levels[i]
		if f.Motion == motion.Full && d.levelsOn {
			s.Target = target
			s.Update(f.Now)
			if at, ok := s.Next(f.Now); ok {
				f.Wake(at)
			}
		} else {
			*s = motion.NewSpring(motion.Snappy, target)
		}
		v := min(max(s.Pos, 0), 1) * float64(r.H*8)
		for row := range r.H {
			k := int(v) - (r.H-1-row)*8
			if k <= 0 {
				continue
			}
			st := barSt
			switch {
			case row < hotCut:
				st = hotSt
			case row < peakCut:
				st = peakSt
			}
			ch := musicLevel[min(k, 8)]
			for w := range gap - 1 {
				f.Set(x0+i*gap+w, r.Y+row, ch, st)
			}
		}
	}
	d.levelsOn = true
	if d.playing {
		f.Wake(f.Now.Add(time.Second / 30))
	}
}

var musicHints = []kit.Hint{
	{Key: "space", Label: "play", Priority: 4},
	{Key: "← →", Label: "seek", Priority: 3},
	{Key: "n p", Label: "next, previous", Priority: 2},
	{Key: "J K", Label: "move a track", Priority: 1},
}

var musicCtl = [...]struct {
	label string
	key   string
}{{string(rune(0xf074)), "s"}, {string(rune(0xf048)), "p"}, {string(rune(0xf04b)), "space"}, {string(rune(0xf051)), "n"}}

var musicPauseLabel = string(rune(0xf04c))

func (d *musicDemo) drawControls(f *ui.Frame, r cell.Rect) {
	w := 0
	for range musicCtl {
		w += 7
	}
	x := r.X
	textHints(f, cell.Rect{X: r.X + w + 4, Y: r.Y, W: r.W - w - 4, H: 1}, musicHints, 2)
	for i, c := range musicCtl {
		label := c.label
		if i == 2 && d.playing {
			label = musicPauseLabel
		}
		kind := kit.Secondary
		if i == 2 {
			kind = kit.Primary
		}
		var st token.State
		if i == 0 && d.shuffle {
			st = token.Selected
		}
		id := hit.Key("gallery.music.ctl").Sub(i)
		if f.Hovered(id) {
			st |= token.Hover
		}
		bw := kit.ButtonWidth(label)
		kit.Button(f, x, r.Y, label, kind, st)
		d.btns[i] = cell.Rect{X: x, Y: r.Y, W: bw, H: 1}
		f.Region(hit.Region{Rect: d.btns[i], ID: id, Kind: hit.Button, Cursor: hit.CursorPointer})
		x += bw + 2
	}
}

func (d *musicDemo) drawQueue(f *ui.Frame, r cell.Rect) {
	in, prev := chartCard(f, r, "Queue", "drag to reorder")
	defer f.Restore(prev)
	d.rows = d.rows[:0]
	order := d.queue
	for i := range order {
		y := in.Y + i*2
		if y+1 >= in.Y+in.H {
			d.rows = append(d.rows, cell.Rect{})
			continue
		}
		show := i
		if d.drag >= 0 {
			show = dragOrder(i, d.drag, d.dragTo)
		}
		t := musicTracks[order[show]]
		row := cell.Rect{X: in.X - 1, Y: y, W: in.W + 2, H: 2}
		d.rows = append(d.rows, row)
		var st token.State
		switch {
		case d.drag >= 0 && show == d.drag:
			st = token.Selected
		case d.drag < 0 && i == d.cursor:
			st = token.Hover
		}
		if f.Hovered(hit.Key("gallery.music.row").Sub(i)) && d.drag < 0 {
			st |= token.Hover
		}
		f.FillSlot(row, ui.Surface, st)
		title := ui.TextInk
		if show == d.cur {
			title = musicNow
			mark := '♪'
			f.Set(in.X, y, mark, f.Style(musicNow, st))
		} else {
			f.Text(in.X, y, smallInt(show+1), f.Style(ui.TextFaint, st), 2)
		}
		if d.drag >= 0 && show == d.drag {
			title = musicDrag
		}
		f.TextCut(in.X+3, y, t.title, f.Style(title, st), in.W-10)
		f.TextCut(in.X+3, y+1, t.artist, f.Style(ui.TextMuted, st), in.W-10)
		f.TextR(in.X+in.W, y, t.durS, f.Style(ui.TextFaint, st))
		f.Region(hit.Region{Rect: row, ID: hit.Key("gallery.music.row").Sub(i), Kind: hit.Row, Cursor: hit.CursorPointer, Index: i})
	}
}

func dragOrder(i, from, to int) int {
	switch {
	case i == to:
		return from
	case from < to && i >= from && i < to:
		return i + 1
	case from > to && i > to && i <= from:
		return i - 1
	}
	return i
}
