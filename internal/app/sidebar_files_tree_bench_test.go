package app

import (
	"fmt"
	"math/rand"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func bigFileTree() *OS {
	m := &OS{}
	m.Settings.SidebarFilesStyle = config.SidebarFilesTree
	root := "/bench/root"
	names := func(dirs int) []fileEntry {
		out := make([]fileEntry, 0, fileViewMaxEntries)
		for i := range fileViewMaxEntries {
			out = append(out, fileEntry{Name: fmt.Sprintf("name-%04d", i), Dir: i < dirs})
		}
		return out
	}
	m.filesView = fileViewState{fileListing: fileListing{Dir: root, Entries: names(fileTreeMaxOpen)}, Want: root, Gen: 1}
	m.filesTree.dirs = map[string]*fileTreeDir{}
	for _, e := range m.filesView.Entries[:fileTreeMaxOpen] {
		m.filesTree.dirs[filepath.Join(root, e.Name)] = &fileTreeDir{fileListing: fileListing{Entries: names(0)}}
	}
	m.filesTree.gen = 1
	return m
}

// BenchmarkFileTreeRows is the perf budget of the files section's rows at the
// tree's limits. rebuild is a frame after the tree changed, and what every
// render cache miss and every j, k, g and G paid before the rows were kept.
// kept is every other frame and key.
func BenchmarkFileTreeRows(b *testing.B) {
	m := bigFileTree()
	if n := len(m.fileRowsBuilt()); n != 1+fileViewMaxEntries*(fileTreeMaxOpen+1) {
		b.Fatalf("built %d rows", n)
	}
	b.Run("rebuild", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			m.filesTree.gen++
			_ = m.fileRowsBuilt()
		}
	})
	b.Run("kept", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = m.fileRowsBuilt()
		}
	})
}

// TestFileTreeRowsKeptCostNothing holds the budget the benchmark measures: a
// frame or a key over a tree that has not changed builds no row and
// allocates nothing.
func TestFileTreeRowsKeptCostNothing(t *testing.T) {
	m := bigFileTree()
	_ = m.fileRowsBuilt()
	if allocs := testing.AllocsPerRun(20, func() { _ = m.fileRowsBuilt() }); allocs != 0 {
		t.Fatalf("reading the kept rows allocated %v times, want 0", allocs)
	}
}

func refFileTreeRows(m *OS, rows []fileRowSpec, dir, key string, entries []fileEntry, cont []bool, more bool) []fileRowSpec {
	depth := 0
	if key != "" {
		depth = len(cont) + 1
	}
	for i, e := range entries {
		last := i == len(entries)-1 && !more
		k := e.Name
		if key != "" {
			k = key + "/" + e.Name
		}
		var sub *fileTreeDir
		if e.Dir {
			sub = m.filesTree.dirs[filepath.Join(dir, e.Name)]
		}
		idx := -1
		if key == "" {
			idx = i
		}
		rows = append(rows, fileRowSpec{
			Kind: sidebarRowFileEntry, Index: idx, Key: k, Name: e.Name, Dir: e.Dir, Icon: e.Icon,
			Tree: true, Depth: depth, Guide: m.fileTreeGuide(cont, depth, last), Open: sub != nil,
		})
		if sub == nil {
			continue
		}
		childCont := cont
		if depth > 0 {
			childCont = append(slices.Clone(cont), !last)
		}
		note := fileTreeNote(sub)
		rows = refFileTreeRows(m, rows, filepath.Join(dir, e.Name), k, sub.Entries, childCont, note.Name != "")
		if note.Name != "" {
			note.Tree, note.Depth = true, len(childCont)+1
			note.Guide = m.fileTreeGuide(childCont, note.Depth, true)
			rows = append(rows, note)
		}
	}
	return rows
}

