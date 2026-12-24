package session

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/herdrplugin"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"tuios.dev/tml"
)

const (
	maxCellBytes   = 512
	maxNoticeRunes = 200
	pluginUIBurst  = 8
)

// PluginCell is one dock cell of a plugin.
type PluginCell struct {
	Plugin string `json:"plugin"`
	ID     string `json:"id"`
	Side   string `json:"side"`
	// Text is what the plugin set. It can have colors, so it stays raw here,
	// and the client cleans it with dockengine.Sanitize before it draws it.
	Text string `json:"text" wire:"raw"`
	// Action is the plugin's action a click runs, "" for none.
	Action string `json:"action,omitempty"`
	// Pane is a pane of the same plugin that a click on an attached
	// client opens, "" for none. The client opens it as the person, as the
	// palette does, so the plugin gets no way to open a pane itself.
	Pane string `json:"pane,omitempty"`
}

// PluginUIPayload is the body of MsgPluginUI: the whole list of cells, or,
// with Notice set, one message for the person.
type PluginUIPayload struct {
	Cells  []PluginCell `json:"cells,omitempty"`
	Notice string       `json:"notice,omitempty"`
	Level  string       `json:"level,omitempty"`
}

func (d *Daemon) pluginUICaller(cs *connState, verb string) (*herdrplugin.Plugin, *verbError) {
	pa := d.pluginAuthority(cs)
	if pa == nil || pa.plugin == "" {
		return nil, hintedVerbError(ErrVerbForbidden, verb+" is for a plugin's process, and this caller is not one", &VerbHint{
			Detail: "Run it from a command of a tuios plugin. Nothing was done.",
		})
	}
	e := herdrplugin.Find(d.plugins.entries(false), pa.plugin)
	if e == nil || e.Plugin == nil {
		return nil, hintedVerbError(ErrVerbForbidden, "the plugin "+echoName(pa.plugin)+" is not listed any more", &VerbHint{
			Detail: "Run tuios plugins list to see the plugins. Nothing was done.",
		})
	}
	return e.Plugin, nil
}

func (h *pluginHost) admitUI(id string) *verbError {
	h.mu.Lock()
	defer h.mu.Unlock()
	if time.Since(h.uiStart) > time.Second {
		h.uiCount, h.uiStart = nil, time.Now()
	}
	if h.uiCount[id] >= pluginUIBurst {
		return hintedVerbError(ErrVerbRateLimited, "a plugin changes what it shows at most 8 times a second", &VerbHint{
			Detail: "Set a cell when its value changes, not on a timer. Nothing was done.",
		})
	}
	if h.uiCount == nil {
		h.uiCount = map[string]int{}
	}
	h.uiCount[id]++
	return nil
}

func (d *Daemon) verbPluginCell(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		ID     string `json:"id"`
		Text   string `json:"text"`
		Action string `json:"action"`
		Pane   string `json:"pane"`
		Clear  bool   `json:"clear"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	plugin, verr := d.pluginUICaller(cs, "plugin-cell")
	if verr != nil {
		return nil, verr
	}
	i := slices.IndexFunc(plugin.Cells, func(c herdrplugin.Cell) bool { return c.ID == p.ID })
	if i < 0 {
		return nil, invalidParam("id", "the manifest of "+plugin.PluginID+" has no [[cell]] with the id "+echoName(p.ID))
	}
	switch {
	case p.Clear:
		p.Text, p.Action, p.Pane = "", "", ""
	case p.Text == "":
		return nil, invalidParam("text", "text is empty. To remove the cell, run tuios plugin-cell clear "+p.ID)
	case len(p.Text) > maxCellBytes || strings.ContainsAny(p.Text, "\r\n"):
		return nil, invalidParam("text", "text must be one line of at most 512 bytes")
	}
	if p.Action != "" && !slices.ContainsFunc(plugin.Actions, func(a herdrplugin.Action) bool { return a.ID == p.Action }) {
		return nil, invalidParam("action", "the manifest of "+plugin.PluginID+" has no action with the id "+echoName(p.Action))
	}
	if p.Action != "" && p.Pane != "" {
		return nil, invalidParam("pane", "a click runs an action or opens a pane, so set --action or --pane, not both")
	}
	if _, ok := plugin.Pane(p.Pane); p.Pane != "" && !ok {
		return nil, invalidParam("pane", "the manifest of "+plugin.PluginID+" has no pane with the id "+echoName(p.Pane))
	}
	cell := PluginCell{Plugin: plugin.PluginID, ID: p.ID, Side: plugin.Cells[i].Side, Text: p.Text, Action: p.Action, Pane: p.Pane}
	if d.plugins.setCell(cell) {
		d.pushCellsSoon(plugin.PluginID)
	}
	return map[string]any{"type": "plugin_cell", "id": p.ID}, nil
}

func (d *Daemon) pushCellsSoon(id string) {
	h := d.plugins
	if h.admitUI(id) == nil {
		d.pushPluginCells()
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cellPush != nil {
		return
	}
	wait := max(time.Second-time.Since(h.uiStart), 0)
	h.cellPush = time.AfterFunc(wait, func() {
		h.mu.Lock()
		h.cellPush = nil
		h.mu.Unlock()
		if d.ctx.Err() == nil {
			d.pushPluginCells()
		}
	})
}

func (d *Daemon) verbPluginNotify(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Text  string `json:"text"`
		Level string `json:"level"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	levels := []string{"info", "warning", "error"}
	level := cmp.Or(p.Level, "info")
	if !slices.Contains(levels, level) {
		return nil, invalidParam("level", "unknown level "+echoName(p.Level), levels...)
	}
	plugin, verr := d.pluginUICaller(cs, "plugin-notify")
	if verr != nil {
		return nil, verr
	}
	text := strings.Join(strings.Fields(tml.Sanitize(p.Text)), " ")
	if text == "" {
		return nil, invalidParam("text", "text is empty")
	}
	if r := []rune(text); len(r) > maxNoticeRunes {
		text = string(r[:maxNoticeRunes-1]) + "…"
	}
	if verr := d.plugins.admitUI(plugin.PluginID); verr != nil {
		return nil, verr
	}
	name := cmp.Or(herdrplugin.ShownName(plugin.Name), plugin.PluginID)
	d.broadcastPluginUI(&PluginUIPayload{Notice: name + ": " + text, Level: level})
	return map[string]any{"type": "plugin_notified"}, nil
}

