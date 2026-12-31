// Command tuios-mobile is the tuios app for phones, foldables and tablets,
// on MyGo. It pairs with computers by the QR code of tuios pair, reaches
// each one's daemon over tuios:// (TRP) when the computer runs tuios server
// --listen and over the tuios host link (SSH) otherwise, and shows the
// agents that wait for the person, their sessions and their panes.
//
//	mygo dev -platform android ./cmd/tuios-mobile
//
// See README.md beside this file. The screens are in package phone.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"
	"github.com/Gaurav-Gosain/mygo/v2/plugins/camera"
	"github.com/Gaurav-Gosain/mygo/v2/plugins/permissionflow"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/voice"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/fold"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/hwinput"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/lockcard"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/media"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/viewer"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/pairclient"
)

const appVersion = "tuios-mobile 0.1.0"

var started = time.Now()

func main() {
	log.SetPrefix("tuios-mobile: ")
	shared := &incoming{}
	mygo.App.OnOpenFile(shared.add)
	mygo.App.OnOpenShare(func(s mygo.IncomingShare) { shared.words(s.Text) })
	first := &touches{}
	mygo.App.OnOpenURL(first.links.take)
	mygo.App.OnNotificationClick(first.notes.take)
	mygo.App.OnNotificationAction(func(id, action, text string) { first.actions.take(picked{id, action, text}) })
	if runtime.GOOS == "ios" {
		livecard.OnAnswer(func(ask, answer string) { first.answers.take(picked{id: ask, action: answer}) })
	}
	mygo.App.WhenReady(func() { start(shared, first) })
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func start(shared *incoming, first *touches) {
	log.Printf("ready after %d ms", time.Since(started).Milliseconds())
	if err := phone.RegisterTextFonts(); err != nil {
		log.Printf("fonts: %v", err)
	}
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		dir = os.TempDir()
	} else if runtime.GOOS == "ios" {
		if err := takeOver(dir); err != nil {
			log.Printf("the folder of the test app: %v", err)
		}
	}
	set := loadSettings(dir)
	themeSource(set)
	mygo.Haptics.SetEnabled(!set.NoHaptics)

	var win *mygo.Window
	var once sync.Once
	var note *notifier
	var follow cardOwner
	var push *pusher
	var app *phone.App
	redraw := func() {
		if app != nil {
			app.Redraw()
			if app.Settings().OnlyTerminals {
				return
			}
		}
		if note != nil {
			go note.sync()
		}
		if follow != nil {
			go follow.sync()
		}
		if push != nil {
			push.kick()
		}
	}
	b, err := backendWithSettings(dir, redraw, newNode(dir), set)
	if err != nil {
		log.Fatal(err)
	}
	b.watchRoute()
	log.Printf("public key: %s", b.PublicKey())

	var allowed, known, lowered, asking atomic.Bool
	allowed.Store(true)
	checkNotify := func() {
		lowered.Store(livecard.Lowered())
		st, err := permissionflow.Check(permissionflow.Notifications)
		allowed.Store(st == permissionflow.Granted || errors.Is(err, errors.ErrUnsupported))
		known.Store(true)
		log.Printf("notify: the system says %v (%v)", st, err)
		redraw()
	}
	go checkNotify()
	gate := newCameraGate(func() {
		if app != nil {
			app.Redraw()
		}
	})
	go gate.check()
	mygo.App.OnDidBecomeActive(func() {
		go checkNotify()
		go gate.check()
	})

	var cam *camera.Camera
	hooks := phone.Hooks{
		Tailnet: b.tailscale(),
		Pick:    media.Pick,
		Clip:    clipKind,
		AskNotify: func() {
			asking.Store(true)
			redraw()
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
				defer cancel()
				if _, err := permissionflow.Request(ctx, permissionflow.Notifications); err != nil {
					log.Printf("notify: ask: %v", err)
				}
				asking.Store(false)
				checkNotify()
			}()
		},
		NotifyBlocked: func() bool { return !allowed.Load() && !asking.Load() },
		NotifySettings: func() {
			if err := permissionflow.OpenSettings(permissionflow.Notifications); err != nil {
				log.Printf("notify: settings: %v", err)
			}
		},
		LoadHolds: func() []byte {
			data, _ := os.ReadFile(filepath.Join(dir, "holds.json"))
			return data
		},
		SaveHolds: func(data []byte) {
			if err := os.WriteFile(filepath.Join(dir, "holds.json"), data, 0o600); err != nil {
				log.Printf("save holds: %v", err)
			}
		},
		Keep: func(name string, data []byte) error { return writeKept(dir, name, data) },
		Kept: func(name string) []byte {
			data, _ := os.ReadFile(filepath.Join(dir, name+".json"))
			return data
		},
		Looked: func() {
			if note != nil {
				go note.sync()
			}
			if follow != nil {
				go follow.sync()
			}
		},
		LiveCard:    livecard.Here(),
		CardInWords: runtime.GOOS == "android",
		CardLowered: lowered.Load,
		RaiseCard: func() {
			if err := livecard.Raise(); err != nil {
				log.Printf("live card: settings: %v", err)
			}
		},
		OneForm: !lockcard.Here(),
		Version: appVersion,
		Copy:    func(s string) { mygo.Clipboard.WriteText(s) },
		Feel:    playFeel,
		KeepOn:  screenKeeper(),
		LowBattery: func() bool {
			b := mygo.Power.Battery()
			return b.LowPower || !b.Charging && b.Level >= 0 && b.Level <= 0.2
		},
		SaveSettings: func(s phone.Settings) {
			saveSettings(dir, s)
			wasOnly := b.onlyTerminals.Load()
			b.setOnlyTerminals(s.OnlyTerminals)
			mygo.Haptics.SetEnabled(!s.NoHaptics)
			themeSource(s)
			if wasOnly && s.OnlyTerminals {
				return
			}
			go note.sync()
			go follow.sync()
			if push != nil {
				go push.settingsChanged()
			}
		},
		PushStatus: func() string {
			if push == nil {
				return ""
			}
			return push.Status()
		},
		Scan: func(found func(string)) ui.Element {
			if cam == nil {
				cam, err = camera.New(win, camera.Options{OnCode: func(code camera.Code) {
					found(code.Text)
					app.Redraw()
				}})
				if err != nil {
					log.Printf("camera: %v", err)
					cam = nil
					gate.none()
				}
			}
			if cam == nil {
				return ui.Box()
			}
			return ui.WebView(cam)
		},
		Camera:    gate.state,
		AskCamera: gate.ask,
		CameraSettings: func() {
			if err := permissionflow.OpenSettings(permissionflow.Camera); err != nil {
				log.Printf("camera: settings: %v", err)
			}
		},
		ScanDone: func() {
			if cam != nil {
				cam.Destroy()
				cam = nil
			}
		},
	}
	pages := newPreviews(b, dir, func() *mygo.Window { return win }, func() {
		if app != nil {
			app.Redraw()
		}
	})
	pages.asks = func(machine string) func(string) { return note.ask(machine) }
	pages.hooks(&hooks)
	if runtime.GOOS == "ios" {
		hooks.KeepRunning = mygo.Power.KeepRunning
		hooks.PushStatus, hooks.AskWeb, hooks.OpenPage = nil, nil, nil
	} else {
		hooks.Dictate = media.Dictate
		if runtime.GOOS == "android" && voice.Available {
			store := voice.Store(filepath.Join(dir, "speech"))
			hooks.Speech = &phone.Speech{Read: media.ReadAnswer, Install: store.Install, Open: store.Open, Listen: media.Listen}
		}
	}
	store, err := b.openFiles(func() {
		if app != nil {
			app.FilesChanged()
		}
	})
	if err != nil {
		log.Printf("files: %v", err)
	} else {
		own := fileDevice{Store: store, private: dir}
		hooks.Paste = own.paste
		hooks.Files, hooks.SavePicture, hooks.SharePicture = own, own.savePicture, own.sharePicture
		if viewer.Here() {
			hooks.CanOpen, hooks.DrawPicture, hooks.DrawPDF = true, viewer.Picture, viewer.PDF
		}
	}
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		hooks.Shoot = media.Shoot
	}
	hooks.Working = func(words string) func() { return mygo.Power.KeepRunning(words) }
	if hooks.Speech != nil {
		hooks.Speech.ProjectNames = func(machine, dir string) []string {
			var names []string
			var result struct {
				Worktrees []struct {
					Branch string
					Gone   bool
				}
			}
			if b.Call(machine, "list-worktrees", nil, &result) == nil {
				for _, w := range result.Worktrees {
					if !w.Gone {
						names = append(names, w.Branch)
					}
					if len(names) >= 32 {
						break
					}
				}
			}
			if dir != "" && hooks.Files != nil {
				if page, err := hooks.Files.Open(machine, dir, 0, false); err == nil {
					for _, file := range page.Entries {
						if !file.Folder() {
							names = append(names, file.Name)
						}
					}
				}
			}
			return names
		}
	}
	app = phone.New(b, hooks, set)
	if store != nil {
		shared.ready(fileDevice{Store: store, private: dir}, app.Incoming, app.IncomingText)
		mygo.App.OnDidBecomeActive(store.Wake)
	}
	note = newNotifier(b, app, systemTray{}, dir, func() bool { return app.Settings().Notifies() && allowed.Load() })
	note.disabled = func() bool { return app.Settings().OnlyTerminals }
	note.wants = func(machine string, it *dc.AttentionItem) bool { return app.Settings().AlertsFor(machine, it) }
	note.muted = app.Mute
	if runtime.GOOS == "ios" {
		note.most = alertRoom + 1
	}
	hush := func(k phone.AgentKey) bool {
		set := app.Settings()
		return !set.Notifications || set.Mutes(k.Machine, k.Window)
	}
	note.known, note.lock = known.Load, func() phone.LockRule { return app.Settings().Lock }
	wants := func() bool { s := app.Settings(); return livecard.Here() && !s.OnlyTerminals && !s.NoLiveCard }
	face := cardFace{ask: note.askOf, look: func() (livecard.Look, bool) { s := app.Settings(); return s.LiveCardLook, s.Grey }}
	face.work = newCardWork(b, func() { follow.sync() })
	cards, begin := wants, func() {}
	if runtime.GOOS == "ios" {
		note.awake = func() func() { return mygo.Power.KeepRunning("Sending your answer") }
		note.handled = func(ask string) {
			go func() {
				if err := livecard.Answered(ask); err != nil {
					log.Printf("live card: %v", err)
				}
			}()
		}
		k := newKeeper(b, app, systemActivity{}, wants, note.lock, b.Hold, func(keys []byte) {
			if err := writeKept(dir, "livecard", keys); err != nil {
				log.Printf("live card: %v", err)
			}
		})
		k.face, k.moved, k.hush = face, note.sync, hush
		kept, _ := os.ReadFile(filepath.Join(dir, "livecard.json"))
		follow = k
		begin = func() { k.begin(kept) }
	} else {
		cards = func() bool { return wants() && allowed.Load() }
		f := newFollower(b, app, systemCard{}, cards, note.lock, b.Hold)
		f.face, f.moved, f.hush = face, note.sync, hush
		follow = f
	}
	note.answered, note.moved = follow.answered, follow.sync
	note.cards, note.holds = cards, follow.holds
	go begin()
	note.live = func(hide bool) {
		if hide {
			go follow.hide()
			return
		}
		if app.Settings().OnlyTerminals {
			app.OpenFollowed(follow.opens())
			return
		}
		go func() { app.OpenFollowed(whenKnown(b, follow.opens)) }()
	}
	if runtime.GOOS == "ios" {
		livecard.OnHide(func() { note.live(true) })
	}
	first.links.ready(func(url string) {
		log.Printf("open %s", strings.SplitN(url, "?", 2)[0])
		switch {
		case pairclient.IsLink(url):
			app.OpenLink(url)
		case url == livecard.Link:
			note.live(false)
		}
	})
	note.watch()
	if set.OnlyTerminals {
		go note.sync()
	}
	first.notes.ready(note.tapped)
	first.actions.ready(func(p picked) { note.action(p.id, p.action, p.text) })
	first.answers.ready(func(p picked) { note.cardAnswer(p.id, p.action) })
	if runtime.GOOS != "ios" {
		push = newPusher(b, note, dir, func() bool { s := app.Settings(); return !s.OnlyTerminals && s.PushClosed })
		go push.sync()
	}
	tell := func(away bool) {
		b.SetAway(away)
		app.SetAway(away)
		go follow.setAway(away)
	}
	leaves, comes := func() { tell(true) }, func() { tell(false) }
	if runtime.GOOS == "ios" {
		p := newPresence(func() func() { return mygo.Power.KeepRunning("Keeping the connection open") }, b.held, tell, afterOnMain)
		leaves, comes = p.leaves, p.comes
		mygo.Power.OnSuspend(leaves)
	}
	mygo.App.OnDidResignActive(leaves)
	mygo.App.OnDidBecomeActive(comes)
	mygo.Network.OnChanged(func(mygo.NetworkStatus) { go b.networkChanged() })

	win = mygo.NewWindow(mygo.WindowOptions{
		Title:   "tuios",
		Width:   420,
		Height:  860,
		Content: ui.View(app.View),
	})
	hwinput.Watch(func(f hwinput.Facts) {
		log.Printf("input: keyboard %v, pointer %v, multi-window %v", f.Keyboard, f.Pointer, f.MultiWindow)
		b.setModel(f.Model)
		b.setFacts(func(s *phone.Snapshot) { s.Keyboard, s.Pointer = f.Keyboard, f.Pointer })
	})
	fold.Watch(func(st fold.State) {
		log.Printf("fold: %s, hinge %v,%v %vx%v, separating %v", st.Posture, st.X, st.Y, st.W, st.H, st.Separating)
		b.setFacts(func(s *phone.Snapshot) {
			s.Fold = phone.Fold{Hinge: appui.Rect{X: st.X, Y: st.Y, W: st.W, H: st.H}, Separating: st.Separating}
			switch st.Posture {
			case fold.Book:
				s.Fold.Posture = appui.Book
			case fold.Tabletop:
				s.Fold.Posture = appui.Tabletop
			default:
				s.Fold.Posture = appui.Flat
			}
		})
	})
	once.Do(func() { log.Printf("first window after %d ms", time.Since(started).Milliseconds()) })
}

