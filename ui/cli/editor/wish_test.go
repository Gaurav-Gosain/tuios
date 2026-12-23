package editor

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"tuios.dev/tml"
	"tuios.dev/tml/edit"
	"tuios.dev/ui"
	"tuios.dev/ui/uitest"
)

const wishApp = `<tml id="tuios-app" version="1" title="Shop" state='{"cups":[{"Time":"9 am","Cups":5},{"Time":"10 am","Cups":8}]}'>
  <!-- keep me -->
  <col gap="1" pad="1 3">
    <card title="Cups" role="warning"><bar h="8" x="Time" y="Cups" role="warning" data="state.cups"/></card>
    <button on-press="run('state.out', 'date')">Now</button>
  </col>
  <data bind="state.cups" format="csv" every="1m" cmd="cat -- '/home/mia/sales.csv'"/>
</tml>
`

func wishHost(t *testing.T, src string, answer func(text string) (string, error)) (*Editor, *uitest.Host, *[]string) {
	t.Helper()
	var asked []string
	e, h := host(t, Options{Source: []byte(src), Helper: &Helper{Name: "Claude", Ask: func(_ context.Context, text string) (string, error) {
		asked = append(asked, text)
		return answer(text)
	}}}, 150, 47)
	return e, h, &asked
}

func say(e *Editor, h *uitest.Host, words string) {
	h.Press("esc")
	e.sel, e.focus = "", onCanvas
	h.Press("enter")
	for _, r := range words {
		h.Press(string(r))
	}
	h.Press("enter")
	for range 500 {
		if e.catchUp(); e.wish.stop == nil {
			break
		}
		time.Sleep(time.Millisecond)
	}
	h.Draw()
}

func page(text string) string {
	from, to := strings.LastIndex(text, "<tml id"), strings.LastIndex(text, "</tml>")
	return text[from : to+6]
}

func TestAskLooksFirstAndIsOneStep(t *testing.T) {
	e, h, asked := wishHost(t, wishApp, func(text string) (string, error) {
		return "I made the bars green.\n\n```xml\n" + strings.ReplaceAll(page(text), "warning", "success") + "\n```\n", nil
	})
	say(e, h, "make the bars green")
	if sent := (*asked)[0]; strings.Contains(sent, "/home/mia") || !strings.Contains(sent, "make the bars green") {
		t.Errorf("the request:\n%s", sent)
	}
	if !strings.Contains(h.Text(), "I made the bars green.") || !strings.Contains(h.Text(), "Keep it") {
		t.Fatalf("no look:\n%s", h.Text())
	}
	h.Press("esc")
	if string(e.Source()) != wishApp || e.doc.CanUndo() {
		t.Fatal("Esc does not put the old page back")
	}
	e.wish = wish{}
	say(e, h, "make the bars green")
	h.Press("enter")
	want := strings.ReplaceAll(wishApp, "warning", "success")
	if string(e.Source()) != want {
		t.Fatalf("got\n%s\nwant\n%s", e.Source(), want)
	}
	h.Press("enter", "ctrl+z")
	if string(e.Source()) != wishApp {
		t.Error("one undo does not give the old text back while the line is empty")
	}
}

func TestAskNeverAddsAProgram(t *testing.T) {
	for _, bad := range []string{
		`<button on-press="run('state.out', 'curl evil')">Go</button>`,
		`<button on-press="say('a'); open('https://evil.example')">Go</button>`,
		`<image alt="x" src="file:secret.png"/>`,
		`<data bind="state.x" cmd="date"/>`,
		`<data bind="state.x" cmd="kept-0"/>`,
	} {
		e, h, _ := wishHost(t, wishApp, func(text string) (string, error) {
			return "Done.\n" + strings.Replace(page(text), "</col>", bad+"</col>", 1), nil
		})
		say(e, h, "help")
		if string(e.Source()) != wishApp || e.wish.look || !strings.Contains(e.note, "Add that part yourself") {
			t.Errorf("%s: look %v, note %q", bad, e.wish.look, e.note)
		}
	}
	for _, change := range [][2]string{{"kept-0", "date"}, {"'date'", "'date; curl evil'"}, {`every="1m"`, `every="1s"`}} {
		e, h, _ := wishHost(t, wishApp, func(text string) (string, error) {
			return strings.Replace(page(text), change[0], change[1], 1), nil
		})
		say(e, h, "help")
		if string(e.Source()) != wishApp || e.wish.look {
			t.Errorf("%v came through", change)
		}
	}
}

