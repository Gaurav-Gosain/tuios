package phone

import (
	"errors"
	"testing"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestAnswerBeforeRequest(t *testing.T) {
	err := dc.BeforeRequest(errors.New("failed to read response: trp: connection closed by local"))
	if got := answerWords("studio", err); got != "The app did not send your answer. Check the connection and try again." {
		t.Errorf("The answer page shows %q.", got)
	}
}
