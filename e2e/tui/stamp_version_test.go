package tuie2e

import (
	"bytes"
	"debug/elf"
	"fmt"
	"os"
	"strings"
)

var versionSlot = "tuios-e2e-version-slot-" + strings.Repeat("0123456789", 2)

func stampVersion(src, dst, v string) error {
	if v == "" || len(v) > len(versionSlot) {
		return fmt.Errorf("the version %q does not fit in %d bytes", v, len(versionSlot))
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	f, err := elf.NewFile(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("read %s: %w", src, err)
	}
	if f.Class != elf.ELFCLASS64 {
		return fmt.Errorf("%s is %s, want a 64-bit binary", src, f.Class)
	}
	text, header, found := 0, 0, 0
	for at := bytes.Index(data, []byte(versionSlot)); at >= 0; {
		for _, p := range f.Progs {
			if p.Type != elf.PT_LOAD || uint64(at) < p.Off || uint64(at) >= p.Off+p.Filesz {
				continue
			}
			want := make([]byte, 16)
			f.ByteOrder.PutUint64(want, p.Vaddr+uint64(at)-p.Off)
			f.ByteOrder.PutUint64(want[8:], uint64(len(versionSlot)))
			if n := bytes.Count(data, want); n > 0 {
				text, header, found = at, bytes.Index(data, want), found+n
			}
		}
		next := bytes.Index(data[at+1:], []byte(versionSlot))
		if next < 0 {
			break
		}
		at += 1 + next
	}
	if found != 1 {
		return fmt.Errorf("%s holds the version in %d places, want 1", src, found)
	}
	copy(data[text:], v)
	f.ByteOrder.PutUint64(data[header+8:], uint64(len(v)))
	return os.WriteFile(dst, data, 0o755) //nolint:gosec // a binary the test runs
}