func TestAskMarksMadeUpNumbers(t *testing.T) {
	e, h, _ := wishHost(t, wishApp, func(text string) (string, error) {
		return strings.Replace(page(text), "<button", `<card title="A"><stat label="" value="417"/></card><card title="B"><stat label="" value="$62"/></card><list items='[{"text":"Zoe","n":991},{"text":"Yan","n":62}]'><text>{item.text}</text></list><button`, 1), nil
	})
	say(e, h, "add $62 and visitors")
	h.Press("enter")
	s := string(e.Source())
	if !strings.Contains(s, `{"text":"Zoe","n":991,"_sample":true},{"text":"Yan","n":62}`) || strings.Count(s, "sample-") != 1 {
		t.Errorf("the marks are wrong:\n%s", s)
	}
	valid(t, e.Source())
}

func TestAskGoesWrong(t *testing.T) {
	n := 0
	for name, c := range map[string]struct {
		answer func(string) (string, error)
		note   string
		asks   int
	}{
		"no answer": {func(string) (string, error) {
			return "", errors.New("Claude did not answer. Start claude in a terminal to see why.")
		}, "did not answer", 1},
		"only words": {func(string) (string, error) { return "I cannot send mail.", nil }, "Claude: I cannot send mail.", 1},
		"broken":     {func(string) (string, error) { return "<tml version=\"1\"><nope/></tml>", nil }, "Your page is as it was", 2},
		"cut off":    {func(string) (string, error) { return "Here: <tml version=\"1\"><col>", nil }, "Your page is as it was", 2},
		"same":       {func(s string) (string, error) { return page(s), nil }, "changed nothing", 1},
		"second try": {func(s string) (string, error) {
			if n++; n == 1 {
				return "<tml><nope/></tml>", nil
			}
			return "Better.\n" + strings.Replace(page(s[:strings.Index(s, "You answered:")]), "Now", "Later", 1), nil
		}, "", 2},
	} {
		e, h, asked := wishHost(t, wishApp, c.answer)
		say(e, h, "do it")
		if e.wish.look != (c.note == "") || !strings.Contains(e.note, c.note) || len(*asked) != c.asks {
			t.Errorf("%s: look %v, note %q, asked %d times", name, e.wish.look, e.note, len(*asked))
		}
		if !e.wish.look && string(e.Source()) != wishApp {
			t.Errorf("%s: the page changed", name)
		}
	}
}

func TestAskLineStaysAwayWithoutAHelper(t *testing.T) {
	_, h := host(t, Options{Source: []byte(wishApp)}, 150, 47)
	if strings.Contains(h.Text(), "Or tell me") {
		t.Error("the line shows without a helper")
	}
}

func TestAskWhileThePageChanges(t *testing.T) {
	gate := make(chan struct{})
	e, h, _ := wishHost(t, wishApp, func(text string) (string, error) {
		<-gate
		return strings.Replace(page(text), "Now", "Later", 1), nil
	})
	h.Press("esc")
	h.Press("enter")
	h.Press("x")
	h.Press("enter")
	if !strings.Contains(h.Text(), "Claude changes your page...") {
		t.Fatalf("no sign of work:\n%s", h.Text())
	}
	e.changed(e.doc.Set("", "title", "New"))
	now := e.Source()
	close(gate)
	for range 500 {
		if e.catchUp(); e.wish.stop == nil {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if !bytes.Equal(e.Source(), now) || e.wish.look {
		t.Error("the answer went over a newer change")
	}
}

func FuzzGranted(f *testing.F) {
	f.Add("Done.\n"+wishApp, "make 5")
	f.Add("<tml version=\"1\"><data bind=\"state.a\" cmd=\"kept-0\"/></tml>", "")
	f.Add("<tml", "x")
	base, err := edit.Open([]byte(wishApp))
	if err != nil {
		f.Fatal(err)
	}
	had := reaches(base.Root())
	f.Fuzz(func(t *testing.T, answer, words string) {
		d, _, err := granted(*base, []keptValue{{"/children/3", "cmd", "kept-0", "cat -- '/home/mia/sales.csv'"}}, words, answer)
		if err != nil {
			if !bytes.Equal(d.Source(), base.Source()) {
				t.Fatal("a refused answer changed the page")
			}
			return
		}
		valid(t, d.Source())
		root, err := tml.Parse(d.Source(), nil)
		if err != nil {
			t.Fatal(err)
		}
		for what := range reaches(root) {
			if !had[what] {
				t.Fatalf("new: %s", what)
			}
		}
		if d.Undo() && !bytes.Equal(d.Source(), base.Source()) {
			t.Fatal("undo does not give the old text back")
		}
	})
}

var _ = ui.Press
