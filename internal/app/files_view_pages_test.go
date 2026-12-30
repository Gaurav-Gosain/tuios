package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/charmbracelet/x/ansi"
)

func filesPageModel(w, h int) *OS {
	cfg := config.DefaultConfig()
	m := &OS{Settings: config.Global, UserConfig: cfg, KeybindRegistry: config.NewKeybindRegistry(cfg), Width: w, Height: h}
	m.explorer = explorerState{open: true, sshChecked: true, divX: -1}
	m.filesCur().host = "build"
	return m
}

func filesPageReply(t *testing.T, cmd tea.Cmd) filesListMsg {
	t.Helper()
	if cmd == nil {
		t.Fatal("Files stopped before the next page")
	}
	msg := cmd()
	if cmds, ok := msg.(tea.BatchMsg); ok {
		msg = cmds[0]()
	}
	page, ok := msg.(filesListMsg)
	if !ok {
		t.Fatalf("Got %T instead of a listing", msg)
	}
	return page
}

func TestFilesPagesPreserveTheLiveView(t *testing.T) {
	m := filesPageModel(110, 24)
	calls := 0
	m.transfers.call = func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
		calls++
		off, _ := p["offset"].(int)
		if verb != "file-list" || p["host"] != "build" || p["hidden"] != true || p["limit"] != fileListPage {
			t.Fatalf("%s %+v", verb, p)
		}
		switch off {
		case 0:
			return json.RawMessage(`{"dir":"/work","total":4,"next":2,"entries":[{"name":".hidden","kind":"file"},{"name":"take-1","kind":"file","size":5}]}`), nil
		case 2:
			return json.RawMessage(`{"dir":"/work","total":4,"entries":[{"name":"take-2","kind":"file","size":1},{"name":"take-3","kind":"file","size":20}]}`), nil
		}
		t.Fatalf("Unexpected offset %d", off)
		return nil, nil
	}
	first := filesPageReply(t, m.filesRead("/work", ""))
	next := m.HandleFilesList(first)
	s := m.filesCur()
	if calls != 1 || len(s.rows) != 1 || !s.Capped {
		t.Fatal("The first page must be usable on its own")
	}
	m.FilesSort(false)
	m.FilesStartPrompt(false)
	m.FilesPromptType("TAKE")
	m.FilesMark()
	if cmd := m.HandleFilesList(filesPageReply(t, next)); cmd != nil {
		t.Error("Another read after the last page")
	}
	en, info, ok := m.filesCursorEntry()
	if !ok || s.loading || s.Capped || len(s.rows) != 3 || s.cursor != 1 || en.Name != "take-1" || info.Size != 5 || !s.marked("take-1") || s.filter != "TAKE" {
		t.Fatalf("After page two: %+v", s)
	}
	m.FilesPromptCancel()
	m.FilesToggleHidden()
	if len(s.rows) != 4 || calls != 2 {
		t.Errorf("Got %d rows from %d calls", len(s.rows), calls)
	}
}

func TestFilesPagesStopAfterNavigationOrAnError(t *testing.T) {
	for _, mode := range []string{"navigate", "error", "repeat", "change"} {
		t.Run(mode, func(t *testing.T) {
			m := filesPageModel(110, 24)
			m.transfers.call = func(_ string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
				if off, _ := p["offset"].(int); off == 1 {
					switch mode {
					case "error":
						return nil, errors.New("offline")
					case "change":
						return json.RawMessage(`{"dir":"/work","total":3,"next":2,"entries":[{"name":"one"}]}`), nil
					case "navigate":
						return json.RawMessage(`{"dir":"/work","total":2,"entries":[{"name":"two"}]}`), nil
					}
				}
				return json.RawMessage(`{"dir":"/work","total":2,"next":1,"entries":[{"name":"one"}]}`), nil
			}
			next := m.HandleFilesList(filesPageReply(t, m.filesRead("/work", "")))
			if mode == "navigate" {
				m.filesRead("/other", "")
			}
			if cmd := m.HandleFilesList(filesPageReply(t, next)); cmd != nil {
				t.Fatal("Unexpected follow-up read")
			}
			s := m.filesCur()
			if !s.Capped || len(s.Entries) != 1 || s.Entries[0].Name != "one" || len(s.infos) != 1 {
				t.Fatalf("Lost or duplicated the first page: %+v", s)
			}
			if mode == "navigate" {
				if !s.loading || s.want != "/other" {
					t.Fatal("Late page replaced the navigation")
				}
			} else if s.loading || s.Err == "" {
				t.Fatal("Missing explanation for an incomplete folder")
			}
		})
	}
}