func afterOnMain(d time.Duration, fn func()) (stop func()) {
	stopped := false
	t := time.AfterFunc(d, func() {
		mygo.RunOnMain(func() {
			if !stopped {
				fn()
			}
		})
	})
	return func() {
		stopped = true
		t.Stop()
	}
}

func whenKnown(b phone.Backend, opens func() phone.AgentKey) phone.AgentKey {
	for start := time.Now(); time.Since(start) < openWait; time.Sleep(100 * time.Millisecond) {
		k := opens()
		if k.Window == "" && time.Since(start) > time.Second {
			break
		}
		for _, m := range b.Snapshot().Machines {
			if m.Name != k.Machine {
				continue
			}
			for _, ag := range m.State.Agents {
				if ag.Session == k.Session && ag.Window == k.Window {
					return k
				}
			}
			if m.State.Fresh() {
				return k
			}
		}
	}
	return phone.AgentKey{}
}

const openWait = 8 * time.Second

func writeKept(dir, name string, data []byte) error {
	path := filepath.Join(dir, name+".json")
	f, err := os.CreateTemp(dir, name+"-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(data)
	err = errors.Join(err, f.Sync(), f.Close())
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func loadSettings(dir string) phone.Settings {
	s := phone.Settings{Notifications: true, FitPanes: true}
	if data, err := os.ReadFile(filepath.Join(dir, "settings.json")); err == nil {
		_ = json.Unmarshal(data, &s)
	} else if errors.Is(err, os.ErrNotExist) {
		s.ChooseMode = true
		for _, name := range []string{"machines.json", "id_ed25519", "seen.json", "terminal.json"} {
			if _, err := os.Stat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
				s.ChooseMode = false
				break
			}
		}
	}
	return s
}

func saveSettings(dir string, s phone.Settings) {
	data, _ := json.MarshalIndent(s, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), data, 0o600); err != nil {
		log.Printf("save settings: %v", err)
	}
}

func playFeel(f phone.Feel) {
	switch f {
	case phone.FeelDone:
		mygo.Haptics.Success()
	case phone.FeelWrong:
		mygo.Haptics.Error()
	default:
		mygo.Haptics.Selection()
	}
}

func themeSource(s phone.Settings) {
	switch s.Appearance {
	case phone.AppearanceDark:
		mygo.Theme.SetSource(mygo.ThemeDark)
	case phone.AppearanceLight:
		mygo.Theme.SetSource(mygo.ThemeLight)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}
