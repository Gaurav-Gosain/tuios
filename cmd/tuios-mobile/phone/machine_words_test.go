package phone

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestMachineWords(t *testing.T) {
	for _, tc := range []struct{ code, detail, want string }{
		{"invalid_params", "verb file-stat has no parameter hold", "Update tuios"},
		{"unknown_verb", "verb file-stat is unknown", "Update tuios"},
		{"invalid_params", "bad request_id", ""},
		{"other", "cannot decode RPC read_file", ""},
		{"", "transport: EOF", ""},
		{"", "unknown verb file-stat", "Update tuios"},
		{"", "cannot read file (unknown_verb)", "Update tuios"},
	} {
		var err error = errors.New(tc.detail)
		if tc.code != "" {
			err = fmt.Errorf("machine: %w", &dc.VerbCallError{Code: tc.code, Message: tc.detail})
		}
		var transfer files.Copy
		transfer.Code, transfer.Error = tc.code, tc.detail
		for where, msg := range map[string]string{"file": files.Explain("desk", err).Text, "copy": files.Why(transfer).Text, "answer": AnswerWords("desk", err), "changes": Refused("desk", "list", err)} {
			if len(msg) < 18 || !strings.Contains(msg, tc.want) || strings.Contains(strings.ToLower(msg), strings.ToLower(tc.detail)) || strings.Contains(msg, "file-stat") {
				t.Errorf("%s (%s): %q", where, tc.code, msg)
			}
		}
	}
}
