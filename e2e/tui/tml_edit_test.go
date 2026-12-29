package tuie2e

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

func TestTMLEditSavesTheClickedMark(t *testing.T) {
	requireReal(t, "the TML editor in a terminal")
	base := t.TempDir()
	const src = `<tml id="tuios-app" version="1"><col pad="1 3"><card title="Grades">
 <table rows='[{"Student":"Ann","Art":11,"Design":12},{"Student":"Ben","Art":21,"Design":23}]'>
 <column field="Student" w="fill"/><column field="Art" align="right"/><column field="Design" align="right"/>
 </table></card></col></tml>`
	path := writeTMLDoc(t, base, "grades.tml", src)
	term := tuitest.StartT(t, []string{tuiosBin, "tml", "edit", "--helper", "none", path}, tuitest.WithSize(110, 34), tuitest.WithTerm("xterm-256color"), tuitest.WithEnv(cliEnv(base)...), tuitest.WithDir(base))
	wait := func(text string) {
		t.Helper()
		if err := term.WaitForText(text, uiTimeout); err != nil {
			t.Fatalf("%v\n%s", err, term.Snapshot())
		}
	}
	wait("Grades")
	x, y := tmlLocate(t, term, "Grades")
	mouseClick(t, term, x, y, tuitest.MouseLeft, 0)
	wait("Edit numbers")
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatal(err)
	}
	wait("to go down")
	x, y = tmlLocate(t, term, "DESIGN")
	mouseClick(t, term, x+5, y+2, tuitest.MouseLeft, 0)
	if err := term.SendKeys("4", "7", tuitest.Enter); err != nil {
		t.Fatal(err)
	}
	got := waitForFileText(t, path, func(s string) bool { return strings.Contains(s, "47") }, "save the new mark")
	if !strings.Contains(got, `"Ann","Art":11,"Design":12`) || !strings.Contains(got, `"Ben","Art":21,"Design":47`) {
		t.Fatalf("The editor saved a different mark.\n%s\n%s", got, term.Snapshot())
	}
}
