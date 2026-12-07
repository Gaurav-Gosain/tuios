package main

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"tuios.dev/loom"
	"tuios.dev/tml"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const tabArtifacts = "artifacts"

type ckArtifact struct {
	ID      string          `json:"id"`
	Kind    string          `json:"kind"`
	Title   string          `json:"title"`
	At      int64           `json:"at"`
	Surface string          `json:"surface"`
	Open    bool            `json:"open"`
	Reason  string          `json:"reason"`
	Value   json.RawMessage `json:"value"`
	Doc     json.RawMessage `json:"doc"`
	State   json.RawMessage `json:"state"`
	Path    string          `json:"path"`
	Format  string          `json:"format"`
}

type ckArtifacts struct {
	list    []ckArtifact
	key     string
	loading bool
	err     string
	chosen  string
	snaps   map[string]*tmlView
	shots   map[string]*ui.Bitmap
}

func (a *App) artifactsOf(ag client.Agent) *ckArtifacts {
	t := &a.ck.tabs
	if t.arts == nil {
		t.arts = map[string]*ckArtifacts{}
	}
	l := t.arts[ag.Key()]
	if l == nil {
		l = &ckArtifacts{}
		t.arts[ag.Key()] = l
	}
	return l
}

func (a *App) artifactsKey(ag client.Agent) string {
	n := 0
	for i := range a.st.Sessions {
		for _, p := range a.st.Sessions[i].Panes {
			if p.Surface != "" {
				n++
			}
		}
	}
	return ag.State + "\x00" + itoa(int(ag.StateAt%1e9)) + "\x00" + itoa(n) + "\x00" + itoa(len(a.tmls))
}

func (a *App) fetchArtifacts(ag client.Agent) {
	cl := a.cockpitClient()
	l := a.artifactsOf(ag)
	if cl == nil || l.loading || ag.Host != "" || ag.Window == "" {
		return
	}
	l.loading = true
	l.key = a.artifactsKey(ag)
	go func() {
		var out struct {
			Artifacts []ckArtifact `json:"artifacts"`
		}
		err := cl.VerbInto("artifact-list", map[string]any{"window": ag.Window}, false, &out)
		a.update(func() {
			l.loading = false
			if err != nil {
				if session.VerbErrCode(err) == session.ErrVerbUnknownVerb {
					l.err = locales.ArtifactsOldDaemon()
				} else {
					l.err = err.Error()
				}
				return
			}
			l.err = ""
			l.list = out.Artifacts
			a.followArtifact(l)
		})
	}()
}

func (a *App) followArtifact(l *ckArtifacts) {
	i := slices.IndexFunc(l.list, func(it ckArtifact) bool { return it.ID == l.chosen })
	if i >= 0 && l.list[i].Open {
		return
	}
	if j := slices.IndexFunc(l.list, func(it ckArtifact) bool { return it.Open && !a.ck.artSeen[it.ID] }); j >= 0 {
		l.chosen = ""
	}
}

func (a *App) artifactCount(ag client.Agent) (n int, fresh bool) {
	l := a.ck.tabs.arts[ag.Key()]
	if l == nil {
		return 0, false
	}
	for _, it := range l.list {
		if it.Open && !a.ck.artSeen[it.ID] {
			fresh = true
		}
	}
	return len(l.list), fresh
}

func (l *ckArtifacts) selected(seen map[string]bool) int {
	if i := slices.IndexFunc(l.list, func(it ckArtifact) bool { return it.ID == l.chosen }); i >= 0 {
		return i
	}
	if i := slices.IndexFunc(l.list, func(it ckArtifact) bool { return it.Open && !seen[it.ID] }); i >= 0 {
		return i
	}
	if i := slices.IndexFunc(l.list, func(it ckArtifact) bool { return it.Open }); i >= 0 {
		return i
	}
	if len(l.list) == 0 {
		return -1
	}
	return 0
}

func (a *App) chooseArtifact(l *ckArtifacts, id string) {
	l.chosen = id
	if a.ck.artSeen == nil {
		a.ck.artSeen = map[string]bool{}
	}
	a.ck.artSeen[id] = true
}

