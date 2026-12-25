package main

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"sync"
	"sync/atomic"

	"github.com/spf13/cobra"
)

//go:generate go run ./gen_cmddocs.go

//go:embed cmddocs.bin.gz
var cmdDocsArchive []byte

type cmdDocText struct {
	Long    string `json:"long,omitempty"`
	Example string `json:"example,omitempty"`
}

var (
	cmdDocsOnce    sync.Once
	cmdDocsRaw     []byte
	cmdDocsDecoded atomic.Bool
)

func loadCmdDocsRaw() []byte {
	cmdDocsOnce.Do(func() {
		cmdDocsDecoded.Store(true)
		zr, err := gzip.NewReader(bytes.NewReader(cmdDocsArchive))
		if err != nil {
			return
		}
		defer zr.Close()
		raw, err := io.ReadAll(zr)
		if err == nil {
			cmdDocsRaw = raw
		}
	})
	return cmdDocsRaw
}

func lookupCmdDoc(raw []byte, path string) (cmdDocText, bool) {
	needle := "\x1e" + path + "\x00"
	i := bytes.Index(raw, []byte(needle))
	if i < 0 {
		return cmdDocText{}, false
	}
	rest := raw[i+len(needle):]
	longB, rest, ok := bytes.Cut(rest, []byte{0})
	if !ok {
		return cmdDocText{}, false
	}
	exB, _, _ := bytes.Cut(rest, []byte{0x1e})
	return cmdDocText{Long: string(longB), Example: string(exB)}, true
}

func parseCmdDocsMap(raw []byte) map[string]cmdDocText {
	out := make(map[string]cmdDocText, 320)
	for len(raw) > 0 {
		if raw[0] == 0x1e {
			raw = raw[1:]
		}
		rec, next, _ := bytes.Cut(raw, []byte{0x1e})
		raw = next
		pathB, rest, ok := bytes.Cut(rec, []byte{0})
		if !ok {
			continue
		}
		longB, exB, ok := bytes.Cut(rest, []byte{0})
		if !ok {
			continue
		}
		out[string(pathB)] = cmdDocText{Long: string(longB), Example: string(exB)}
	}
	return out
}

func applyCmdDoc(c *cobra.Command) {
	if c == nil || (c.Long != "" && c.Example != "") {
		return
	}
	raw := loadCmdDocsRaw()
	p := c.CommandPath()
	d, ok := lookupCmdDoc(raw, p)
	if !ok {
		d, ok = lookupCmdDoc(raw, "tuios "+p)
	}
	if !ok {
		return
	}
	if c.Long == "" {
		c.Long = d.Long
	}
	if c.Example == "" {
		c.Example = d.Example
	}
}

func applyCmdDocsTree(c *cobra.Command) {
	if c == nil {
		return
	}
	docs := parseCmdDocsMap(loadCmdDocsRaw())
	var walk func(*cobra.Command)
	walk = func(cmd *cobra.Command) {
		if cmd.Long == "" || cmd.Example == "" {
			p := cmd.CommandPath()
			d, ok := docs[p]
			if !ok {
				d, ok = docs["tuios "+p]
			}
			if ok {
				if cmd.Long == "" {
					cmd.Long = d.Long
				}
				if cmd.Example == "" {
					cmd.Example = d.Example
				}
			}
		}
		for _, sub := range cmd.Commands() {
			walk(sub)
		}
	}
	walk(c)
}