func TestFileTreeRowsMatchesReference(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	m := &OS{}
	m.Settings.SidebarFilesStyle = config.SidebarFilesTree
	for trial := range 200 {
		m.Settings.UseASCIIOnly = trial%2 == 1
		root := "/bench/root"
		m.filesTree.dirs = map[string]*fileTreeDir{}
		var buildEntries func(dir string, depth int) []fileEntry
		buildEntries = func(dir string, depth int) []fileEntry {
			n := rng.Intn(6)
			out := make([]fileEntry, 0, n)
			for i := range n {
				isDir := depth < 3 && rng.Intn(3) == 0
				name := fmt.Sprintf("e%d_%d", depth, i)
				out = append(out, fileEntry{
					Name: name,
					Dir:  isDir,
					Icon: fileIcon{Glyph: "g", Hex: "#abcdef"},
				})
				if isDir && rng.Intn(2) == 0 {
					full := filepath.Join(dir, name)
					d := &fileTreeDir{}
					switch rng.Intn(5) {
					case 0:
						d.Err = "denied"
					case 1:
						d.Loading = true
					case 2:
						d.Capped = true
						d.Entries = buildEntries(full, depth+1)
					case 3:
					default:
						d.Entries = buildEntries(full, depth+1)
					}
					m.filesTree.dirs[full] = d
				}
			}
			return out
		}
		entries := buildEntries(root, 0)
		m.filesView = fileViewState{
			fileListing: fileListing{Dir: root, Entries: entries},
			Want:        root,
			Gen:         uint64(trial + 1),
		}
		m.filesTree.gen = uint64(trial + 1)
		got := m.fileTreeRows(nil, root, "", entries, nil, false)
		want := refFileTreeRows(m, nil, root, "", entries, nil, false)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("trial %d: mismatch\ngot:  %+v\nwant: %+v", trial, got, want)
		}
		built := m.fileRowsBuilt()
		wantBuilt := append([]fileRowSpec{{Kind: sidebarRowFileUp, Index: -1, Key: "..", Name: "..", Dir: true, Tree: true}}, want...)
		if len(entries) == 0 {
			wantBuilt = append(wantBuilt, fileRowSpec{Note: true, Name: "empty"})
		}
		if !reflect.DeepEqual(built, wantBuilt) {
			t.Fatalf("trial %d: built mismatch\ngot:  %+v\nwant: %+v", trial, built, wantBuilt)
		}
	}
}

func TestSidebarWantCursorDoesNotRetainTreeKeySlab(t *testing.T) {
	runtime.GC()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)

	saved := make([]sidebarNavRow, 0, 16)
	pad := strings.Repeat("a", 200)
	for round := range 16 {
		m := &OS{}
		m.Settings.SidebarFilesStyle = config.SidebarFilesTree
		root := fmt.Sprintf("/bench/root-%d", round)
		children := make([]fileEntry, 2000)
		for i := range children {
			children[i] = fileEntry{Name: fmt.Sprintf("%s%04d", pad, i)}
		}
		m.filesView = fileViewState{
			fileListing: fileListing{Dir: root, Entries: []fileEntry{{Name: "dir", Dir: true}}},
			Want:        root,
			Gen:         1,
		}
		m.filesTree.dirs = map[string]*fileTreeDir{
			filepath.Join(root, "dir"): {fileListing: fileListing{Entries: children}},
		}
		m.filesTree.gen = 1
		rows := m.fileRowsBuilt()
		var child fileRowSpec
		for _, r := range rows {
			if r.Kind == sidebarRowFileEntry && r.Index < 0 {
				child = r
				break
			}
		}
		if child.Key == "" {
			t.Fatal("missing child row")
		}
		m.sidebarWantCursor(sidebarNavRow{Kind: sidebarRowFileEntry, WindowIndex: child.Index, WindowID: child.Key})
		saved = append(saved, m.sidebarCursorWant)
		m.filesView.Entries = nil
		m.filesTree.dirs = nil
		m.filesTree.gen++
		_ = m.fileRowsBuilt()
	}

	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(saved)

	if after.HeapAlloc > before.HeapAlloc && after.HeapAlloc-before.HeapAlloc > 2<<20 {
		t.Fatalf("saved cursors retained %d bytes of tree key slabs", after.HeapAlloc-before.HeapAlloc)
	}
}
