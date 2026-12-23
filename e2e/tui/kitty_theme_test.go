package tuie2e

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi/kitty"
)

func TestThemedKittyPlaceholders(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, "[appearance]\ntheme = \"dracula\"\n")
	host := newKittyHost()
	term := startIn(t, base, startOpts{cols: 120, rows: 40, env: []string{"TUIOS_SIXEL_GRAPHICS=0", "TUIOS_KITTY_PLACEHOLDERS=1"}, out: host})
	host.answerProbe(t, term)
	waitBoot(t, term)
	newWindow(t, term)
	enterTerminalMode(t, term)
	runInShell(t, term, "echo RE\"\"ADY", "READY", shellTimeout)
	var b strings.Builder
	for _, id := range []int{5, 41} {
		fmt.Fprintf(&b, `\033_Ga=t,f=24,s=1,v=1,i=%d,q=2;/4AA\033\\`, id)
		fmt.Fprintf(&b, `\033_Ga=p,U=1,i=%d,c=8,r=4,q=2\033\\`, id)
		for r := range 4 {
			fmt.Fprintf(&b, `\033[38;5;%dm%c%c%c%s\033[39m\r\n`, id, kitty.Placeholder, kitty.Diacritic(r), kitty.Diacritic(0), strings.Repeat(string(kitty.Placeholder), 7))
		}
	}
	runToExit(t, term, "printf '"+octalEscapes(b.String())+"'")
	time.Sleep(time.Second)
	saveArtifact(t, term, artifactDir(t), "placeholders")
	checkPlaceholdersNameDeclaredImages(t, host, 64)
}
