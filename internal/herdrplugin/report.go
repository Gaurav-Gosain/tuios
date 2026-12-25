package herdrplugin

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// ReportLine is one line of the trust report: a short label and its text.
type ReportLine struct {
	Label string `json:"label"`
	Text  string `json:"text"`
}

// Report says what a person needs before they trust a plugin: whether it
// works with this tuios, what kind of plugin it is, whether it uses the
// network and its licence. release marks a plugin of the tuios release,
// which has the licence of tuios.
func Report(p *Plugin, release bool) []ReportLine {
	return []ReportLine{
		{"works", worksText(p)},
		{"kind", kindText(p)},
		{"network", networkText(p)},
		{"licence", licenceText(p.PluginRoot, release)},
	}
}

// ReportText is the report as lines of text, each label padded to one width.
func ReportText(lines []ReportLine) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = fmt.Sprintf("%-7s %s", l.Label, l.Text)
	}
	return out
}

// RunsPrograms reports whether tuios runs a program of p after the install:
// a process, a previewer, a link handler or the sketch program. The build
// commands are not in it.
func RunsPrograms(p *Plugin) bool {
	return len(p.Startup)+len(p.Actions)+len(p.Panes)+len(p.Events)+len(p.Previewers)+len(p.LinkHandlers) > 0 ||
		p.PluginID == SketchID
}

func worksText(p *Plugin) string {
	var b strings.Builder
	if err := p.Supported(nil, "it"); err != nil {
		return fmt.Sprintf("No. It runs on %s only, and this machine is %s. tuios does not run it here.",
			strings.Join(p.Platforms, " and "), CurrentPlatform())
	}
	switch {
	case p.Format != FormatTuios:
		fmt.Fprintf(&b, "Yes. It is a herdr plugin for Herdr %s or later. tuios follows Herdr %s.", p.MinHerdrVersion, HostVersion)
	case p.MinTuios == "":
		b.WriteString("Yes. It uses plugin API 1. It does not give the oldest tuios that it works with.")
	default:
		if _, ok := parseVersion(RunningVersion); !ok {
			fmt.Fprintf(&b, "Not known. It needs tuios %s or later, and this tuios is a development build.", p.MinTuios)
		} else {
			fmt.Fprintf(&b, "Yes. It needs tuios %s or later. This is tuios %s.", p.MinTuios, strings.TrimPrefix(RunningVersion, "v"))
		}
	}
	if len(p.Platforms) > 0 {
		fmt.Fprintf(&b, " It runs on %s.", strings.Join(p.Platforms, " and "))
	}
	return b.String()
}

