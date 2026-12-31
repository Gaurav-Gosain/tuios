package cli

import (
	"io"
	"strings"
	"testing"
)

type failedAnswer struct{}

func (failedAnswer) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestAnswerWriteFailure(t *testing.T) {
	var errs strings.Builder
	sio := IO{Out: failedAnswer{}, Err: &errs}
	if code := sio.answer("text"); code == OK || errs.Len() == 0 {
		t.Fatalf("text: status %d, error %q", code, errs.String())
	}
	errs.Reset()
	if code := sio.answerRow([]string{"a", "b"}); code == OK || errs.Len() == 0 {
		t.Fatalf("CSV: status %d, error %q", code, errs.String())
	}
	var data strings.Builder
	sio.Out = &data
	if code := sio.answerRow([]string{"a", "b,c"}); code != OK || data.String() != "a,\"b,c\"\n" {
		t.Fatalf("CSV: status %d, data %q", code, data.String())
	}
}
