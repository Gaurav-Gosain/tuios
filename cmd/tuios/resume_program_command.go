package main

import (
	"errors"
	"os"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
)

func newResumeProgramCommand() *cobra.Command {
	return &cobra.Command{
		Use:    "resume-program FILE",
		Short:  "Start the program a restore resumes, from its one-use file",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			return runResumeProgram(args[0])
		},
	}
}

type resumeProgramFile struct {
	Argv []string `json:"argv"`
	Cwd  string   `json:"cwd,omitempty"`
	Dir  string   `json:"dir,omitempty"`
}

func runResumeProgram(path string) error {
	spec, err := readResumeProgramFile(path)
	if err != nil {
		return err
	}
	if spec.Cwd != "" {
		if err := os.Chdir(spec.Cwd); err != nil {
			return errfmt.Errorf("tuios cannot resume %s: the folder %s is gone", spec.Argv[0], spec.Cwd)
		}
	} else if spec.Dir != "" {
		_ = os.Chdir(spec.Dir)
	}
	bin := spec.Argv[0]
	if !strings.HasPrefix(bin, "/") {
		bin, err = exec.LookPath(spec.Argv[0])
		if err != nil {
			return errfmt.Errorf("tuios cannot resume %s: it is not on PATH", spec.Argv[0])
		}
	}
	return execProgram(bin, spec.Argv)
}

func readResumeProgramFile(path string) (resumeProgramFile, error) {
	var spec resumeProgramFile
	info, err := os.Lstat(path)
	if err != nil {
		return spec, errfmt.Errorf("tuios cannot resume the program: %w", err)
	}
	defer func() { _ = os.Remove(path) }()
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return spec, errors.New("tuios cannot resume the program: the resume file is not private")
	}
	if uid, ok := procinfo.FileOwner(info); ok && uid != os.Getuid() {
		return spec, errors.New("tuios cannot resume the program: another user owns the resume file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return spec, errfmt.Errorf("tuios cannot resume the program: %w", err)
	}
	if err := jsonx.Unmarshal(data, &spec); err != nil || len(spec.Argv) == 0 || spec.Argv[0] == "" {
		return spec, errors.New("tuios cannot resume the program: the resume file is not valid")
	}
	return spec, nil
}
