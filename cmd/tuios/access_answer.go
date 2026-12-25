package main

import (
	"os"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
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
Yes lets that machine answer questions, approve commands and read what agents
wrote here, until you take it back.

It needs a terminal, and it is refused in every pane.`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error { return runAccessAnswer(args[0], here) },
	}
	cmd.Flags().StringVar(&here, "here", "", "The name of this machine, to show in the question")
	return cmd
}

type accessQuestion struct {
	Request  string                `json:"request_id"`
	Question string                `json:"question"`
	Here     string                `json:"here"`
	Item     session.AttentionItem `json:"item"`
	Nonce    string                `json:"human_nonce"`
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
	var q accessQuestion
	for _, verb := range []string{"access-question", "attach-presence"} {
		var params map[string]any
		if verb == "access-question" {
			params = map[string]any{"id": id, "here": here}
		}
		raw, err := client.Call(verb, params)
		if err != nil {
			return explainVerbError(verb, err)
		}
		if err := jsonx.Unmarshal(raw, &q); err != nil {
			return errfmt.Errorf("failed to parse response: %w", err)
		}
	}
	userConfig, settings := loadAndApplyConfig()
	ask := app.NewAccessQuestion(userConfig, settings, q.Item, q.Here)
	if _, err := tea.NewProgram(ask, app.ProgramOptions()...).Run(); err != nil || ask.Answer == "" {
		return err
	}
	if _, err := client.Call("answer-ask", map[string]any{
		"request_id": q.Request, "answer": ask.Answer, "question": q.Question, "human_nonce": q.Nonce, "upgrade_dialog": true,
	}); err != nil {
		return explainVerbError("answer-ask", err)
	}
	return nil
}
