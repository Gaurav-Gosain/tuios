package commands

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"strings"
	"sync"
)

//go:generate go run gen_table.go

//go:embed table.bin.gz
var tableGZ []byte

var (
	sharedOnce sync.Once
	shared     []Command
)

// All returns the commands both clients have, in palette order. The caller
// must not change it. The rows come from table.json.
func All() []Command {
	sharedOnce.Do(func() {
		var raw []byte
		gz, err := gzip.NewReader(bytes.NewReader(tableGZ))
		if err == nil {
			raw, err = io.ReadAll(gz)
		}
		if err != nil {
			panic("commands: read the table: " + err.Error())
		}
		lines := strings.Split(string(raw), "\n")
		shared = make([]Command, len(lines))
		for i, line := range lines {
			f := strings.Split(line, "\t")
			shared[i] = Command{ID: f[0], Action: f[1], Name: f[2], Also: f[3], Hint: f[4], Group: f[5], Menu: f[6], Label: f[7], When: When(f[8][0] - '0')}
		}
	})
	return shared
}
