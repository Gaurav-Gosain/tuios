package editor

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"tuios.dev/ui"
	"tuios.dev/ui/uitest"
)

const lostApp = `<tml id="tuios-app" version="1" title="Shop" state='{"cups":[{"Time":"9 am","Cups":5},{"Time":"10 am","Cups":8}],"cups_time":"10:42","cups_error":""}'>
  <col gap="1" pad="1 3">
    <card title="Cups today" role="error"><stat label="" value="{round(sum(state.cups, 'Cups'), 2)}" role="error"/></card>
    <card title="Cups by hour" role="warning"><bar h="12" x="Time" y="Cups" role="warning" data="state.cups"/></card>
  </col>
  <data bind="state.cups" format="csv" every="1m" cmd="cat -- '/old/sales.csv'"/>
</tml>`

type disk struct {
	sync.Mutex
	files map[string]string
}

func (d *disk) read(name string) ([]byte, error) {
	d.Lock()
	defer d.Unlock()
	if s, ok := d.files[name]; ok {
		return []byte(s), nil
	}
	return nil, errors.New(baseName(name) + " is not there")
}

func (d *disk) there(name string) error { _, err := d.read(name); return err }

func (d *disk) list(string) (Folder, error) {
	d.Lock()
	defer d.Unlock()
	f := Folder{Name: "Files"}
	for name := range d.files {
		f.Files = append(f.Files, File{Name: baseName(name), Path: name})
	}
	return f, nil
}

func lostHost(t *testing.T, d *disk, w, h int) (*Editor, *uitest.Host, func(string)) {
	t.Helper()
	woken := make(chan struct{}, 100)
	allowed := ""
	e, host := host(t, Options{Source: []byte(lostApp), Read: d.read, There: d.there, List: d.list,
		Allow: func(cmd string) { allowed = cmd }, Wake: func() { woken <- struct{}{} }}, w, h)
	host.Draw()
	return e, host, func(want string) {
		t.Helper()
		for limit := time.After(10 * time.Second); ; {
			host.Send(ui.Event{})
			if strings.Contains(host.Text(), want) || want != "" && strings.Contains(allowed, want) {
				return
			}
			select {
			case <-woken:
			case <-limit:
				t.Fatalf("no %q:\n%s", want, host.Text())
			}
		}
	}
}

func TestFileIsGone(t *testing.T) {
	d := &disk{files: map[string]string{"/new/shop.csv": "Time,Cups\n9 am,6\n10 am,9\n", "/new/staff.csv": "Name,Age\nMia,31\n"}}
	e, h, until := lostHost(t, d, 150, 44)
	was := string(e.Source())
	until("sales.csv is not there")
	has(t, h, "From 10:42", "Numbers from 10:42", "Pick file", "Try again", "5", "8")
	if n := strings.Count(h.Text(), "Pick file"); n != 1 {
		t.Fatalf("%d buttons to pick the file:\n%s", n, h.Text())
	}

	click(t, h, "Try again")
	has(t, h, "Sales.csv is still not there.")
	if string(e.Source()) != was {
		t.Fatal("Try again changed the file with no numbers to show")
	}

	click(t, h, "Pick file")
	click(t, h, "staff.csv")
	has(t, h, "staff.csv")
	h.Press("esc")
	if string(e.Source()) != was {
		t.Fatalf("a file with other columns is in the app:\n%s", e.Source())
	}

	click(t, h, "Pick file")
	click(t, h, "shop.csv")
	until("/new/shop.csv")
	src := string(e.Source())
	valid(t, e.Source())
	if !strings.Contains(src, "cat -- '/new/shop.csv'") || !strings.Contains(src, `{"Time":"9 am","Cups":6}`) || strings.Contains(h.Text(), "Try again") {
		t.Fatalf("%s\n%s", src, h.Text())
	}
	h.Press("esc", "ctrl+z")
	if string(e.Source()) != was {
		t.Fatalf("undo does not give the old file back:\n%s", e.Source())
	}
}

func TestFileComesBack(t *testing.T) {
	d := &disk{files: map[string]string{}}
	e, h, until := lostHost(t, d, 80, 24)
	until("sales.csv is not there")
	has(t, h, "Pick", "Again")
	d.Lock()
	d.files["/old/sales.csv"] = "Time,Cups\n9 am,7\n"
	d.Unlock()
	h.Advance(61 * time.Second)
	for limit := time.Now().Add(10 * time.Second); strings.Contains(h.Text(), "is not there"); h.Send(ui.Event{}) {
		if time.Now().After(limit) {
			t.Fatalf("the editor does not look again:\n%s", h.Text())
		}
		time.Sleep(time.Millisecond)
	}
	if e.doc.CanUndo() {
		t.Fatal("looking for a file changed the app")
	}
}

func TestWhen(t *testing.T) {
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	for at, want := range map[time.Time]string{
		now.Add(-time.Hour): "08:00", now.Add(-12 * time.Hour): "Tue 21:00", now.AddDate(0, 0, -6): "Thu 09:00", now.AddDate(0, 0, -7): "16 Dec 09:00", now.Add(time.Hour): "10:00",
	} {
		if got := clockAt(at, now); got != want {
			t.Errorf("%v: %s, want %s", at, got, want)
		}
	}
}
