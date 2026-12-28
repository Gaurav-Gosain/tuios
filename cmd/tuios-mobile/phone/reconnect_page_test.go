package phone

import (
	"fmt"
	"testing"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestNewerPageWinsWhileReconnecting(t *testing.T) {
	for _, width := range []float32{393, 1280} {
		for _, result := range []string{"live", "closed", "timeout", "tab change", "no newer page"} {
			t.Run(fmt.Sprintf("%g/%s", width, result), func(t *testing.T) {
				reader, writer := question("1"), otherAgent(question("2"))
				writer.RequestID = ""
				r := askApp(t, width, 844, reader, writer)
				r.link(dc.TransportConnecting, 1)
				r.openItem(writer.ID)
				r.sees("Connecting to devbox")
				if result == "tab change" {
					r.a.SetTab(TabMore)
					r.settle()
				} else if result != "no newer page" {
					r.a.Open(Route{Kind: routeTalk, Machine: "devbox", Session: "web", Window: "w1", Title: "reader"}, false)
					r.settle()
					if page := r.page(); page.Window != "w1" {
						t.Fatalf("reader did not open: %+v", page)
					}
				}
				switch result {
				case "timeout":
					r.pass(wantFor)
				case "closed":
					r.items(reader)
					r.link(dc.TransportUp, 1)
				default:
					r.link(dc.TransportUp, 1)
				}
				r.settle()
				if result == "tab change" {
					if r.a.tab.Peek() != TabMore {
						t.Error("the app left More")
					}
					return
				}
				want := "w1"
				if result == "no newer page" {
					want = "w2"
				}
				if page := r.page(); page.Window != want || page.Kind != routeTalk {
					t.Errorf("after %s opened %q (%v), want %q", result, page.Window, page.Kind, want)
				}
			})
		}
	}
}
