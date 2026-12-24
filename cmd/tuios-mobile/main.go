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

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/fold"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/hwinput"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/lockcard"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/media"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/viewer"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/pairclient"
)

const appVersion = "tuios-mobile 0.1.0"

var started = time.Now()

func main() {
	log.SetPrefix("tuios-mobile: ")
	shared := &incoming{}
	mygo.App.OnOpenFile(shared.add)
	mygo.App.OnOpenShare(func(s mygo.IncomingShare) { shared.words(s.Text) })
	mygo.App.WhenReady(func() { start(shared) })
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func start(shared *incoming) {
	log.Printf("ready after %d ms", time.Since(started).Milliseconds())
	if err := phone.RegisterFonts(); err != nil {
		log.Printf("fonts: %v", err)
	}
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		dir = os.TempDir()
	}
	set := loadSettings(dir)
	themeSource(set)
	mygo.Haptics.SetEnabled(!set.NoHaptics)

	var win *mygo.Window
	var once sync.Once
	var note *notifier
	var follow *follower
	var push *pusher
	var app *phone.App
	redraw := func() {
		if app != nil {
			app.Redraw()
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
	b, err := newBackendOn(dir, redraw, newNode(dir))
	if err != nil {
		log.Fatal(err)
	}
	b.watchRoute()
	log.Printf("public key: %s", b.PublicKey())

	var allowed atomic.Bool
	checkNotify := func() {
		st, err := permissionflow.Check(permissionflow.Notifications)
		allowed.Store(st == permissionflow.Granted || errors.Is(err, errors.ErrUnsupported))
		if app != nil {
			app.Redraw()
		}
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
		AskNotify: func() {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
				defer cancel()
				if _, err := permissionflow.Request(ctx, permissionflow.Notifications); err != nil {
					log.Printf("notify: ask: %v", err)
				}
				checkNotify()
			}()
		},
		NotifyBlocked: func() bool { return !allowed.Load() },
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
		LiveCard: livecard.Here(),
		OneForm:  !lockcard.Here(),
		Version:  appVersion,
		Copy:     func(s string) { mygo.Clipboard.WriteText(s) },
		Feel:     playFeel,
		SaveSettings: func(s phone.Settings) {
			saveSettings(dir, s)
			mygo.Haptics.SetEnabled(!s.NoHaptics)
			themeSource(s)
			go note.sync()
			go follow.sync()
			if push != nil {
				go push.sync()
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
	}
	store, err := b.openFiles(func() {
		if app != nil {
			app.FilesChanged()
		}
	})
	if err != nil {
		log.Printf("files: %v", err)
	} else {
		hooks.Files = fileDevice{Store: store, private: dir}
		if viewer.Here() {
			hooks.CanOpen, hooks.DrawPicture, hooks.DrawPDF = true, viewer.Picture, viewer.PDF
		}
	}
	hooks.Working = func(words string) func() { return mygo.Power.KeepRunning(words) }
	app = phone.New(b, hooks, set)
	if store != nil {
		shared.ready(fileDevice{Store: store, private: dir}, app.Incoming, app.IncomingText)
		mygo.App.OnDidBecomeActive(store.Wake)
	}
	note = newNotifier(b, app, systemTray{}, dir, func() bool { return app.Settings().Notifications && allowed.Load() })
	note.lock = func() phone.LockRule { return app.Settings().Lock }
	follow = newFollower(b, app, systemCard{}, func() bool {
		return livecard.Here() && !app.Settings().NoLiveCard && (allowed.Load() || runtime.GOOS == "ios")
	}, note.lock, b.Hold)
	note.answered = follow.answered
	note.live = func(hide bool) {
		if hide {
			go follow.hide()
			return
		}
		go func() { app.OpenFollowed(follow.opens()) }()
	}
	if runtime.GOOS == "ios" {
		follow.early = true
		livecard.OnHide(func() { note.live(true) })
	}
	mygo.App.OnOpenURL(func(url string) {
		log.Printf("open %s", strings.SplitN(url, "?", 2)[0])
		switch {
		case pairclient.IsLink(url):
			app.OpenLink(url)
		case url == livecard.Link:
			note.live(false)
		}
	})
	note.watch()
	if runtime.GOOS != "ios" {
		push = newPusher(b, note, dir, func() bool { return app.Settings().PushClosed })
		go push.sync()
	}
	awake := func(bool) {}
	if runtime.GOOS == "ios" {
		awake = stayAwake(b.held)
	}
	leave := func(away bool) func() {
		return func() {
			awake(away)
			b.SetAway(away)
			app.SetAway(away)
			go follow.setAway(away)
		}
	}
	mygo.App.OnDidResignActive(leave(true))
	mygo.App.OnDidBecomeActive(leave(false))
	if runtime.GOOS == "ios" {
		mygo.Power.OnSuspend(leave(true))
		go follow.setAway(false)
	}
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

func stayAwake(held func() bool) func(on bool) {
	var release func()
	var since time.Time
	var rest *time.Timer
	sleep := func() {
		if release != nil {
			release()
			release = nil
			log.Printf("awake: off")
		}
	}
	later := func(d time.Duration, may func() bool) {
		if rest != nil {
			rest.Stop()
		}
		var t *time.Timer
		t = time.AfterFunc(d, func() {
			mygo.RunOnMain(func() {
				if rest == t && may() {
					sleep()
				}
			})
		})
		rest = t
	}
	return func(on bool) {
		if !on {
			later(awakeAfter, func() bool { return true })
			return
		}
		later(pauseAfter+2*time.Second, func() bool { return !held() })
		if release != nil && time.Since(since) < awakeMost {
			return
		}
		sleep()
		release, since = mygo.Power.KeepRunning("Agents at work"), time.Now()
		log.Printf("awake: on")
	}
}

const (
	awakeAfter = 5 * time.Second
	awakeMost  = 15 * time.Second
)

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
