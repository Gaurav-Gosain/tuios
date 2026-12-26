// Package browser is the browser pane of guios2: a web page with a bar
// for the address and the history, a find bar, favicons and ad blocking.
package browser

import (
	"runtime"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/mygo/v2"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

const (
	fsBody  = 13
	fsSmall = 12
	navPoll = 500 * time.Millisecond
)

// Options are what a browser view shows and whom it tells.
type Options struct {
	// URL and Title are the page the pane shows, as the daemon last knew.
	URL, Title string
	// New makes the page. An error shows in place of the page.
	New func(rules []*mygo.ContentRules) (Page, error)
	// Tell gets the page's address and title as they change.
	Tell  func(url, title string)
	Icons *Icons
	Ads   *Ads
}

// View is the browser of one pane.
type View struct {
	o          Options
	c          *ui.Context
	page       Page
	generation uint64
	failed     string
	url        *ui.Signal[string]
	title      *ui.Signal[string]
	address    *ui.Signal[string]
	err        *ui.Signal[string]
	iconURL    *ui.Signal[string]
	back       *ui.Signal[bool]
	forward    *ui.Signal[bool]
	loading    *ui.Signal[bool]
	finding    *ui.Signal[bool]
	query      *ui.Signal[string]
	found      *ui.Signal[mygo.FindResult]
	findSeq    int
	editing    bool
	polling    bool
	told       [2]string
	in         *ui.TextInputElement
	findIn     *ui.TextInputElement
}

// New returns the browser view of a pane.
func New(o Options) *View {
	if o.URL == "" {
		o.URL = proto.BlankURL
	}
	address := o.URL
	if address == proto.BlankURL {
		address = ""
	}
	return &View{o: o, url: ui.NewSignal(o.URL), title: ui.NewSignal(o.Title), address: ui.NewSignal(address), err: ui.NewSignal(""),
		iconURL: ui.NewSignal(""), back: ui.NewSignal(false), forward: ui.NewSignal(false), loading: ui.NewSignal(false),
		finding: ui.NewSignal(false), query: ui.NewSignal(""), found: ui.NewSignal(mygo.FindResult{}), told: [2]string{o.URL, o.Title}}
}

func userAgent() string {
	if runtime.GOOS == "darwin" {
		return "Version/18.0 Safari/605.1.15"
	}
	return ""
}

func (v *View) pagePost() func(func()) {
	c, generation := v.c, v.generation
	return func(fn func()) {
		c.Post(func() {
			if v.page != nil && v.generation == generation {
				fn()
			}
		})
	}
}

func (v *View) open() {
	if v.page != nil || v.failed != "" || v.o.New == nil {
		return
	}
	page, err := v.o.New(v.o.Ads.Rules())
	if err != nil {
		v.failed = err.Error()
		return
	}
	v.page = page
	v.o.Ads.add(page)
	post := v.pagePost()
	page.Listen(Events{
		Navigated: func(url string) {
			post(func() {
				v.url.Set(url)
				v.err.Set("")
				v.iconURL.Set("")
				if !v.editing {
					v.address.Set(url)
				}
				v.sync()
				v.tell()
			})
		},
		Title: func(t string) {
			post(func() {
				v.title.Set(t)
				if url := page.URL(); url != "" {
					v.url.Set(url)
					if !v.editing {
						v.address.Set(url)
					}
				}
				v.sync()
				v.tell()
				v.findIcon()
			})
		},
		Loaded: func() {
			post(func() {
				v.sync()
				v.findIcon()
			})
		},
		Failed: func(code int, why string) {
			post(func() {
				v.sync()
				if code != -999 && why != "" {
					v.err.Set(why)
				}
			})
		},
		Gone: func() { post(page.Reload) },
	})
	if v.o.URL != proto.BlankURL {
		v.load(v.o.URL)
	}
}

func (v *View) close() {
	if v.page != nil {
		v.generation++
		v.polling = false
		v.o.Ads.remove(v.page)
		v.page.Destroy()
		v.page = nil
	}
}

func (v *View) sync() {
	if v.page == nil {
		return
	}
	back, fwd, loading := v.page.Nav()
	v.back.Set(back)
	v.forward.Set(fwd)
	v.loading.Set(loading)
	if loading && !v.polling {
		v.polling = true
		post := v.pagePost()
		time.AfterFunc(navPoll, func() {
			post(func() {
				v.polling = false
				v.sync()
			})
		})
	}
}

func (v *View) load(text string) {
	url := proto.BrowserURL(text)
	v.url.Set(url)
	v.address.Set(url)
	v.err.Set("")
	if v.page == nil {
		return
	}
	if err := v.page.Load(url); err != nil {
		v.err.Set(err.Error())
		return
	}
	v.loading.Set(true)
	v.sync()
}

func (v *View) tell() {
	at := [2]string{v.url.Peek(), v.title.Peek()}
	if at[0] == "" || at == v.told {
		return
	}
	v.told = at
	if v.o.Tell != nil {
		v.o.Tell(at[0], at[1])
	}
}

func (v *View) findIcon() {
	if v.o.Icons == nil {
		return
	}
	at, generation := v.url.Peek(), v.generation
	v.o.Icons.Find(v.page, at, func(u string) {
		if v.generation == generation && v.url.Peek() == at {
			v.iconURL.Set(u)
		}
	})
}

// FocusAddress puts the focus in the address field and selects it.
func (v *View) FocusAddress() {
	if v.in != nil {
		v.in.Focus()
		v.in.SetTextSelection(0, utf8.RuneCountInString(v.address.Peek()))
	}
}

// Find opens the find bar.
func (v *View) Find() {
	v.finding.Set(true)
	if v.findIn != nil {
		v.findIn.Focus()
		v.findIn.SetTextSelection(0, utf8.RuneCountInString(v.query.Peek()))
	}
}

func (v *View) closeFind() {
	v.finding.Set(false)
	v.found.Set(mygo.FindResult{})
	v.findSeq++
	if v.page != nil {
		go v.page.StopFind()
		v.page.Focus()
	}
}

func (v *View) search(next, backward bool) {
	if v.page == nil {
		return
	}
	q := v.query.Peek()
	v.findSeq++
	seq, page := v.findSeq, v.page
	if q == "" {
		v.found.Set(mygo.FindResult{})
		go page.StopFind()
		return
	}
	post := v.pagePost()
	go func() {
		res, err := page.Find(q, next, backward)
		post(func() {
			if err == nil && v.findSeq == seq {
				v.found.Set(res)
			}
		})
	}()
}

// View makes the pane's content: the bar and the page.
func (v *View) View() ui.Element {
	v.c = ui.Current()
	if v.o.Icons != nil {
		v.o.Icons.bind()
	}
	v.open()
	ui.OnCleanup(v.close)
	root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0))
	root.OnKey(func(k ui.KeyEvent) bool {
		cmd := k.Mods&(ui.Ctrl|ui.Super) != 0
		switch {
		case cmd && k.Key == ui.KeyF:
			v.Find()
		case cmd && k.Key == ui.KeyL:
			v.FocusAddress()
		case cmd && k.Key == ui.KeyR && v.page != nil:
			v.page.Reload()
		default:
			return false
		}
		return true
	})
	root.Children(func() {
		v.bar()
		ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			blank := func() bool { return v.url.Get() == proto.BlankURL }
			ui.Show(blank, v.blank, func() {
				if v.page == nil {
					v.cannotShow()
					return
				}
				ui.WebView(v.page.View()).Style(s.Grow(1)).Label("Page")
			})
			ui.Show(func() bool { return v.err.Get() != "" }, v.errorBar)
			ui.Show(v.finding, v.findBar)
		})
	})
	return root
}