func kindText(p *Plugin) string {
	text := "Files only. It runs no program."
	if RunsPrograms(p) {
		text = "Process plugin. It runs programs on this machine, outside every pane."
	}
	if n := len(p.Cells); n > 0 {
		text += fmt.Sprintf(" It shows %d %s in the dock.", n, plural(n, "cell", "cells"))
	}
	return text
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func networkText(p *Plugin) string {
	switch {
	case !RunsPrograms(p):
		return "Not used. It runs no program."
	case p.Network == nil:
		return "Not declared. Its programs can use the network."
	case *p.Network:
		return "Used. The manifest says so."
	}
	return "Not used. The manifest says so. tuios does not stop a program that uses the network."
}

func licenceText(root string, release bool) string {
	if release {
		return "MIT, the licence of tuios."
	}
	found := FindLicences(root)
	if len(found) == 0 {
		return "No licence file. Without a licence, you can have no right to use, change or share it."
	}
	parts := make([]string, len(found))
	for i, l := range found {
		if l.Kind == "" {
			parts[i] = "A licence that tuios does not know, in " + l.File + ". Read it."
		} else {
			parts[i] = l.Kind + ", in " + l.File + "."
		}
	}
	return strings.Join(parts, " ")
}

// Licence is a licence file of a plugin and the licence that tuios found
// in it. Kind is an SPDX id, or empty when tuios does not know the text.
type Licence struct {
	File string `json:"file"`
	Kind string `json:"kind,omitempty"`
}

const maxLicenceRead = 64 << 10

// FindLicences finds the licence files of the plugin in root. It looks in
// root first. When root has none, it looks in each folder above root up to
// the top of its git repository, so a plugin in a folder of a repository
// gets the licence of the repository. File is the path from root, with /.
func FindLicences(root string) []Licence {
	dirs := []string{root}
	for d, i := root, 0; i < 8 && !exists(filepath.Join(d, ".git")); i++ {
		up := filepath.Dir(d)
		if up == d {
			dirs = dirs[:1]
			break
		}
		d = up
		dirs = append(dirs, d)
		if i == 7 && !exists(filepath.Join(d, ".git")) {
			dirs = dirs[:1]
		}
	}
	for _, dir := range dirs {
		if found := licencesIn(root, dir); len(found) > 0 {
			return found
		}
	}
	return nil
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func licencesIn(root, dir string) []Licence {
	names, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []Licence
	for _, n := range names {
		up := strings.ToUpper(n.Name())
		if !n.Type().IsRegular() || !slices.ContainsFunc([]string{"LICENSE", "LICENCE", "COPYING", "UNLICENSE"}, func(s string) bool { return strings.HasPrefix(up, s) }) {
			continue
		}
		rel, err := filepath.Rel(root, filepath.Join(dir, n.Name()))
		if err != nil {
			continue
		}
		out = append(out, Licence{File: ShownArgv(filepath.ToSlash(rel)), Kind: licenceKind(filepath.Join(dir, n.Name()))})
		if len(out) == 4 {
			break
		}
	}
	return out
}

var spdxLine = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`SPDX-License-Identifier:\s*([A-Za-z0-9.+\- ()]{1,64})`)
})

func licenceKind(path string) string {
	f, err := os.Open(path) //nolint:gosec // a licence file of the plugin, only read
	if err != nil {
		return ""
	}
	defer f.Close()
	data, _ := io.ReadAll(io.LimitReader(f, maxLicenceRead))
	if m := spdxLine().FindSubmatch(data); m != nil {
		return strings.TrimSpace(string(m[1]))
	}
	text := strings.Join(strings.Fields(strings.ToUpper(string(data))), " ")
	has := func(parts ...string) bool {
		for _, p := range parts {
			if !strings.Contains(text, p) {
				return false
			}
		}
		return true
	}
	gnuVersion := func(id string) string {
		if has("VERSION 3") {
			return id + "-3.0"
		}
		if id == "LGPL" {
			return "LGPL-2.1"
		}
		return id + "-2.0"
	}
	switch {
	case has("GNU AFFERO GENERAL PUBLIC LICENSE"):
		return "AGPL-3.0"
	case has("GNU LESSER GENERAL PUBLIC LICENSE"):
		return gnuVersion("LGPL")
	case has("GNU GENERAL PUBLIC LICENSE"):
		return gnuVersion("GPL")
	case has("MOZILLA PUBLIC LICENSE", "VERSION 2.0"):
		return "MPL-2.0"
	case has("APACHE LICENSE", "VERSION 2.0"):
		return "Apache-2.0"
	case has("PERMISSION IS HEREBY GRANTED, FREE OF CHARGE"):
		return "MIT"
	case has("THIS IS FREE AND UNENCUMBERED SOFTWARE"):
		return "Unlicense"
	case has("PERMISSION TO USE, COPY, MODIFY, AND/OR DISTRIBUTE"), has("PERMISSION TO USE, COPY, MODIFY, AND DISTRIBUTE"):
		return "ISC"
	case has("REDISTRIBUTION AND USE IN SOURCE AND BINARY FORMS", "NEITHER THE NAME"):
		return "BSD-3-Clause"
	case has("REDISTRIBUTION AND USE IN SOURCE AND BINARY FORMS"):
		return "BSD-2-Clause"
	case has("CC0 1.0"):
		return "CC0-1.0"
	}
	return ""
}
