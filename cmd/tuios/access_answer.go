package main

import (
	"image/color"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/spf13/cobra"
	"tuios.dev/cellstr"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

const (
	accessReadFirst = 700 * time.Millisecond
	accessAskFor    = 2 * time.Minute
	accessAskWidth  = 66
)

func newAccessAnswerCommand() *cobra.Command {
	var here string
	cmd := &cobra.Command{
		Use:   "answer <id>",
		Short: "Show the question that another machine asks you",
		Long: `Show the question that another machine asks you. tuios on the other machine runs
this command over ssh when you answer an agent there for the first time. You do
not type it.

The id is from the answer that you pressed. It works one time, for two minutes.
Yes gives that machine the right to answer agents here, and nothing else.

It needs a terminal, and it is refused in every pane.`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error { return runAccessAnswer(args[0], here) },
	}
	cmd.Flags().StringVar(&here, "here", "", "The name of this machine, to show in the question")
	return cmd
}

type accessQuestion struct {
	Request  string `json:"request_id"`
	Question string `json:"question"`
	Machine  string `json:"machine"`
	Listed   string `json:"listed"`
	Pinned   bool   `json:"pinned"`
}

func runAccessAnswer(id, here string) error {
	if inPane() {
		return errfmt.Errorf("a pane cannot answer this question. Nothing was changed. Press the answer again in a tuios that does not run in a pane")
	}
	if !isTerminal(os.Stdin) || !isTerminal(os.Stdout) {
		return errfmt.Errorf("this question needs a terminal. Nothing was changed")
	}
	client, err := dialVerb()
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	raw, err := client.Call("access-question", map[string]any{"id": id})
	if err != nil {
		return explainVerbError("access-question", err)
	}
	var q accessQuestion
	if err := jsonx.Unmarshal(raw, &q); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	if raw, err = client.Call("attach-presence", nil); err != nil {
		return explainVerbError("attach-presence", err)
	}
	var me struct {
		Nonce string `json:"human_nonce"`
	}
	if err := jsonx.Unmarshal(raw, &me); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	if here = plainLine(here); here == "" || len(here) > 64 {
		here, _ = os.Hostname()
	}
	res, err := tea.NewProgram(&accessAskModel{q: q, here: here, pal: theme.UI(), width: 80, height: 24}, append(app.ProgramOptions(), tea.WithOutput(os.Stdout))...).Run()
	if err != nil {
		return err
	}
	answer := res.(*accessAskModel).answer
	if answer == "" {
		return nil
	}
	if _, err := client.Call("answer-ask", map[string]any{
		"request_id": q.Request, "answer": answer, "question": q.Question, "human_nonce": me.Nonce, "upgrade_dialog": true,
	}); err != nil {
		return explainVerbError("answer-ask", err)
	}
	return nil
}

type accessAskModel struct {
	q             accessQuestion
	here, answer  string
	pal           chromekit.Palette
	width, height int
	ready         bool
}

type (
	accessReadyMsg struct{}
	accessOverMsg  struct{}
)

func (m *accessAskModel) Init() tea.Cmd {
	return tea.Batch(
		tea.Tick(accessReadFirst, func(time.Time) tea.Msg { return accessReadyMsg{} }),
		tea.Tick(accessAskFor, func(time.Time) tea.Msg { return accessOverMsg{} }),
	)
}

func (m *accessAskModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.ColorProfileMsg:
		theme.SetColorProfile(msg.Profile)
		m.pal = theme.UI()
	case accessReadyMsg:
		m.ready = true
	case accessOverMsg:
		return m, tea.Quit
	case tea.KeyPressMsg:
		switch key := msg.String(); {
		case key == "esc", key == "ctrl+c":
			return m, tea.Quit
		case !m.ready:
		case key == "y":
			m.answer = "Yes"
			return m, tea.Quit
		case key == "n":
			m.answer = "No"
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m *accessAskModel) words() (question string, body []string, warning string) {
	who := plainLine(m.q.Machine)
	body = []string{"You and the agents on " + who + " can then approve commands on " + m.here + "."}
	if m.q.Listed != "" {
		listed := plainLine(m.q.Listed)
		body = append(body, "", "It says that it is your machine "+listed+". Check that you pressed the answer on "+listed+".")
	}
	if !m.q.Pinned {
		warning = "Say Yes only if you just pressed an answer on " + who + "."
	}
	return "Let " + who + " answer agents on " + m.here + "?", body, warning
}

func (m *accessAskModel) View() tea.View {
	pal, bg := m.pal, m.pal.Canvas
	width := overlay.DialogFitWidth(accessAskWidth, m.width)
	inner := max(width-4, 1)
	var lines []string
	gap := func() { lines = append(lines, "") }
	text := func(s string, ink color.Color, bold bool) {
		for _, l := range cellstr.Wrap(s, inner, cellstr.WrapOptions{}) {
			lines = append(lines, overlay.PlainText(bg, "  ")+overlay.BoldText(bg, ink, bold, l))
		}
	}
	question, body, warning := m.words()
	text("This question is from "+m.here+".", pal.FgMute, false)
	gap()
	text(question, pal.Fg, true)
	gap()
	for _, l := range body {
		if l == "" {
			gap()
			continue
		}
		text(l, pal.FgDim, false)
	}
	if warning != "" {
		gap()
		text(warning, pal.Warn, false)
	}
	gap()
	button := func(key, label string, main bool) string {
		keyBg, keyInk, labelBg, labelInk := pal.Card, pal.AccentBright, pal.RowSel, pal.Fg
		if main {
			keyBg, keyInk, labelBg, labelInk = pal.Accent, pal.PillFg, pal.Accent, pal.PillFg
		}
		return overlay.BoldText(keyBg, chromekit.Readable(keyInk, keyBg), true, " "+key+" ") +
			overlay.Text(labelBg, chromekit.Readable(labelInk, labelBg), " "+label+" ")
	}
	space := overlay.PlainText(bg, "  ")
	lines = append(lines, space+button("y", "Yes", true)+space+button("n", "No", false)+space+button("esc", "Answer later", false))
	box, _ := overlay.Dialog{Width: width, Body: strings.Join(lines, "\n"), Room: m.height, Framed: true}.Render(pal)
	v := tea.NewView(lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box))
	v.AltScreen = true
	return v
}
