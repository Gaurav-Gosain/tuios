package transcriptview

import (
	"strings"
	"testing"
)

func TestAShortFailedResultKeepsItsFirstLines(t *testing.T) {
	short := "Target staging is read only\nerror: cannot write the file\n"
	if e := resultEntry("t1", short, true); !strings.Contains(e.raw.text, "Target staging is read only") || e.raw.textCut {
		t.Fatalf("a short result lost text: %q, cut %t", e.raw.text, e.raw.textCut)
	}
	long := strings.Repeat("compiling\n", 10*ResultLines) + "error: cannot write the file\n"
	if e := resultEntry("t1", long, true); !strings.HasPrefix(e.raw.text, "error: cannot write") || !e.raw.textCut {
		t.Fatalf("a long result starts with %q, cut %t", e.raw.text[:min(40, len(e.raw.text))], e.raw.textCut)
	}
	wide := strings.Repeat("x", TextMax) + "\nerror: cannot write the file\n"
	if e := resultEntry("t1", wide, true); !strings.HasPrefix(e.raw.text, "error: cannot write") {
		t.Fatalf("a result over the text limit lost its error line, it starts with %q", e.raw.text[:min(40, len(e.raw.text))])
	}
}
