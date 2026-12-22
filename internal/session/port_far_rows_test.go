package session

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

type portRowsFed struct {
	paneFederation
	rows string
}

func (f portRowsFed) Call(context.Context, string, string, any) (json.RawMessage, error) {
	return json.RawMessage(`{"ports":[` + f.rows + `]}`), nil
}

// TestFarPanePortsTakesALimitedList: another machine says which ports a pane
// has open. The daemon takes a limited number of them.
func TestFarPanePortsTakesALimitedList(t *testing.T) {
	var rows []string
	for p := range 5000 {
		rows = append(rows, fmt.Sprintf(`{"port":%d,"addr":"0.0.0.0","comm":"x"}`, p+1))
	}
	hits, err := farPanePorts(t.Context(), &remotePane{fed: portRowsFed{rows: strings.Join(rows, ",")}})
	if err != nil || len(hits) != portWatchMaxFar {
		t.Fatalf("farPanePorts gave %d ports, %v, want %d", len(hits), err, portWatchMaxFar)
	}
}