func (h *pluginHost) setCell(cell PluginCell) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	old, had := h.cells[cell.Plugin][cell.ID]
	if cell.Text == "" {
		delete(h.cells[cell.Plugin], cell.ID)
		return had
	}
	if had && old == cell {
		return false
	}
	if h.cells == nil {
		h.cells = map[string]map[string]PluginCell{}
	}
	if h.cells[cell.Plugin] == nil {
		h.cells[cell.Plugin] = map[string]PluginCell{}
	}
	h.cells[cell.Plugin][cell.ID] = cell
	return true
}

func (h *pluginHost) dropCells(id string) {
	h.mu.Lock()
	n := len(h.cells[id])
	delete(h.cells, id)
	h.mu.Unlock()
	if n > 0 {
		h.d.pushPluginCells()
	}
}

func (h *pluginHost) cellList() []PluginCell {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []PluginCell
	for _, cells := range h.cells {
		for _, c := range cells {
			out = append(out, c)
		}
	}
	sortx.SortFunc(out, func(a, b PluginCell) int {
		return cmp.Or(cmp.Compare(a.Plugin, b.Plugin), cmp.Compare(a.ID, b.ID))
	})
	return out
}

func (d *Daemon) pushPluginCells() {
	d.plugins.pushMu.Lock()
	defer d.plugins.pushMu.Unlock()
	d.broadcastPluginUI(&PluginUIPayload{Cells: d.plugins.cellList()})
}

// PluginUIEvent is the body of the plugin-ui event: the plugins that wait
// for the person's approval and the dock cells, in full, or one notice.
type PluginUIEvent struct {
	Asks   []PluginApprovalAsk `json:"asks"`
	Cells  []PluginCell        `json:"cells"`
	Notice string              `json:"notice,omitempty"`
	Level  string              `json:"level,omitempty"`
}

func (d *Daemon) pluginUIEvent(notice, level string) streamEvent {
	d.pluginAsksMu.Lock()
	asks := slices.Clone(d.pluginAsks)
	d.pluginAsksMu.Unlock()
	if asks == nil {
		asks = []PluginApprovalAsk{}
	}
	cells := []PluginCell{}
	if d.plugins != nil {
		cells = append(cells, d.plugins.cellList()...)
	}
	return streamEvent{Type: EventPluginUI, PluginUI: &PluginUIEvent{Asks: asks, Cells: cells, Notice: notice, Level: level}}
}

func (d *Daemon) publishPluginUI(notice, level string) {
	if d.events != nil {
		d.events.publish(d.pluginUIEvent(notice, level))
	}
}

func (d *Daemon) broadcastPluginUI(p *PluginUIPayload) {
	d.publishPluginUI(p.Notice, p.Level)
	msg, err := NewMessage(MsgPluginUI, p)
	if err != nil {
		logPrintf("[PLUGINS] a cell could not be encoded: %v", err)
		return
	}
	d.clientsMu.RLock()
	defer d.clientsMu.RUnlock()
	for _, cs := range d.clients {
		if pluginAsksReader(cs) {
			d.queueBroadcast(cs, msg, "broadcastPluginUI")
		}
	}
}

func (d *Daemon) sendPluginCells(cs *connState) {
	if d.plugins == nil {
		return
	}
	cells := d.plugins.cellList()
	if len(cells) == 0 || !pluginAsksReader(cs) {
		return
	}
	if msg, err := NewMessage(MsgPluginUI, &PluginUIPayload{Cells: cells}); err == nil {
		d.queueBroadcast(cs, msg, "sendPluginCells")
	}
}
