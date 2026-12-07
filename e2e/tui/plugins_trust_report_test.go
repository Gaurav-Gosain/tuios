package tuie2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

// The report that tuios plugins install shows before it asks: the
// repository, the full commit, whether the plugin works with this tuios,
// its kind, the network and its licence.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "The trust report of a
// plugin install").

const mitText = `MIT License

Copyright (c) 2026 Someone

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction.
`

const reportManifest = `api = 1
id = "e2e.report"
name = "Report probe"
version = "1.2.0"
min_tuios = "0.1.0"
platforms = ["linux", "macos"]

[permissions]
grants = ["ui"]
network = false

[[cell]]
id = "status"

[[process]]
id = "hello"
run = "action"
title = "Hello"
command = ["sh", "-c", "echo hello"]
`

const reportThemes = `api = 1
id = "e2e.report-themes"
name = "Report themes"
version = "0.1.0"

[[theme]]
file = "dusk.json"
`

const reportOtherOS = `api = 1
id = "e2e.report-other"
name = "Report other"
version = "0.1.0"
platforms = ["windows"]

[[process]]
id = "hello"
run = "action"
title = "Hello"
command = ["sh", "-c", "echo hello"]
`

func reportRepo(t *testing.T) (url, commit string) {
	t.Helper()
	work := testutil.GitRepo(t)
	if err := os.MkdirAll(filepath.Join(work, "plug"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"LICENSE": mitText, "plug/tuios-plugin.toml": reportManifest} {
		if err := os.WriteFile(filepath.Join(work, filepath.FromSlash(name)), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	testutil.Git(t, work, "add", "-A")
	testutil.Git(t, work, "commit", "-q", "-m", "report probe")
	commit = testutil.Git(t, work, "rev-parse", "HEAD")
	bare := filepath.Join(t.TempDir(), "report.git")
	testutil.Git(t, work, "clone", "-q", "--bare", work, bare)
	return "file://" + bare, commit
}

func reportFolder(t *testing.T, manifest string, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files["tuios-plugin.toml"] = manifest
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func wantLines(t *testing.T, what, out string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("ASSERTION: the report of %s lacks %q:\n%s", what, w, out)
		}
	}
}

// TestPluginsInstallTrustReport installs from git without a terminal and
// without --yes first: the report prints, the question has no terminal to
// ask in, and nothing is installed. With --yes the same report prints and
// the install goes through. A plugin of files only with no licence file,
// a plugin with an SPDX line that runs programs and says nothing about the
// network, and a plugin for another platform each get their own words.
func TestPluginsInstallTrustReport(t *testing.T) {
	url, commit := reportRepo(t)
	base := t.TempDir()
	writeConfig(t, base, "")
	killDaemon(t, base)
	art := artifactDir(t)
	lockPath := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios", "plugins.lock")

	report := []string{
		"Install e2e.report 1.2.0 (tuios plugin)",
		"@ default branch, folder plug",
		"  commit  " + commit + "\n",
		"  works   ",
		"It needs tuios 0.1.0 or later",
		"It runs on linux and macos.",
		"  kind    Process plugin. It runs programs on this machine, outside every pane. It shows 1 cell in the dock.",
		"  network Not used. The manifest says so. tuios does not stop a program that uses the network.",
		"  licence MIT, in ../LICENSE.",
	}

	out, err := tuiosCLIStdin(t, base, "", "plugins", "install", url, "--subdir", "plug", "--no-enable")
	_ = os.WriteFile(filepath.Join(art, "install-no-terminal.txt"), []byte(out), 0o644)
	if err == nil || !strings.Contains(out, "Run the command again with --yes") {
		t.Fatalf("ASSERTION: the install without --yes and without a terminal did not stop at the question: %v\n%s", err, out)
	}
	wantLines(t, "the install without --yes", out, report...)
	if b, _ := os.ReadFile(lockPath); strings.Contains(string(b), "e2e.report") {
		t.Fatalf("ASSERTION: the install that was not approved wrote plugins.lock:\n%s", b)
	}

	out, err = tuiosCLI(t, base, "plugins", "install", url, "--subdir", "plug", "--no-enable", "--yes")
	_ = os.WriteFile(filepath.Join(art, "install-yes.txt"), []byte(out), 0o644)
	if err != nil {
		t.Fatalf("install with --yes: %v\n%s", err, out)
	}
	wantLines(t, "the install with --yes", out, append(report, "Installed e2e.report at "+commit[:12])...)
	if b, _ := os.ReadFile(lockPath); !strings.Contains(string(b), commit) {
		t.Fatalf("ASSERTION: plugins.lock does not pin %s:\n%s", commit, b)
	}

	out, err = tuiosCLI(t, base, "plugins", "info", "e2e.report")
	_ = os.WriteFile(filepath.Join(art, "info.txt"), []byte(out), 0o644)
	if err != nil {
		t.Fatalf("plugins info: %v\n%s", err, out)
	}
	wantLines(t, "plugins info", out, "  licence   MIT, in ../LICENSE.", "  network   Not used. The manifest says so.")

	themes := reportFolder(t, reportThemes, map[string]string{"dusk.json": "{}"})
	out, _ = tuiosCLI(t, base, "plugins", "install", themes, "--no-enable", "--yes")
	_ = os.WriteFile(filepath.Join(art, "install-themes.txt"), []byte(out), 0o644)
	wantLines(t, "a plugin of files only", out,
		"  works   Yes. It uses plugin API 1. It does not give the oldest tuios that it works with.",
		"  kind    Files only. It runs no program.",
		"  network Not used. It runs no program.",
		"  licence No licence file.")
	if strings.Contains(out, "  commit  ") {
		t.Errorf("ASSERTION: a folder install shows a commit:\n%s", out)
	}

	apache := reportFolder(t, strings.Replace(reportOtherOS, `platforms = ["windows"]`, "", 1),
		map[string]string{"COPYING": "SPDX-License-Identifier: Apache-2.0\n"})
	out, _ = tuiosCLIStdin(t, base, "", "plugins", "install", apache, "--no-enable")
	_ = os.WriteFile(filepath.Join(art, "install-undeclared.txt"), []byte(out), 0o644)
	wantLines(t, "a plugin that does not declare the network", out,
		"  network Not declared. Its programs can use the network.",
		"  licence Apache-2.0, in COPYING.")

	other := reportFolder(t, reportOtherOS, map[string]string{"LICENSE": "All rights reserved.\n"})
	out, _ = tuiosCLIStdin(t, base, "", "plugins", "install", other, "--no-enable")
	_ = os.WriteFile(filepath.Join(art, "install-other-platform.txt"), []byte(out), 0o644)
	wantLines(t, "a plugin for another platform", out,
		"  works   No. It runs on windows only, and this machine is ",
		"  licence A licence that tuios does not know, in LICENSE. Read it.")
}
