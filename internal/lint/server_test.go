package lint

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const serverTags = "nolipgloss,nochroma"

var tuiModules = []string{
	"charm.land/bubbletea/v2",
	"charm.land/bubbles/v2",
	"charm.land/lipgloss/v2",
	modulePath + "/internal/app",
	modulePath + "/internal/input",
	modulePath + "/internal/composer",
	modulePath + "/internal/overlay",
	modulePath + "/internal/sessionrender",
	modulePath + "/internal/tmldraw",
	"tuios.dev/loom",
	"github.com/alecthomas/chroma/v2",
	modulePath + "/internal/diffview/lexers",
	"github.com/Gaurav-Gosain/tuiffects",
}

// TestServerLeavesTheTUIOut is the daemon split lint: the daemon side does not
// import the TUI side. It lists every package cmd/tuios-server builds and
// fails on a TUI one, with the import chain that pulls it in. The daemon owns
// sessions, PTYs and emulators and draws nothing, so it needs none of
// tuiModules. It lists the build with serverTags, which is how the server
// ships: without nolipgloss, chromekit gives NoColor lipgloss's type, and
// without nochroma, diffview links the syntax lexers.
func TestServerLeavesTheTUIOut(t *testing.T) {
	root := repoRoot(t)
	cmd := exec.Command("go", "list", "-buildvcs=false", "-tags", serverTags, "-deps", "-f", "{{.ImportPath}} {{join .Imports \" \"}}", "./cmd/tuios-server")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	imports := map[string][]string{}
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		imports[fields[0]] = fields[1:]
	}
	var found []string
	for pkg := range imports {
		for _, mod := range tuiModules {
			if pkg == mod || strings.HasPrefix(pkg, mod+"/") {
				found = append(found, mod)
			}
		}
	}
	slices.Sort(found)
	found = slices.Compact(found)
	for _, mod := range found {
		t.Errorf("cmd/tuios-server builds the TUI package %s:\n  %s", mod,
			strings.Join(importChain(imports, modulePath+"/cmd/tuios-server", mod), "\n  -> "))
	}
}

func TestNoColorHoldsWithoutLipgloss(t *testing.T) {
	cmd := exec.Command("go", "test", "-tags", "nolipgloss", "-count=1", "-run", "^TestNoColorIsTheDefault$", "./internal/chromekit")
	cmd.Dir = repoRoot(t)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("chromekit under -tags nolipgloss: %v\n%s", err, out)
	}
}

func importChain(imports map[string][]string, root, target string) []string {
	prev := map[string]string{root: ""}
	queue := []string{root}
	for len(queue) > 0 {
		pkg := queue[0]
		queue = queue[1:]
		if pkg == target {
			var chain []string
			for p := pkg; p != ""; p = prev[p] {
				chain = append(chain, strings.TrimPrefix(p, modulePath+"/"))
			}
			slices.Reverse(chain)
			return chain
		}
		for _, next := range imports[pkg] {
			if _, seen := prev[next]; !seen {
				prev[next] = pkg
				queue = append(queue, next)
			}
		}
	}
	return []string{target}
}
