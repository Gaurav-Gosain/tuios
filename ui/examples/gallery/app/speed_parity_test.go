package app

import (
	"crypto/sha256"
	"encoding/binary"
	enhex "encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
)

type frameDigest struct {
	Cells string `json:"cells"`
	View  string `json:"view"`
}

func hashBuffer(f *ui.Frame) string {
	h := sha256.New()
	var tmp [32]byte
	binary.LittleEndian.PutUint32(tmp[0:4], uint32(f.Buf.W))
	binary.LittleEndian.PutUint32(tmp[4:8], uint32(f.Buf.H))
	h.Write(tmp[:8])
	for y := range f.Buf.H {
		for _, c := range f.Buf.Row(y) {
			st := f.Buf.Tab.StyleOf(c.Style)
			binary.LittleEndian.PutUint32(tmp[0:4], c.Rune)
			tmp[4] = c.Width
			tmp[5] = c.Flags
			binary.LittleEndian.PutUint32(tmp[6:10], uint32(st.Fg))
			binary.LittleEndian.PutUint32(tmp[10:14], uint32(st.Bg))
			tmp[14] = uint8(st.Attrs)
			tmp[15] = uint8(st.Underline)
			h.Write(tmp[:16])
			if c.Flags&cell.FlagCluster != 0 {
				cl := f.Buf.Tab.ClusterOf(c.Rune)
				binary.LittleEndian.PutUint32(tmp[0:4], uint32(len(cl)))
				h.Write(tmp[:4])
				h.Write([]byte(cl))
			}
			if st.Link != 0 {
				lk := f.Buf.Tab.LinkOf(st.Link)
				h.Write([]byte(lk.URI))
				h.Write([]byte{0})
				h.Write([]byte(lk.ID))
				h.Write([]byte{0})
			}
		}
	}
	cx, cy, cok := f.CursorAt()
	cs := f.CursorStyleAt()
	if cok {
		tmp[0] = 1
	} else {
		tmp[0] = 0
	}
	binary.LittleEndian.PutUint32(tmp[1:5], uint32(cx))
	binary.LittleEndian.PutUint32(tmp[5:9], uint32(cy))
	tmp[9] = uint8(cs.Shape)
	tmp[10] = uint8(cs.Blink)
	h.Write(tmp[:11])
	return enhex.EncodeToString(h.Sum(nil))
}

func hashString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return enhex.EncodeToString(sum[:])
}

func captureGalleryFrames() map[string]frameDigest {
	sizes := [][2]int{{80, 24}, {200, 50}}
	out := make(map[string]frameDigest, len(pages)*len(sizes)*20)
	base := ShotTime.Add(time.Second)
	for _, sz := range sizes {
		w, h := sz[0], sz[1]
		for pi, p := range pages {
			m := New(w, h)
			m.Show(pi, 0, 0)
			for step := range 20 {
				now := base.Add(time.Duration(step) * 50 * time.Millisecond)
				m.frameDur = 0
				_ = m.host.Draw(now, m.Draw)
				v := m.host.View()
				key := fmt.Sprintf("%s/%dx%d/%02d", p.Name, w, h, step)
				out[key] = frameDigest{
					Cells: hashBuffer(m.host.Frame),
					View:  hashString(v.Content),
				}
			}
		}
	}
	return out
}

// TestGalleryFrameParity20Steps checks every gallery tab at 80x24 and 200x50
// across 20 animation steps against the saved baseline, cell for cell.
func TestGalleryFrameParity20Steps(t *testing.T) {
	path := filepath.Join("testdata", "frames_20steps.json")
	got := captureGalleryFrames()
	if os.Getenv("UI_SPEED_PARITY_UPDATE") != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		data, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %d frame digests to %s", len(got), path)
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v (run with UI_SPEED_PARITY_UPDATE=1 to create)", path, err)
	}
	var want map[string]frameDigest
	if err := json.Unmarshal(data, &want); err != nil {
		t.Fatal(err)
	}
	mismatches := 0
	for k, wv := range want {
		gv, ok := got[k]
		if !ok {
			t.Errorf("missing frame %s", k)
			mismatches++
			continue
		}
		if gv.Cells != wv.Cells {
			t.Errorf("cells mismatch for %s: got %s want %s", k, gv.Cells, wv.Cells)
			mismatches++
		}
		if gv.View != wv.View {
			t.Errorf("view bytes mismatch for %s: got %s want %s", k, gv.View, wv.View)
			mismatches++
		}
		if mismatches >= 20 {
			t.Fatalf("stopping after %d mismatches", mismatches)
		}
	}
}
