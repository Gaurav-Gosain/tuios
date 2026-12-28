package phone

import (
	"runtime"
	"testing"
)

func TestTerminalSymbolMetricsMemory(t *testing.T) {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if parseSymbols() == nil {
		t.Fatal("The terminal cannot read the symbol font.")
	}
	runtime.ReadMemStats(&after)
	t.Logf("Reading symbol metrics allocated %d bytes.", after.TotalAlloc-before.TotalAlloc)
	if n := after.TotalAlloc - before.TotalAlloc; n > 1<<20 {
		t.Fatalf("Reading symbol metrics allocated %d bytes. Check for a second copy of the font.", n)
	}
}
