package session

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

func TestFileListOrdersDirectoriesFirstAndNumbersNaturally(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"z10", "z2"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"a10", "a2"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	params, err := jsonx.Marshal(map[string]string{"dir": dir})
	if err != nil {
		t.Fatal(err)
	}
	result, verr := new(Daemon).verbFileList(nil, params)
	if verr != nil {
		t.Fatal(verr)
	}
	var names []string
	for _, entry := range result.(map[string]any)["entries"].([]FileInfo) {
		names = append(names, entry.Name)
	}
	if want := []string{"z2", "z10", "a2", "a10"}; !slices.Equal(names, want) {
		t.Errorf("file order = %q, want %q", names, want)
	}
}

// TestHashOfSmallFilesReusesItsBuffer: a check of many small files needs far
// less memory than one read buffer for each file, and checks that run
// together do not mix their bytes.
func TestHashOfSmallFilesReusesItsBuffer(t *testing.T) {
	const files = 64
	dir := t.TempDir()
	want := make([]string, files)
	path := func(i int) string { return filepath.Join(dir, strconv.Itoa(i)) }
	for i := range files {
		data := bytes.Repeat([]byte{byte(i)}, 100*i)
		sum := sha256.Sum256(data)
		want[i] = hex.EncodeToString(sum[:])
		if err := os.WriteFile(path(i), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for i := range files {
		if sum, n, err := hashRange(t.Context(), path(i), 0, -1); err != nil || sum != want[i] || n != int64(100*i) {
			t.Fatalf("file %d: %s, %d bytes, %v", i, sum, n, err)
		}
	}
	runtime.ReadMemStats(&after)
	if n := after.TotalAlloc - before.TotalAlloc; n > files<<20/2 {
		t.Fatalf("%d small files took %d bytes of memory", files, n)
	}
	var wg sync.WaitGroup
	for i := range files {
		wg.Go(func() {
			if sum, _, err := hashRange(t.Context(), path(i), 0, -1); err != nil || sum != want[i] {
				t.Errorf("file %d beside others: %s, %v", i, sum, err)
			}
		})
	}
	wg.Wait()
}
