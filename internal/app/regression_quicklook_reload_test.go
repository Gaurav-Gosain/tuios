package app

import "testing"

func TestQuickLookReturnWhileAnotherReadFinishes(t *testing.T) {
	for _, kind := range []string{"pdf", "video", "text"} {
		t.Run(kind, func(t *testing.T) {
			m := &OS{}
			q := &m.quickLook
			a := quickLookTarget{name: "one", path: "one"}
			b := quickLookTarget{name: "two", path: "two"}
			q.open, q.target, q.fetching = true, a, true
			q.res = &quickLookResult{kind: kind, target: a}
			m.quickLookShow(b)
			m.quickLookShow(a)
			switch kind {
			case "pdf":
				m.applyQuickLookPage(quickLookPageMsg{target: a, cancelled: true})
			case "video":
				m.applyQuickLookFilm(quickLookFilmMsg{target: a, cancelled: true})
			case "text":
				m.applyQuickLookWindow(quickLookWindowMsg{target: a})
			}
			if !q.fetching || q.target != a {
				t.Fatal("The preview has no read for the current file.")
			}
		})
	}
}
