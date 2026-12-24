//go:build mygo0

package phone

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

var backCases = map[string]func(t *testing.T) (*App, *ui.Tester){
	"ask": func(t *testing.T) (*App, *ui.Tester) {
		a, _, tt := splitView(t, false)
		a.renamePane(*a.top(), "api")
		return a, tt
	},
	"menu": func(t *testing.T) (*App, *ui.Tester) {
		a, _, tt := tabletPane(t, 80, 800)
		click(t, tt, "Pane menu")
		return a, tt
	},
	"find": func(t *testing.T) (*App, *ui.Tester) {
		a, _, tt := tabletPane(t, 80, 800)
		a.openFind(*a.top())
		return a, tt
	},
	"selection": func(t *testing.T) (*App, *ui.Tester) {
		a, p, tt := tabletPane(t, 80, 800)
		_, _ = p.t.Write([]byte("some words"))
		p.t.Select(p.t.PointAt(0, 0))
		p.t.Extend(p.t.PointAt(6, 0))
		return a, tt
	},
	"tray": func(t *testing.T) (*App, *ui.Tester) {
		r := barApp(t, 393, 852)
		r.a.openTray(trayActions, *r.a.top(), false)
		return r.a, r.tt
	},
	"enlarged": func(t *testing.T) (*App, *ui.Tester) {
		a, _, tt := splitView(t, true)
		click(t, tt, "Enlarge pane")
		return a, tt
	},
	"sheet": func(t *testing.T) (*App, *ui.Tester) {
		r := safeApp(t, 393, 852, question("q1"))
		it := question("q1")
		r.a.OpenItem(Row{Machine: "devbox", Item: &it})
		return r.a, r.tt
	},
	"snooze": func(t *testing.T) (*App, *ui.Tester) {
		r := safeApp(t, 393, 852, question("q1"))
		it := question("q1")
		r.a.OpenItem(Row{Machine: "devbox", Item: &it})
		frames(r.tt)
		click(t, r.tt, "Snooze")
		return r.a, r.tt
	},
	"restore": func(t *testing.T) (*App, *ui.Tester) {
		r, _ := reviewApp(t, 390, 844, twelve()...)
		r.openReview(t, 4)
		click(t, r.tt, "Restore this checkpoint")
		return r.a, r.tt
	},
	"jump": func(t *testing.T) (*App, *ui.Tester) {
		r, _ := reviewApp(t, 390, 844, twelve()...)
		r.openReview(t, 4)
		r.a.openJump(r.a.reviewOf(*r.a.top()))
		return r.a, r.tt
	},
	"comment": func(t *testing.T) (*App, *ui.Tester) {
		b, a, tt := talkApp(t, 20, 393, 852)
		openReader(t, b, tt)
		a.comment = &commentEditor{route: *a.top(), index: -1, note: replyComment{Quote: "a line"}}
		return a, tt
	},
	"quote": func(t *testing.T) (*App, *ui.Tester) {
		b, a, tt := talkApp(t, 20, 393, 852)
		openReader(t, b, tt)
		a.comment = &commentEditor{route: *a.top(), index: -1, selection: &quoteSelection{text: ui.NewTextBuffer("a line"), span: ui.TextInputRange{End: 1}}}
		return a, tt
	},
	"page": func(t *testing.T) (*App, *ui.Tester) {
		r := previewApp(t)
		r.openShop(t)
		r.page.mu.Lock()
		r.page.st.CanBack = true
		r.page.mu.Unlock()
		return r.a, r.tt
	},
	"page-question": func(t *testing.T) (*App, *ui.Tester) {
		r := previewApp(t)
		r.openShop(t)
		r.page.mu.Lock()
		r.page.st.WantsFile = true
		r.page.mu.Unlock()
		return r.a, r.tt
	},
	"pick": func(t *testing.T) (*App, *ui.Tester) {
		r := previewApp(t)
		r.openShop(t)
		click(t, r.tt, "Comment on the page")
		return r.a, r.tt
	},
	"page-comment": func(t *testing.T) (*App, *ui.Tester) {
		r := previewApp(t)
		r.openShop(t)
		r.a.preview.el = &PageElement{Role: "button"}
		return r.a, r.tt
	},
}

func (a *App) openNow() []string {
	var names []string
	for _, step := range a.steps {
		names = append(names, step.name)
	}
	return names
}

