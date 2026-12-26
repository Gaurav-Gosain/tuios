package browser

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2"
)

func TestPageEventsAfterClose(t *testing.T) {
	for _, name := range []string{"replacement", "closed"} {
		t.Run(name, func(t *testing.T) {
			first, second := &fakePage{}, &fakePage{}
			next := first
			var reports []string
			tt, v := tester(t, Options{New: func([]*mygo.ContentRules) (Page, error) { return next, nil }, Tell: func(url, title string) { reports = append(reports, url+" "+title) }}, true)
			defer tt.Close()
			tt.Frame()
			events := first.ev
			start := v.url.Peek()
			events.Navigated("https://old.example/")
			events.Title("stale")
			events.Failed(500, "old error")
			events.Gone()
			v.close()
			if name == "replacement" {
				next = second
				v.open()
			}
			events.Loaded()
			events.Navigated("https://late.example/")
			drained := false
			v.c.Post(func() { drained = true })
			wait(t, tt, "queued events", func() bool { return drained })
			if first.destroyed != 1 || first.reloads != 0 || second.reloads != 0 || len(reports) != 0 ||
				v.url.Peek() != start || v.title.Peek() != "" || v.err.Peek() != "" {
				t.Fatalf("events survived the old page: reports %q, reloads %d and %d, error %q", reports, first.reloads, second.reloads, v.err.Peek())
			}
			if name == "replacement" {
				second.ev.Navigated("https://new.example/")
				second.ev.Title("current")
				second.ev.Gone()
				wait(t, tt, "the new page", func() bool { return v.title.Peek() == "current" && second.reloads == 1 })
				if v.url.Peek() != "https://new.example/" || len(reports) != 2 {
					t.Fatalf("new page reports %q", reports)
				}
			}
		})
	}
}