func (v *View) bar() {
	ui.Row().Style(s.Height(theme.PaneHeader), s.NoShrink(true), s.Align(s.Center), s.Padding(0, 10), s.Gap(2)).Children(func() {
		v.navButton("Back", backIcon, v.back, func() { v.page.Back() })
		v.navButton("Forward", forwardIcon, v.forward, func() { v.page.Forward() })
		ui.DynamicOn(v.loading.Get, func(loading bool) {
			if loading {
				v.navButton("Stop", closeIcon, true, func() {
					v.page.Stop()
					v.loading.Set(false)
				})
				return
			}
			v.navButton("Reload", reloadIcon, func() bool { return v.page != nil && v.url.Get() != proto.BlankURL }, func() {
				v.page.Reload()
				v.loading.Set(true)
				v.sync()
			})
		})
		ui.Box().Style(s.Width(8), s.NoShrink(true))
		v.addressBar()
		ui.Box().Style(s.Grow(1), s.MinWidth(8))
	})
}

func (v *View) navButton(label string, svg *ui.SVG, enabled any, fn func()) {
	on := func() bool {
		switch e := enabled.(type) {
		case bool:
			return e
		case *ui.Signal[bool]:
			return e.Get()
		case func() bool:
			return e()
		}
		return false
	}
	b := ui.Box().Style(s.Width(28), s.Height(26), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.TextColor(func() s.Color {
			if !on() {
				return theme.Text4().Alpha(0.6)
			}
			return theme.Text3()
		}),
		s.Hover(s.Background(s.Palette.Surface)))
	b.Label(label).Tooltip(label).Role(ui.RoleButton).KeepFocus().Disabled(func() bool { return !on() }).OnClick(func() {
		if on() && v.page != nil {
			fn()
		}
	}).Children(func() {
		ui.Icon(svg).Style(s.Width(16), s.Height(16))
	})
}