func artifactTitle(it ckArtifact) string {
	if it.Title != "" {
		return it.Title
	}
	if it.Kind == session.ArtifactScreenshot {
		return locales.ArtifactScreenshot()
	}
	return locales.ArtifactForm()
}

func (a *App) artifactStatus(it ckArtifact) string {
	switch {
	case it.Kind == session.ArtifactScreenshot:
		return locales.ArtifactScreenshot()
	case it.Open && !a.ck.artSeen[it.ID]:
		return locales.ArtifactNew()
	case it.Open:
		return locales.ArtifactOpen()
	case it.Reason == session.TMLClosedByPerson:
		return locales.ArtifactAnswered()
	case it.Reason == session.TMLClosedByProgram:
		return locales.ArtifactClosedByAgent()
	case it.Reason == session.TMLDismissed:
		return locales.ArtifactDismissed()
	}
	return locales.ArtifactClosed()
}

func (a *App) artifactsView(c *ui.Context, pal *palette, ag client.Agent) {
	l := a.artifactsOf(ag)
	if !l.loading && l.key != a.artifactsKey(ag) {
		a.fetchArtifacts(ag)
	}
	switch {
	case ag.Host != "":
		a.ckMessage(c, pal, locales.ArtifactsNone(), locales.ArtifactsRemote())
		return
	case l.err != "" && len(l.list) == 0:
		a.ckMessage(c, pal, locales.ArtifactsNone(), l.err)
		return
	case l.loading && len(l.list) == 0:
		ui.Column(c).Grow(1).Center().Children(func() { ui.Spinner(c) })
		return
	case len(l.list) == 0:
		a.ckMessage(c, pal, locales.ArtifactsNone(), locales.ArtifactsNoneDetail())
		return
	}
	sel := l.selected(a.ck.artSeen)
	cur := l.list[sel]
	if l.chosen == "" || l.chosen != cur.ID {
		a.chooseArtifact(l, cur.ID)
	}
	ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		ui.Scroll(c.Key("arts")).Width(240).Shrink(0).Padding(12, 10).Children(func() {
			for _, it := range l.list {
				on := it.ID == cur.ID
				row := ui.Row(c.Key("art-"+it.ID)).Gap(10).Padding(7, 10).Radius(rRow).AlignItems(ui.Start).Cursor(ui.CursorPointer).Label(artifactTitle(it))
				switch {
				case on:
					chosen(row.Background(pal.rowSelected), pal)
				case row.Hovered():
					row.Background(pal.rowHover)
				}
				if row.Clicked() {
					c.Invalidate()
					a.chooseArtifact(l, it.ID)
				}
				row.Children(func() {
					dot := pal.textFaint
					switch {
					case it.Open && !a.ck.artSeen[it.ID]:
						dot = pal.attention
					case it.Open:
						dot = pal.accent
					}
					ui.Box(c).Size(8, 8).Radius(4).Background(dot).Margin(5, 0, 0, 0).Shrink(0)
					ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
						ui.Text(c, artifactTitle(it)).FontSize(fsBody).TextColor(pal.text).MaxLines(2).Ellipsis("…")
						ui.Text(c, a.artifactStatus(it)+" · "+clock(it.At/int64(time.Millisecond))).FontSize(fsSmall).TextColor(pal.textFaint).FontFeatures("tnum")
					})
				})
			}
		})
		ui.Box(c).Width(1).Shrink(0).Background(pal.divider)
		ui.Column(c.Key("art-body-" + cur.ID)).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
			a.artifactBody(c, pal, l, cur)
		})
	})
}

