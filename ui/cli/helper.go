package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"tuios.dev/ui/cli/editor"
)

const (
	helperMax  = 4 << 20
	helperArgs = 100 << 10
)

type helperProgram struct {
	cmd, name string
	args      []string
	inArgs    bool
}

// The programs get the page and nothing else: no tools, no settings of the
// person, no commands and an empty folder.
var helperPrograms = []helperProgram{
	{cmd: "claude", name: "Claude", args: []string{"-p", "--tools", "", "--strict-mcp-config", "--setting-sources", "", "--disable-slash-commands", "--no-session-persistence", "--effort", "low"}},
	{cmd: "codex", name: "Codex", args: []string{"exec", "--skip-git-repo-check", "--ephemeral", "--ignore-user-config", "--sandbox", "read-only", "--color", "never",
		"-c", "features.shell_tool=false", "-c", "features.unified_exec=false", "-c", "features.apps=false", "-c", "features.plugins=false", "-c", "features.multi_agent=false", "-c", "web_search=disabled", "-"}},
	{cmd: "agy", name: "Antigravity", inArgs: true, args: []string{"--sandbox", "--disable-slash-commands", "--settings", `{"permissions":{"allow":[],"deny":["read_file(*)","command(*)","write_file(*)"]}}`}},
}

func helperNames() []string {
	names := make([]string, len(helperPrograms))
	for i, h := range helperPrograms {
		names[i] = h.cmd
	}
	return append(names, "none")
}

func findHelper(want string) (*editor.Helper, error) {
	if want == "none" {
		return nil, nil
	}
	for _, h := range helperPrograms {
		if want != "" && want != h.cmd {
			continue
		}
		at, err := exec.LookPath(h.cmd)
		if err == nil {
			return &editor.Helper{Name: h.name, Ask: func(ctx context.Context, text string) (string, error) { return h.ask(ctx, at, text) }}, nil
		}
		if want != "" {
			return nil, errors.New(want + " is not on this computer")
		}
	}
	return nil, nil
}

func (h helperProgram) ask(ctx context.Context, at, text string) (string, error) {
	dir, err := os.MkdirTemp("", "tuios-ask-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	args := slices.Clone(h.args)
	if h.inArgs {
		if len(text) > helperArgs {
			return "", errors.New("This page is too big for " + h.name + ".")
		}
		args = append(args, "-p="+text)
	}
	c := exec.CommandContext(ctx, at, args...)
	c.Dir, c.Env, c.WaitDelay = dir, helperEnv(os.Environ()), 2*time.Second
	if !h.inArgs {
		c.Stdin = strings.NewReader(text)
	}
	out := &capped{max: helperMax}
	c.Stdout = out
	err = c.Run()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return "", errors.New(h.name + " took too long. Ask for a smaller change.")
	case err != nil || out.b.Len() == 0:
		return "", errors.New(h.name + " did not answer. Start " + h.cmd + " in a terminal to see why.")
	case out.over:
		return "", errors.New(h.name + " gave too much text. Ask for a smaller change.")
	}
	return out.b.String(), nil
}

func helperEnv(env []string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(s string) bool {
		name, _, _ := strings.Cut(s, "=")
		return strings.HasPrefix(name, "TUIOS") || slices.Contains([]string{"CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT", "CLAUDE_CODE_SESSION_ID", "CLAUDE_CODE_CHILD_SESSION", "CLAUDE_CODE_SSE_PORT"}, name)
	})
}

type capped struct {
	b    bytes.Buffer
	max  int
	over bool
}

func (c *capped) Write(p []byte) (int, error) {
	n := min(len(p), c.max-c.b.Len())
	c.over = c.over || n < len(p)
	c.b.Write(p[:n])
	return len(p), nil
}