func (v *View) addressBar() {
	frame := ui.Row().Style(s.Grow(100), s.MinWidth(120), s.MaxWidth(760), s.Height(28), s.Padding(0, 10, 0, 6), s.Gap(6), s.Radius(8),
		s.Align(s.Center), s.Background(theme.Fill), s.Cursor(s.CursorText))
	frame.Children(func() {
		icon := func() ui.ImageSource {
			if v.o.Icons == nil || v.url.Get() == proto.BlankURL {
				return nil
			}
			return v.o.Icons.For(v.url.Get(), v.iconURL.Get())
		}
		ui.Show(func() bool { return icon() != nil }, func() {
			ui.Image(icon).Style(s.Width(14), s.Height(14), s.Radius(3), s.NoShrink(true))
		}, func() {
			ui.Icon(globeIcon).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(theme.Text4))
		})
		v.in = ui.TextInputBase(v.address).Placeholder("Type an address or a search").OnSubmit(func() {
			if v.address.Peek() == "" {
				return
			}
			v.load(v.address.Peek())
			v.tell()
			if v.page != nil {
				v.page.Focus()
			}
		})
		v.in.Style(s.Grow(1), s.MinWidth(0), s.FontSize(fsBody), s.TextColor(theme.Text)).Label("Address")
		v.in.OnFocus(func(in bool) {
			v.editing = in
			if !in && v.url.Peek() != proto.BlankURL {
				v.address.Set(v.url.Peek())
			}
		})
		v.in.OnKey(func(k ui.KeyEvent) bool {
			if k.Key != ui.KeyEscape {
				return false
			}
			url := v.url.Peek()
			if url == proto.BlankURL {
				url = ""
			}
			v.address.Set(url)
			return true
		})
		if v.url.Peek() == proto.BlankURL {
			v.in.AutoFocus()
		}
	})
	frame.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && !v.editing {
			v.FocusAddress()
		}
	})
}

func (v *View) blank() {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
		ui.Icon(globeIcon).Style(s.Width(36), s.Height(36), s.TextColor(theme.Text4))
		ui.Text("Type an address or a search above").Style(s.FontSize(fsBody), s.TextColor(theme.Text3))
	})
}