func TestFilesPagesKeepAnEarlyFilterAndPick(t *testing.T) {
	m := filesPageModel(120, 30)
	s := m.filesCur()
	m.transfers.call = func(_ string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
		if off, _ := p["offset"].(int); off == 1 {
			return json.RawMessage(`{"dir":"/work","total":2,"entries":[{"name":"late"}]}`), nil
		}
		return json.RawMessage(`{"dir":"/work","total":2,"next":1,"entries":[{"name":"early"}]}`), nil
	}
	first := filesPageReply(t, m.filesRead("/work", ""))
	m.FilesStartPrompt(false)
	m.FilesPromptType("late")
	m.FilesPromptSubmit()
	next := m.HandleFilesList(first)
	if s.filter != "late" || len(s.rows) != 0 {
		t.Fatal("The first reply erased the filter")
	}
	last := filesPageReply(t, next)
	m.HandleFilesList(last)
	if en, _, ok := filesSideEntry(s); !ok || en.Name != "late" {
		t.Fatal("The filter missed the second page")
	}
	m.FilesEscape()
	m.filesRead("/work", "late")
	first.gen, last.gen = s.gen, s.gen
	m.HandleFilesList(first)
	m.HandleFilesList(last)
	if en, _, ok := filesSideEntry(s); !ok || en.Name != "late" {
		t.Fatal("The second page ignored the requested name")
	}
}

func TestFilesLocalListingHasItsOwnLimit(t *testing.T) {
	previous := readDirFunc
	t.Cleanup(func() { readDirFunc = previous })
	readDirFunc = func(_ string, limit int) ([]os.DirEntry, bool, error) {
		if limit <= fileViewMaxEntries || limit > 50000 {
			t.Errorf("The Files view asks for %d names", limit)
		}
		return nil, false, nil
	}
	readLocalDetails("/studio")
}

func TestFilesPagesKeepInputDuringNavigation(t *testing.T) {
	m := filesPageModel(120, 24)
	s := m.filesCur()
	s.Dir = "/start"
	m.filesRead("/work", "")
	m.FilesStartPrompt(false)
	m.FilesPromptType("tide")
	m.FilesPromptSubmit()
	m.HandleFilesList(filesListMsg{id: s.id, gen: s.gen, l: fileListing{Dir: "/work", Entries: []fileEntry{{Name: "crew"}, {Name: "tide"}}}})
	if s.filter != "tide" || len(s.rows) != 1 || s.rows[0] != 1 {
		t.Fatal("Navigation erased a filter typed during the read")
	}
	m.filesRead("/other", "")
	m.HandleFilesList(filesListMsg{id: s.id, gen: s.gen, l: fileListing{Dir: "/other", Entries: []fileEntry{{Name: "crew"}}}})
	if s.filter != "" || len(s.rows) != 1 {
		t.Fatal("Navigation kept a filter from the previous folder")
	}
}

func TestFilesPagesKeepTheClickedRow(t *testing.T) {
	m := filesPageModel(120, 24)
	s := m.filesCur()
	m.transfers.call = func(_ string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
		if off, _ := p["offset"].(int); off == 2 {
			return json.RawMessage(`{"dir":"/work","total":3,"entries":[{"name":"late"}]}`), nil
		}
		return json.RawMessage(`{"dir":"/work","total":3,"next":2,"entries":[{"name":"crew"},{"name":"early"}]}`), nil
	}
	first := filesPageReply(t, m.filesRead("/work", "late"))
	next := m.HandleFilesList(first)
	m.renderFilesView()
	m.putFilesHits(1)
	m.FilesClick(s.box.x+4, s.rowsTop+1)
	m.HandleFilesList(filesPageReply(t, next))
	if en, _, ok := filesSideEntry(s); !ok || en.Name != "early" {
		t.Errorf("After a click the cursor moved to %q", en.Name)
	}
}