func (a *App) artifactBody(c *ui.Context, pal *palette, l *ckArtifacts, it ckArtifact) {
	head, sub := "", ""
	switch {
	case it.Kind == session.ArtifactScreenshot:
		head = locales.ArtifactScreenshot()
		sub = a.local().shortDir(it.Path)
	case it.Open:
		head, sub = locales.ArtifactLiveHead(), locales.ArtifactLiveDetail()
	case it.Reason == session.TMLClosedByPerson && len(it.Value) > 0:
		head, sub = locales.ArtifactAnsweredHead(), artifactValue(it.Value)
	default:
		head, sub = locales.ArtifactClosedHead(), locales.ArtifactClosedDetail()
	}
	ui.Column(c).Shrink(0).Padding(12, 14, 4, 14).Gap(2).Children(func() {
		oneLine(c, artifactTitle(it), fsBody, wSemibold).TextColor(pal.text)
		ui.Row(c).Gap(6).Children(func() {
			ui.Text(c, head).FontSize(fsSmall).FontWeight(wMedium).TextColor(pal.textMuted).SingleLine().Shrink(0)
			oneLine(c, sub, fsSmall, 0).TextColor(pal.textFaint)
		})
	})
	switch {
	case it.Kind == session.ArtifactScreenshot:
		bm := a.artifactShot(l, it)
		if bm == nil {
			return
		}
		ui.Column(c).Grow(1).MinHeight(0).Padding(8, 14, 14, 14).AlignItems(ui.Stretch).Children(func() {
			w, h := bm.Size()
			box := ui.Box(c.Key("shot")).Grow(1).MinHeight(0)
			room := box.Bounds()
			fw, fh := float32(w), float32(h)
			if room.W > 0 && room.H > 0 {
				k := min(room.W/fw, room.H/fh, 1)
				fw, fh = fw*k, fh*k
			}
			box.Children(func() { ui.Image(c, bm).Size(fw, fh).Fit(ui.Contain).Radius(rCard) })
		})
	case it.Open && it.Surface != "":
		a.drawTML(c, pal, a.tmlFor(it.Surface), "pane")
	default:
		v := a.artifactSnap(l, it)
		if v == nil {
			a.ckMessage(c, pal, locales.ArtifactsNone(), locales.ArtifactCannotDraw())
			return
		}
		ui.Column(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Opacity(0.72).Children(func() {
			a.drawTML(c, pal, v, "pane")
		})
	}
}

func artifactValue(raw json.RawMessage) string {
	var v any
	if jsonx.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	if s, ok := v.(string); ok {
		return s
	}
	return strings.TrimSpace(tml.Stringify(v))
}

func (a *App) artifactSnap(l *ckArtifacts, it ckArtifact) *tmlView {
	if len(it.Doc) == 0 {
		return nil
	}
	key := it.ID + "\x00" + it.Reason
	if v := l.snaps[key]; v != nil {
		return v
	}
	doc, err := tml.ParseJSON(it.Doc, nil)
	if err != nil {
		return nil
	}
	state := map[string]any{}
	if len(it.State) > 0 {
		_ = jsonx.Unmarshal(it.State, &state)
	}
	store, err := tml.NewStore(state, nil)
	if err != nil {
		return nil
	}
	v := &tmlView{surface: it.ID, doc: doc, store: store, view: loom.NewView(), tmpl: map[string]*tml.Template{}, title: it.Title, readOnly: true}
	if l.snaps == nil || len(l.snaps) > 32 {
		l.snaps = map[string]*tmlView{}
	}
	l.snaps[key] = v
	return v
}

func (a *App) artifactShot(l *ckArtifacts, it ckArtifact) *ui.Bitmap {
	if bm, ok := l.shots[it.ID]; ok {
		return bm
	}
	if l.shots == nil {
		l.shots = map[string]*ui.Bitmap{}
	}
	l.shots[it.ID] = nil
	path := it.Path
	go func() {
		b, err := os.ReadFile(path)
		if err != nil || len(b) > ckImageMax*4 {
			return
		}
		bm, err := ui.DecodeBitmap(b)
		if err != nil {
			return
		}
		a.update(func() { l.shots[it.ID] = bm })
	}()
	return nil
}

func (a *App) openArtifacts() {
	if !a.ck.open {
		a.toggleCockpit()
	}
	ag, ok := a.ckSelectedAgent()
	if !ok {
		a.toast(locales.MentionNoAgent())
		return
	}
	a.ckSetTab(tabArtifacts)
	l := a.artifactsOf(ag)
	a.fetchArtifacts(ag)
	if i := l.selected(a.ck.artSeen); i >= 0 {
		a.chooseArtifact(l, l.list[i].ID)
	}
}
