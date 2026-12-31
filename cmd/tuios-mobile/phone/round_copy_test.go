package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestCopyFromFileMenu(t *testing.T) {
	r := open(t, smallPages[0].device)
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.settle()
	r.walk("More", "Files", "web", "README.md", "More for README.md")
	if err := r.Click("Copy to another machine"); err != nil {
		t.Fatal(err)
	}
	r.settle()
	if err := r.Click("Downloads on laptop"); err != nil {
		t.Fatal(err)
	}
	r.asked("between devbox /home/me/src/web/README.md laptop ")
}
