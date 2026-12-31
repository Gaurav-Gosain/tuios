package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	kcell "tuios.dev/cell"
)

type privacyState struct {
	on    bool
	panes map[string]privacyRule
}

type privacyRule struct {
	Marked  bool   `json:"marked,omitempty"`
	Pattern string `json:"pattern,omitempty"`
	match   *regexp.Regexp
}

const privateLabel = "Private pane"
const privacyDefaults = `(?i)\b(?:password|secret|token|api[_-]?key)\s*[:=]\s*\S+|\b[\w.+-]+@[\w.-]+\.[a-z]{2,}\b|\b(?:\d{1,3}\.){3}\d{1,3}\b`

var defaultMasks = regexp.MustCompile(privacyDefaults)

func (m *OS) privacyKey(id string) string { return m.AttachedHost + "\x00" + id }

func (m *OS) panePrivate(id string) bool {
	return m.panePrivateOn("", id)
}

func (m *OS) panePrivateOn(host, id string) bool {
	if host == "" {
		host = m.AttachedHost
	}
	if host == federation.LocalHostName {
		host = ""
	}
	return m.privacy.on && m.privacy.panes[host+"\x00"+id].Marked
}

func (p *privacyState) load() error {
	if p.panes != nil {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(sidebarStateDir(), "privacy.json"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	rules := make(map[string]privacyRule)
	if err == nil {
		if err = jsonx.Unmarshal(data, &rules); err != nil || rules == nil {
			return errors.New("invalid privacy settings")
		}
		for key, r := range rules {
			if r.Pattern != "" {
				r.match, err = regexp.Compile(r.Pattern)
				if err != nil {
					return err
				}
				rules[key] = r
			}
		}
	}
	p.panes = rules
	return nil
}

func (p *privacyState) save() error {
	dir := sidebarStateDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".privacy-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(p.panes)
	if closeErr := f.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(dir, "privacy.json"))
}

// PrivacyCommand changes this client's display. Only pane rules survive a restart.
func (m *OS) PrivacyCommand(args ...string) {
	if m.notThePersonsKey() {
		return
	}
	warn := func(s string) { m.ShowNotification(s, "error", m.Settings.NotificationDuration) }
	p := &m.privacy
	if err := p.load(); err != nil {
		warn("Cannot read privacy.json. Check the file before you share.")
		return
	}
	if len(args) == 0 {
		args = []string{"toggle"}
	}
	if len(args) == 1 && (args[0] == "on" || args[0] == "off" || args[0] == "toggle") {
		p.on = args[0] == "on" || args[0] == "toggle" && !p.on
	} else {
		w := m.GetFocusedWindow()
		if w == nil {
			warn("Select a pane first.")
			return
		}
		key := m.privacyKey(w.ID)
		r := p.panes[key]
		msg := "Pane marked as private."
		switch {
		case len(args) == 1 && (args[0] == "mark" || args[0] == "unmark" || args[0] == "pane"):
			r.Marked = args[0] == "mark" || args[0] == "pane" && !r.Marked
			if !r.Marked {
				msg = "Removed the private mark."
			}
		case len(args) == 2 && args[0] == "match" && args[1] != "":
			re, err := regexp.Compile(args[1])
			if err != nil {
				warn("Invalid pattern. Check the regular expression.")
				return
			}
			r.match, r.Pattern = re, args[1]
			msg = "Saved the pattern for this pane."
		case len(args) == 1 && args[0] == "clear":
			r.match, r.Pattern = nil, ""
			msg = "Removed the pattern for this pane."
		default:
			warn("Use privacy on, off, toggle, mark, unmark, match 'pattern' or clear.")
			return
		}
		if !r.Marked && r.Pattern == "" {
			delete(p.panes, key)
		} else {
			p.panes[key] = r
		}
		if err := p.save(); err != nil {
			warn("Cannot save privacy settings. Check the state directory.")
		} else {
			m.ShowNotification(msg, "info", m.Settings.NotificationDuration)
		}
	}
	for _, w := range m.Windows {
		if w != nil {
			w.InvalidateCache()
			w.MarkContentDirty()
		}
	}
	m.sidebarCache.invalidate()
	m.cachedViewContent = ""
	m.renderSkipped = false
	m.kept.valid = false
	m.directHold.saved, m.directHold.drawn = nil, false
	m.frameRowsAll = true
}

func (m *OS) maskedBody(w *terminal.Window, content string) string {
	width, height := w.ContentWidth(), w.ContentHeight()
	if width <= 0 || height <= 0 {
		return ""
	}
	c := newFrameCanvas(m.frameTable(), &m.frameFx, width, height)
	c.Parse(0, 0, content, 0)
	rule := m.privacy.panes[m.privacyKey(w.ID)]
	var line strings.Builder
	var ends []int
	first := 0
	wraps := make([]bool, height)
	w.RLockIO()
	for i := 0; i+1 < height; i++ {
		wraps[i] = paneRowWraps(w, i)
	}
	w.RUnlockIO()
	for y := 0; y < height; y++ {
		row := c.Row(y)
		for x := 0; x < width; {
			cell := row[x]
			switch {
			case cell.Flags&kcell.FlagCluster != 0:
				line.WriteString(c.Tab.ClusterOf(cell.Rune))
			case cell.Rune == 0:
				line.WriteByte(' ')
			default:
				line.WriteRune(rune(cell.Rune))
			}
			for range min(max(1, int(cell.Width)), width-x) {
				ends = append(ends, line.Len())
				x++
			}
		}
		if wraps[y] {
			continue
		}
		for _, re := range []*regexp.Regexp{defaultMasks, rule.match} {
			if re == nil {
				continue
			}
			pos := 0
			for _, span := range re.FindAllStringIndex(line.String(), -1) {
				if span[0] == span[1] {
					continue
				}
				for pos < len(ends) && ends[pos] <= span[0] {
					pos++
				}
				for pos < len(ends) {
					end := ends[pos]
					for pos < len(ends) && ends[pos] == end {
						c.Row(first + pos/width)[pos%width] = kcell.Cell{Rune: '█', Width: 1}
						pos++
					}
					if end >= span[1] {
						break
					}
				}
			}
		}
		first = y + 1
		line.Reset()
		ends = ends[:0]
	}
	rows := strings.Split(c.Render(), "\n")
	for i := range rows {
		rows[i] = navScreenLine(rows[i], width)
	}
	return strings.Join(rows, "\n")
}
