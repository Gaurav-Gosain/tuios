package herdrplugin

import (
	"bytes"
	"context"
	"io"
	"os/exec"
	"slices"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/loginenv"
	"github.com/Gaurav-Gosain/tuios/internal/procprio"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

// SpawnLimit is how long all spawn hooks of one new pane may take
// together. After it the pane starts unchanged.
const SpawnLimit = 200 * time.Millisecond

const spawnOutputCap = 64 * 1024

// SpawnPlan is what a spawn hook reads as JSON on its stdin: the shell pane
// tuios is about to start.
type SpawnPlan struct {
	Program string   `json:"program"`
	Args    []string `json:"args"`
	Cwd     string   `json:"cwd"`
	Session string   `json:"session"`
	PaneID  string   `json:"pane_id"`
}

// SpawnChange is what a spawn hook prints as JSON on its stdout. A field
// it leaves out stays as it was. Empty output changes nothing.
type SpawnChange struct {
	Program *string           `json:"program,omitempty"`
	Args    *[]string         `json:"args,omitempty"`
	Cwd     *string           `json:"cwd,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	Unset   []string          `json:"unset,omitempty"`
}

// Apply lays a hook's change over c: a later hook wins.
func (c *SpawnChange) Apply(next SpawnChange) {
	if next.Program != nil {
		c.Program = next.Program
	}
	if next.Args != nil {
		c.Args = next.Args
	}
	if next.Cwd != nil {
		c.Cwd = next.Cwd
	}
	for k, v := range next.Env {
		if c.Env == nil {
			c.Env = map[string]string{}
		}
		c.Env[k] = v
		c.Unset = sortx.DeleteFunc(c.Unset, func(u string) bool { return u == k })
	}
	for _, k := range next.Unset {
		delete(c.Env, k)
		if !slices.Contains(c.Unset, k) {
			c.Unset = append(c.Unset, k)
		}
	}
}

// RunSpawn runs one spawn hook of p with plan on its stdin, in a session of
// its own, and reads its change. extra is added to the hook's environment.
// The process group is killed when ctx ends and when the hook exits.
func RunSpawn(ctx context.Context, p *Plugin, argv, extra []string, plan SpawnPlan) (SpawnChange, error) {
	program, perr := ResolveProgram(argv[0], p.PluginRoot)
	if perr != nil {
		return SpawnChange{}, perr
	}
	in, err := jsonx.Marshal(plan)
	if err != nil {
		return SpawnChange{}, err
	}
	//tuios:allow-exec an approved plugin's own spawn hook, with a hard time limit
	cmd := exec.CommandContext(ctx, program, argv[1:]...) //nolint:gosec // an approved plugin's manifest names the command
	cmd.Dir = p.PluginRoot
	cmd.Env = append(cleanEnv(loginenv.Environ()), extra...)
	cmd.Stdin = bytes.NewReader(in)
	var out bytes.Buffer
	cmd.Stdout = &limitWriter{w: &out, n: spawnOutputCap}
	cmd.WaitDelay = 50 * time.Millisecond
	ownGroup(cmd)
	if err := procprio.Start(cmd); err != nil {
		return SpawnChange{}, err
	}
	err = cmd.Wait()
	killGroup(cmd)
	if ctx.Err() != nil {
		return SpawnChange{}, ctx.Err()
	}
	if err != nil {
		return SpawnChange{}, err
	}
	var change SpawnChange
	if b := bytes.TrimSpace(out.Bytes()); len(b) > 0 {
		if err := jsonx.Unmarshal(b, &change); err != nil {
			return SpawnChange{}, err
		}
	}
	return change, nil
}

type limitWriter struct {
	w io.Writer
	n int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if l.n > 0 {
		k := min(len(p), l.n)
		_, _ = l.w.Write(p[:k])
		l.n -= k
	}
	return len(p), nil
}