func (v *View) cannotShow() {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(6), s.Padding(24)).Children(func() {
		ui.Text("guios cannot show the page.").Style(s.FontSize(fsBody), s.FontWeight(s.Medium), s.TextColor(theme.Text))
		ui.Text(v.failed).Style(s.FontSize(fsSmall), s.TextColor(theme.Text3))
	})
}

func floating() s.Attr {
	return s.Of(s.Position(s.Absolute), s.Radius(10), s.Background(theme.Raised), s.BorderWidth(1), s.BorderColor(theme.Line2),
		s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Spread: -8, Color: s.RGBA(0, 0, 0, 0.35)}))
}

func (v *View) iconButton(label string, svg *ui.SVG, fn func()) {
	ui.Box().Style(s.Width(26), s.Height(26), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.TextColor(theme.Text3),
		s.Hover(s.Background(s.Palette.Surface))).Label(label).Tooltip(label).Role(ui.RoleButton).KeepFocus().OnClick(fn).Children(func() {
		ui.Icon(svg).Style(s.Width(14), s.Height(14))
	})
}

func (v *View) errorBar() {
	ui.Row().Style(floating(), s.Top(func() float32 {
		if v.finding.Get() {
			return 52
		}
		return 8
	}), s.Left(12), s.Right(12), s.Padding(6, 6, 6, 12), s.Gap(8), s.Align(s.Center)).Label("Page error").Children(func() {
		ui.Text(v.err.Get).Style(s.FontSize(fsSmall), s.TextColor(theme.Err), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
		ui.Text("Try again").Style(s.FontSize(fsSmall), s.FontWeight(s.Medium), s.TextColor(theme.Text), s.Padding(4, 10), s.Radius(6),
			s.Background(theme.Fill), s.Hover(s.Background(s.Palette.Surface))).Role(ui.RoleButton).KeepFocus().OnClick(func() { v.load(v.url.Peek()) })
		v.iconButton("Close the error", closeIcon, func() { v.err.Set("") })
	})
}

func (v *View) findBar() {
	bar := ui.Row().Style(floating(), s.Top(8), s.Right(12), s.Height(36), s.Padding(0, 4, 0, 12), s.Gap(4), s.Align(s.Center)).Label("Find in page")
	bar.OnKey(func(k ui.KeyEvent) bool {
		if k.Key == ui.KeyEscape {
			v.closeFind()
			return true
		}
		return false
	})
	bar.Children(func() {
		ui.Icon(searchIcon).Style(s.Width(14), s.Height(14), s.TextColor(theme.Text3), s.NoShrink(true))
		v.findIn = ui.TextInputBase(v.query).Placeholder("Find").OnChange(func() { v.search(false, false) })
		v.findIn.Style(s.Width(180), s.FontSize(fsBody), s.TextColor(theme.Text)).Label("Find").AutoFocus()
		v.findIn.OnKey(func(k ui.KeyEvent) bool {
			if k.Key == ui.KeyEnter {
				v.search(true, k.Mods&ui.Shift != 0)
				return true
			}
			return false
		})
		ui.Text(func() string {
			f := v.found.Get()
			switch {
			case v.query.Get() == "":
				return ""
			case f.Matches == 0:
				return "No matches"
			}
			return strconv.Itoa(f.Active) + " of " + strconv.Itoa(f.Matches)
		}).Style(s.FontSize(fsSmall), s.TextColor(theme.Text4), s.SingleLine(true), s.MinWidth(56), s.TextAlign(s.End), s.Margin(0, 4, 0, 0))
		v.iconButton("Previous match", upIcon, func() { v.search(true, true) })
		v.iconButton("Next match", downIcon, func() { v.search(true, false) })
		v.iconButton("Close the find bar", closeIcon, v.closeFind)
	})
}
