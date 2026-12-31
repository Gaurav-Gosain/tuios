package federation

import (
	"io"
	"os"
	"strings"
	"testing"
)

func TestClosedPipeLoss(t *testing.T) {
	for _, err := range []error{&os.PathError{Op: "read", Path: "|0", Err: os.ErrClosed}, io.ErrClosedPipe} {
		reason, detail := lossCause(&pipeEnd{}, err)
		if !strings.Contains(reason, "closed") || !strings.Contains(detail, err.Error()) {
			t.Fatal(reason, detail)
		}
	}
}
