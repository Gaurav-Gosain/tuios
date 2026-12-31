package tmlapp

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"testing"

	"tuios.dev/ui/cli"
)

func TestExportKeepsTheAppPath(t *testing.T) {
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	src := []byte(`<tml version="1" keep="n"><state>{"n":1}</state><text>{state.n}</text></tml>`)
	for _, allow := range []bool{false, true} {
		var got string
		want := "--no-commands"
		if allow {
			want = "--allow-commands"
		}
		code := runEmbedded(src, allow, func(value json.RawMessage) { got = string(value) }, func(file string, doc []byte, args []string, sio cli.IO) int {
			if file != path || !bytes.Equal(doc, src) || len(args) != 1 || args[0] != want {
				t.Fatalf("Wrong app path or input. Got %q, %q and %v.", file, doc, args)
			}
			if _, err := io.WriteString(sio.Out, "2\n"); err != nil {
				t.Fatal(err)
			}
			return cli.OK
		})
		if code != cli.OK || got != "2" {
			t.Fatalf("The app returned %q and status %d.", got, code)
		}
	}
}
