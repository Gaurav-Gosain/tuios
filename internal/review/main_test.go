package review

import (
	"os"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

// TestMain isolates the whole test binary from the developer's own XDG
// directories. See testutil.RunIsolated for why this cannot be a per-test
// helper.
var testMainCleanup []func()

func TestMain(m *testing.M) {
	code := testutil.RunIsolated(m)
	for _, fn := range testMainCleanup {
		fn()
	}
	os.Exit(code)
}