func TestFilesPageFooterKeepsHiddenMarkAndFilter(t *testing.T) {
	for _, w := range []int{100, 102, 104, 136} {
		for _, count := range []int{5000, 15000} {
			t.Run(fmt.Sprintf("%d/%d", w, count), func(t *testing.T) {
				m := filesPageModel(w, 18)
				s := m.filesCur()
				s.Dir = "/takes"
				entries := []fileEntry{{Name: "brief.txt"}, {Name: "dawn.wav"}}
				for i := len(entries); i < count; i++ {
					entries = append(entries, fileEntry{Name: fmt.Sprintf("take-%05d.txt", i)})
				}
				first := filesListMsg{id: s.id, gen: s.gen, total: 50000, next: 5000, l: fileListing{Dir: s.Dir, Entries: entries[:5000:5000], Capped: true}}
				if m.HandleFilesList(first) == nil {
					t.Fatal("Missing continuation")
				}
				m.FilesMark()
				m.FilesStartPrompt(false)
				m.FilesPromptType("wav")
				m.FilesPromptSubmit()
				m.FilesToggleLook()
				for off := 5000; off < count; off += 5000 {
					msg := filesListMsg{id: s.id, gen: s.gen, total: 50000, offset: off, next: off + 5000, l: fileListing{Dir: s.Dir, Entries: entries[off : off+5000], Capped: true}}
					if m.HandleFilesList(msg) == nil {
						t.Fatal("Missing continuation")
					}
					m.QuickLookSync()
				}
				for _, marked := range []bool{true, false} {
					view, _, _, _ := m.renderFilesView()
					rows := strings.Split(ansi.Strip(view), "\n")
					footer := strings.TrimSpace(ansi.Cut(rows[len(rows)-2], 0, s.box.w))
					t.Logf("Marked %v, %q", marked, footer)
					n := fmt.Sprint(count)
					if !strings.Contains(footer, "filter wav") || strings.Contains(footer, "Esc clears marks") != marked || !(strings.Contains(footer, "Reading "+n+" of 50000") || strings.Contains(footer, n+"/50000") || strings.HasSuffix(footer, n+"+")) {
						t.Errorf("The page count, mark hint or filter is missing")
					}
					if !s.loading || !s.Capped || s.marked("brief.txt") != marked || s.filter != "wav" || len(s.rows) != 1 || m.quickLook.target.name != "dawn.wav" {
						t.Fatal("The selection or preview changed during paging")
					}
					m.FilesEscape()
					m.QuickLookSync()
				}
			})
		}
	}
}

func TestFilesRetryDropsOldPageCount(t *testing.T) {
	m := filesPageModel(104, 18)
	s := m.filesCur()
	first := filesListMsg{id: s.id, gen: s.gen, next: 1, total: 7, l: fileListing{Dir: "/takes", Entries: []fileEntry{{Name: "log.txt"}}, Capped: true}}
	if m.HandleFilesList(first) == nil {
		t.Fatal("Missing continuation")
	}
	m.HandleFilesList(filesListMsg{id: s.id, gen: s.gen, offset: 1, l: fileListing{Dir: s.Dir, Err: "Read failed. Try again."}})
	m.filesRead(s.Dir, "")
	view, _, _, _ := m.renderFilesView()
	lines := strings.Split(ansi.Strip(view), "\n")
	footer := lines[len(lines)-2]
	t.Logf("Pending retry, %q", footer)
	if strings.Contains(view, "First 1 names") || strings.Contains(view, "Reading 1 of 7") || !strings.Contains(view, "First 1") || !s.loading || len(s.rows) != 1 {
		t.Fatal("The new read displays a page count from the previous read")
	}
}