// TestBackClosesTheTopmostThing opens each thing that can be open and goes
// back. That closes the thing and leaves the page where it was.
func TestBackClosesTheTopmostThing(t *testing.T) {
	for name, open := range backCases {
		t.Run(name, func(t *testing.T) {
			a, tt := open(t)
			frames(tt)
			was := a.openNow()
			if len(was) == 0 || was[len(was)-1] != name {
				t.Fatalf("open are %q, want %q on top", was, name)
			}
			tab, stack := a.tab, slices.Clone(a.stack)
			if !tt.Back() {
				t.Fatal("Back leaves the app")
			}
			frames(tt)
			if now := a.openNow(); !slices.Equal(now, was[:len(was)-1]) {
				t.Fatalf("after Back open are %q, before %q", now, was)
			}
			if a.tab != tab || !slices.EqualFunc(a.stack, stack, func(x, y Route) bool { return x.Kind == y.Kind && x.key() == y.key() }) {
				t.Fatalf("Back also left the page %v for %v", stack, a.stack)
			}
		})
	}
}

// TestBackKnowsAllThatOpens reads the source: what covers the screen is on the
// stack of Back, and each name on that stack has a case above.
func TestBackKnowsAllThatOpens(t *testing.T) {
	passive := []string{"toastView", "undoView"}
	names := map[string]bool{}
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
			continue
		}
		src, err := parser.ParseFile(token.NewFileSet(), f.Name(), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range src.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			covers, known := false, false
			named := func(e ast.Expr) {
				if lit, ok := e.(*ast.BasicLit); ok {
					s, _ := strconv.Unquote(lit.Value)
					names[s] = true
				}
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.CallExpr:
					if sel, ok := n.Fun.(*ast.SelectorExpr); ok {
						switch sel.Sel.Name {
						case "Overlay":
							covers = true
						case "onBack", "overBack":
							known = true
							named(n.Args[0])
						}
					}
				case *ast.CompositeLit:
					if id, ok := n.Type.(*ast.Ident); ok && id.Name == "sheetSpec" {
						for _, e := range n.Elts {
							if kv := e.(*ast.KeyValueExpr); kv.Key.(*ast.Ident).Name == "key" {
								named(kv.Value)
							}
						}
					}
				}
				return true
			})
			if covers && !known && !slices.Contains(passive, fn.Name.Name) {
				t.Errorf("%s: %s covers the screen, and Back does not close it. Call overBack.", f.Name(), fn.Name.Name)
			}
		}
	}
	for name := range names {
		if backCases[name] == nil {
			t.Errorf("TestBackClosesTheTopmostThing has no case for %q", name)
		}
	}
	for name := range maps.Keys(backCases) {
		if !names[name] {
			t.Errorf("nothing in the app opens %q", name)
		}
	}
}

// TestBackTypesNothing: Back in a pane that takes the keys sends no Escape to
// its program, which can stop an agent.
func TestBackTypesNothing(t *testing.T) {
	a, p, tt := tabletPane(t, 80, 800)
	a.focusTerm, a.typing = a.top().key(), a.top().key()
	frames(tt)
	tt.Key(0, ui.KeyEscape)
	if p.got != "\x1b" {
		t.Fatalf("the pane does not take the keys: %q", p.got)
	}
	if !tt.Back() || a.top() != nil || p.got != "\x1b" {
		t.Fatalf("Back left the page %v and sent %q", a.top(), p.got)
	}
}

// TestBackLeavesPageByPage: with nothing open, Back leaves one page at a time,
// then goes to the first tab, and only from there leaves the app.
func TestBackLeavesPageByPage(t *testing.T) {
	r := safeApp(t, 393, 852, question("q1"))
	r.a.SetTab(TabAgents)
	r.a.searching = true
	r.a.Open(Route{Kind: routeTalk, Machine: "devbox", Session: "web", Window: "w1", Title: "reader"}, false)
	r.a.Open(Route{Kind: routePane, Machine: "devbox", Session: "web", Window: "w1", Title: "reader"}, false)
	frames(r.tt)
	at := func() [3]int {
		searching := 0
		if r.a.searching {
			searching = 1
		}
		return [3]int{int(r.a.tab), len(r.a.stack), searching}
	}
	agents, inbox := int(TabAgents), int(TabInbox)
	for _, want := range [][3]int{{agents, 1, 1}, {agents, 0, 1}, {agents, 0, 0}, {inbox, 0, 0}} {
		if !r.tt.Back() {
			t.Fatalf("Back leaves the app before %v", want)
		}
		frames(r.tt)
		if got := at(); got != want {
			t.Fatalf("Back went to %v, want %v", got, want)
		}
	}
	if r.tt.Back() {
		t.Fatal("Back on the first tab does not leave the app")
	}
}
