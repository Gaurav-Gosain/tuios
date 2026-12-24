package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/hostsync"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/release"
)

type runnerSource struct {
	dir string
	ref string
}

func thisSource() runnerSource {
	var s runnerSource
	if _, file, _, ok := runtime.Caller(0); ok && filepath.IsAbs(file) {
		s.dir, _ = hostsync.FindTuiosCheckout(filepath.Dir(file))
	}
	if commit != "none" {
		s.ref = strings.TrimSuffix(commit, "-dirty")
		return s
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return s
	}
	for _, set := range info.Settings {
		if set.Key == "vcs.revision" {
			s.ref = set.Value
			return s
		}
	}
	if v := info.Main.Version; strings.HasPrefix(v, "v") {
		s.ref = v
	}
	return s
}

func (s runnerSource) build(ctx context.Context, goos, arch string) ([]byte, error) {
	tmp, err := os.MkdirTemp("", "tuios-runner-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	dir, env := s.dir, append(os.Environ(), "CGO_ENABLED=0", "GOOS="+goos, "GOARCH="+arch)
	if dir == "" {
		get := exec.CommandContext(ctx, "go", "mod", "download", "-json", "github.com/"+release.Repo+"@"+s.ref)
		get.Dir, get.Env = tmp, append(os.Environ(), "GOWORK=off")
		out, err := get.Output()
		if err != nil {
			return nil, errfmt.Errorf("get the source of tuios: %w", err)
		}
		var mod struct{ Dir string }
		if err := jsonx.Unmarshal(out, &mod); err != nil {
			return nil, err
		}
		dir = mod.Dir
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		env = append(env, "GOWORK=off")
	}
	at := filepath.Join(tmp, "tml-runner")
	cmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-ldflags", "-s -w", "-o", at, "./cmd/tml-runner")
	cmd.Dir, cmd.Env = dir, env
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, errfmt.Errorf("build tml-runner: %w: %s", err, hostsync.LastLine(string(out)))
	}
	return os.ReadFile(at)
}

func (s runnerSource) cache() string {
	root, err := os.UserCacheDir()
	if err != nil || s.dir != "" {
		return ""
	}
	return filepath.Join(root, "tuios", "tml-runner", "dev-"+s.ref)
}

func keepOnly(cache string) {
	old, _ := filepath.Glob(filepath.Join(filepath.Dir(cache), "dev-*"))
	for _, dir := range old {
		if dir != cache {
			_ = os.RemoveAll(dir)
		}
	}
}
