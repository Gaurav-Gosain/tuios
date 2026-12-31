package tuie2e

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

const welcomeQuestion = "How do you want to use tuios?"

const tmuxGlossary = "A window here is a tmux pane. A workspace is a tmux window."

func configText(t *testing.T, base string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(base, "XDG_CONFIG_HOME", "tuios", "config.toml"))
	if err != nil {
		t.Fatalf("read config.toml: %v", err)
	}
	return string(data)
}

func welcomeShot(t *testing.T, term *tuitest.Terminal, name string) {
	t.Helper()
	saveFrame(t, term, name)
	savePNG(t, term.Screen(), shot.XTermPalette(), artifactDir(t), name)
}

func waitConfig(t *testing.T, base, want string) {
	t.Helper()
	waitUntil(t, "config.toml has "+strconv.Quote(want), uiTimeout, func() (bool, string) {
		data, _ := os.ReadFile(configPathIn(base))
		return strings.Contains(string(data), want), string(data)
	})
}

// TestWelcomeAsksOnTheFirstStart: with no config.toml, the welcome screen asks
// the question. 1 picks Simple, which writes profile = "simple", and the
// Simple dock comes up without a restart.
//
// Negative control: set welcomeAsk to false in NewOS. The question never
// shows.
func TestWelcomeAsksOnTheFirstStart(t *testing.T) {
	base := t.TempDir()
	useShippedLooks(base)
	term := startIn(t, base, startOpts{})
	waitBoot(t, term)
	if err := term.WaitForText(welcomeQuestion, uiTimeout); err != nil {
		t.Fatalf("the first start did not ask: %v\n%s", err, term.Snapshot())
	}
	if !screenHas(term.Screen(), "Simple", "Keyboard", "tmux keys") {
		t.Fatalf("the question is missing a choice\n%s", term.Snapshot())
	}
	if !strings.Contains(term.Screen().Text(), tmuxGlossary) {
		t.Fatalf("the first start has no glossary line\n%s", term.Snapshot())
	}
	welcomeShot(t, term, "welcome-question")
	if err := term.SendKeys("1"); err != nil {
		t.Fatalf("send 1: %v", err)
	}
	waitConfig(t, base, "profile = \"simple\"")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		_, rows := s.Size()
		return strings.Contains(s.Line(rows-1), "Settings") && strings.Contains(s.Line(rows-1), "Menu")
	}, uiTimeout); err != nil {
		t.Fatalf("the Simple dock never came up: %v\n%s", err, term.Snapshot())
	}
	welcomeShot(t, term, "welcome-simple")
}

// TestWelcomeEscKeepsTheKeyboard: esc closes the question, writes nothing,
// and the welcome screen shows today's hints.
func TestWelcomeEscKeepsTheKeyboard(t *testing.T) {
	base := t.TempDir()
	useShippedLooks(base)
	term := startIn(t, base, startOpts{})
	waitBoot(t, term)
	if err := term.WaitForText(welcomeQuestion, uiTimeout); err != nil {
		t.Fatalf("the first start did not ask: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys("\x1b"); err != nil {
		t.Fatalf("send esc: %v", err)
	}
	if err := term.WaitForText(welcomeHint, uiTimeout); err != nil {
		t.Fatalf("esc did not bring back the hints: %v\n%s", err, term.Snapshot())
	}
	if strings.Contains(term.Screen().Text(), welcomeQuestion) {
		t.Fatalf("the question is still up after esc\n%s", term.Snapshot())
	}
	if strings.Contains(configText(t, base), "profile") {
		t.Fatalf("esc wrote a profile:\n%s", configText(t, base))
	}
}

// TestWelcomeClickPicksTmuxKeys: a click on the tmux keys choice writes the
// tmux preset with window mode off.
func TestWelcomeClickPicksTmuxKeys(t *testing.T) {
	base := t.TempDir()
	useShippedLooks(base)
	term := startIn(t, base, startOpts{})
	waitBoot(t, term)
	if err := term.WaitForText(welcomeQuestion, uiTimeout); err != nil {
		t.Fatalf("the first start did not ask: %v\n%s", err, term.Snapshot())
	}
	s := term.Screen()
	_, rows := s.Size()
	for r := range rows {
		if i := strings.Index(s.Line(r), "tmux keys"); i >= 0 {
			leftClick(t, term, len([]rune(s.Line(r)[:i]))+2, r)
			break
		}
	}
	waitConfig(t, base, "preset = \"tmux\"")
	if !strings.Contains(configText(t, base), "window_mode = false") {
		t.Fatalf("tmux keys did not turn window mode off:\n%s", configText(t, base))
	}
}

// TestWelcomeDoesNotAskAnExistingInstall: a config.toml that is already there
// means the person chose before. The welcome screen shows its hints.
func TestWelcomeDoesNotAskAnExistingInstall(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, "[appearance]\n")
	term := startIn(t, base, startOpts{})
	waitBoot(t, term)
	if err := term.WaitForText(welcomeHint, uiTimeout); err != nil {
		t.Fatalf("no hints on the welcome screen: %v\n%s", err, term.Snapshot())
	}
	if strings.Contains(term.Screen().Text(), welcomeQuestion) {
		t.Fatalf("an existing install was asked\n%s", term.Snapshot())
	}
}

func TestWelcomeTmuxFirstInput(t *testing.T) {
	term, _ := start(t, startOpts{shippedLooks: true, daemonDefault: true})
	if err := term.WaitForText(welcomeQuestion, bootTimeout); err != nil {
		t.Fatal(err)
	}
	if err := term.SendKeys("3"); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitForText("Open the first pane", uiTimeout); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(term.Snapshot(), "then i to type") {
		t.Fatal("the tmux preset asks for i")
	}
	if err := term.SendKeys("nprintf 'first%s\\n' key\r"); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitForText("firstkey", shellTimeout); err != nil {
		t.Fatalf("%v\n%s", err, term.Snapshot())
	}
}
