package cli

import (
	"strings"
	"testing"
)

func TestRejectUnknownChartKind(t *testing.T) {
	var out, errs strings.Builder
	code := Main("kit", []string{"chart", "--kind", "bars"}, IO{In: strings.NewReader("1\n2\n"), Out: &out, Err: &errs})
	if code != Usage || out.Len() != 0 || !strings.Contains(errs.String(), "bar") {
		t.Fatalf("status %d, output %q, error %q", code, out.String(), errs.String())
	}
}
