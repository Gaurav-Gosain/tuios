package app

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/release"
	kcell "tuios.dev/cell"
	"tuios.dev/cellstr"
	"tuios.dev/ui"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

const overlayKindUpgradeOffer = "upgradeoffer"

// DockUpgradeDot names the dock dot that stays after "Not now". A click on it
// opens the upgrade dialog again.
const DockUpgradeDot = "upgrade-dot"

const upgradeOfferWidth = 64

type offerKind int

const (
	offerNone offerKind = iota
	offerUpgrade
	offerFollow
)

type offerPhase int

const (
	offerClosed offerPhase = iota
	offerChecking
	offerAsk
	offerRunning
	offerFailed
)

type upgradeCheckResult struct {
	Checked     bool     `json:"checked"`
	Live        bool     `json:"live"`
	From        string   `json:"from"`
	To          string   `json:"to"`
	Binary      string   `json:"binary"`
	Reason      string   `json:"reason"`
	Blocked     []string `json:"blocked"`
	CloseExited []string `json:"close_exited"`
	Panes       int      `json:"panes"`
}

type upgradeRunResult struct {
	Action string `json:"action"`
	Reason string `json:"reason"`
	Error  string `json:"error"`
}

type upgradeOffer struct {
	kind                       offerKind
	daemon, client, to, binary string
	hidden                     bool
	ordered                    bool
	dot                        string
	dotKey                     upgradeDotKey

	phase    offerPhase
	gen      int
	asked    bool
	check    upgradeCheckResult
	err, fix string
	dlg      kit.Dialog
	steps    kit.Steps
	alert    kit.Alert
}

type (
	upgradeProbeMsg struct {
		client, daemon, binary, version string
		at                              time.Time
	}
	upgradeCheckMsg struct {
		gen   int
		check upgradeCheckResult
		err   error
	}
	upgradeRunMsg struct {
		gen int
		res upgradeRunResult
		err error
		out string
	}
)

// UpgradeOfferOpen reports whether the upgrade dialog is up.
func (m *OS) UpgradeOfferOpen() bool {
	return m.upgradeOffer.phase != offerClosed && !m.upgradeOffer.hidden
}

func (m *OS) upgradeOfferDot() bool {
	o := &m.upgradeOffer
	return m.restartLater && o.kind != offerNone && o.phase == offerClosed
}

func (m *OS) warnOnBuildMismatch() tea.Cmd {
	if m.DaemonClient == nil || !m.IsDaemonSession || m.restartLater {
		return nil
	}
	clientBuild, daemonBuild := m.DaemonClient.BuildMismatch()
	if clientBuild == "" {
		return nil
	}
	m.LogWarn("Build mismatch: client %s, daemon %s", clientBuild, daemonBuild)
	if !m.DaemonRestartAvailable() {
		if m.tookOver {
			return nil
		}
		m.ShowNotification(remoteMismatchText(m.daemonMachine(), daemonBuild, clientBuild), "warning", 2*m.Settings.NotificationDuration)
		return nil
	}
	at := time.Now()
	return func() tea.Msg {
		bin, v, _ := release.NewestInstalled()
		return upgradeProbeMsg{client: clientBuild, daemon: daemonBuild, binary: bin, version: v, at: at}
	}
}

func (m *OS) daemonMachine() string {
	if m.AttachedHost != "" {
		return m.AttachedHost
	}
	if m.RemoteClient {
		if h, err := os.Hostname(); err == nil {
			return h
		}
	}
	return ""
}

func remoteMismatchText(machine, daemon, client string) string {
	if machine == "" {
		return "Run 'tuios daemon upgrade' where the daemon runs. It runs " + daemon + ", and this window runs " + client + "."
	}
	return "Run 'tuios daemon upgrade' on " + machine + ". The daemon there runs " + daemon + ", and this window runs " + client + "."
}

func cutLeft(s string, w int) string {
	if ui.Width(s) <= w {
		return s
	}
	r := []rune(s)
	keep := max(w-1, 0)
	if keep >= len(r) {
		return s
	}
	return "…" + string(r[len(r)-keep:])
}

func pickOffer(daemon, installed string) (kind offerKind, ordered bool) {
	if installed == "" {
		return offerNone, false
	}
	if installed == daemon {
		return offerFollow, false
	}
	if newer, ok := release.Newer(daemon, installed); ok {
		if newer {
			return offerUpgrade, true
		}
		return offerNone, true
	}
	return offerUpgrade, false
}

const (
	upgradeSkipLabel   = "Skip this version"
	upgradeNotNowLabel = "Not now"
)

func (m *OS) handleUpgradeProbe(msg upgradeProbeMsg) {
	if m.DaemonClient == nil || m.restartLater {
		return
	}
	if c, d := m.DaemonClient.BuildMismatch(); c != msg.client || d != msg.daemon {
		return
	}
	kind, ordered := pickOffer(msg.daemon, msg.version)
	if kind == offerFollow {
		_, ordered = release.Newer(msg.client, msg.daemon)
		if !m.followUpgrades {
			kind = offerNone
		}
	}
	if kind != offerNone && msg.version != "" && msg.version == m.upgradeSkipped {
		m.upgradeOffer = upgradeOffer{gen: m.upgradeOffer.gen + 1}
		m.restartLater = true
		return
	}
	before := m.lastNotificationID()
	defer m.sinkNotification(before, msg.at)
	o := &m.upgradeOffer
	*o = upgradeOffer{kind: kind, daemon: msg.daemon, client: msg.client, to: msg.version, binary: msg.binary, ordered: ordered, gen: o.gen + 1}
	how := func(what string) string {
		if key := contextMenuHint(m.KeybindRegistry, "prefix_jump_notif", &m.Settings, m.Mode); key != "" {
			return key + " " + what + "."
		}
		return "Click it to " + what + "."
	}
	switch kind {
	case offerUpgrade:
		age := "another version"
		if ordered {
			age = "an older version"
		}
		m.ShowNotificationFrom("The daemon runs "+age+", "+msg.daemon+". "+how("upgrade it to "+msg.version), "warning", 0, NotifTarget{DaemonUpgrade: true})
	case offerFollow:
		age := "another version"
		if ordered {
			age = "a newer version"
		}
		m.ShowNotificationFrom("The daemon runs "+age+", "+msg.daemon+". "+how("restart this window on it"), "warning", 0, NotifTarget{DaemonUpgrade: true})
	default:
		text := "The daemon runs " + msg.daemon + ". Nothing to upgrade. This window runs " + msg.client + ", and no newer tuios is installed here."
		if !m.followUpgrades {
			text = "The daemon runs " + msg.daemon + ". Start tuios again to use it. This window runs " + msg.client + "."
		}
		m.ShowNotification(text, "info", 2*m.Settings.NotificationDuration)
		return
	}
	if n := len(m.Notifications); n > 0 && isRestartNotice(m.Notifications[n-1].Target) {
		m.Notifications[n-1].Sticky = true
	}
}

// OpenUpgradeOffer opens the dialog for the offer the version toast made.
func (m *OS) OpenUpgradeOffer() {
	o := &m.upgradeOffer
	if o.phase == offerRunning {
		o.hidden = false
		return
	}
	if o.kind == offerNone {
		return
	}
	m.clearRestartNotice()
	o.gen++
	o.asked, o.err, o.fix = false, "", ""
	o.check = upgradeCheckResult{}
	o.dlg = kit.Dialog{}
	o.dlg.Open(time.Now())
	if o.kind == offerUpgrade {
		o.phase = offerChecking
		return
	}
	o.phase = offerAsk
	o.dlg.Focus = len(m.upgradeOfferButtons()) - 1
}

func (m *OS) upgradeOfferCmd() tea.Cmd {
	o := &m.upgradeOffer
	if o.phase != offerChecking || o.asked {
		return nil
	}
	o.asked = true
	gen, bin := o.gen, o.binary
	return func() tea.Msg {
		//tuios:allow-exec the newest tuios installed here, run to say what a live upgrade to it would do
		out, err := exec.Command(bin, "daemon", "upgrade", "--check", "--json", "--binary", bin).Output()
		var c upgradeCheckResult
		line := lastNonEmptyLine(string(out))
		if jerr := jsonx.Unmarshal([]byte(line), &c); jerr != nil {
			if err == nil {
				err = jerr
			}
			return upgradeCheckMsg{gen: gen, err: err}
		}
		return upgradeCheckMsg{gen: gen, check: c}
	}
}

func (m *OS) handleUpgradeMsg(msg tea.Msg) tea.Cmd {
	o := &m.upgradeOffer
	switch msg := msg.(type) {
	case upgradeProbeMsg:
		m.handleUpgradeProbe(msg)
	case upgradeCheckMsg:
		if msg.gen != o.gen || o.phase != offerChecking {
			return nil
		}
		if msg.err != nil {
			m.failUpgrade("tuios could not check the upgrade: "+plainOneLine(msg.err.Error())+".",
				"Run 'tuios daemon upgrade --check' in a shell to see why.")
			return nil
		}
		o.check = msg.check
		o.phase = offerAsk
		o.dlg.Focus = len(m.upgradeOfferButtons()) - 1
	case upgradeRunMsg:
		if msg.gen != o.gen || o.phase != offerRunning {
			return nil
		}
		if msg.err == nil {
			return nil
		}
		why := cmp.Or(msg.res.Error, msg.res.Reason, lastNonEmptyLine(msg.out), msg.err.Error())
		m.failUpgrade("The daemon was not upgraded: "+strings.TrimSuffix(plainOneLine(why), ".")+".",
			"Every pane still runs. You can restart the daemon instead. A restart stops every program in every pane.")
	}
	return nil
}

func (m *OS) failUpgrade(what, fix string) {
	o := &m.upgradeOffer
	o.phase, o.err, o.fix, o.hidden = offerFailed, what, fix, false
	o.dlg.Focus = 1
	m.LogError("Daemon upgrade: %s %s", what, fix)
}

func (m *OS) upgradeOfferButtons() []kit.DialogButton {
	o := &m.upgradeOffer
	switch o.phase {
	case offerChecking:
		return []kit.DialogButton{{Label: upgradeNotNowLabel, Kind: kit.Secondary}}
	case offerAsk:
		primary := "Upgrade"
		switch {
		case o.kind == offerFollow:
			primary = "Restart window"
		case !o.check.Live:
			primary = "Restart daemon"
		}
		btns := make([]kit.DialogButton, 0, 3)
		if o.to != "" {
			btns = append(btns, kit.DialogButton{Label: upgradeSkipLabel, Kind: kit.Ghost})
		}
		return append(btns, kit.DialogButton{Label: upgradeNotNowLabel, Kind: kit.Secondary}, kit.DialogButton{Label: primary, Kind: kit.Primary})
	case offerRunning:
		return []kit.DialogButton{{Label: "Hide", Kind: kit.Secondary}}
	case offerFailed:
		return []kit.DialogButton{{Label: "Close", Kind: kit.Secondary}, {Label: "Restart daemon", Kind: kit.Primary}}
	}
	return nil
}

// UpgradeOfferKey handles a key while the dialog is open.
func (m *OS) UpgradeOfferKey(key string) tea.Cmd {
	o := &m.upgradeOffer
	o.dlg.Actions = m.upgradeOfferButtons()
	if len(o.dlg.Actions) == 0 {
		return nil
	}
	o.dlg.Focus = min(max(o.dlg.Focus, 0), len(o.dlg.Actions)-1)
	switch act := o.dlg.Update(ui.Key(key)); act.Kind {
	case ui.Activate:
		return m.UpgradeOfferActivate(act.Index)
	case ui.Dismiss:
		m.CloseUpgradeOffer()
	}
	return nil
}

// UpgradeOfferActivate runs button idx of the dialog.
func (m *OS) UpgradeOfferActivate(idx int) tea.Cmd {
	o := &m.upgradeOffer
	btns := m.upgradeOfferButtons()
	if idx < 0 || idx >= len(btns) {
		return nil
	}
	if idx == 0 && btns[idx].Kind == kit.Secondary {
		m.CloseUpgradeOffer()
		return nil
	}
	switch btns[idx].Label {
	case upgradeNotNowLabel:
		m.upgradeNotNow()
	case upgradeSkipLabel:
		m.skipUpgradeVersion()
	case "Upgrade":
		return m.startUpgrade()
	case "Restart window":
		return m.catchUpCmd(followTarget{binary: o.binary, version: o.daemon})
	case "Restart daemon":
		o.phase = offerClosed
		m.OpenDaemonRestart()
	}
	return nil
}

// CloseUpgradeOffer closes the dialog as "Not now" does. While the upgrade
// runs it only hides the dialog.
func (m *OS) CloseUpgradeOffer() {
	if m.upgradeOffer.phase == offerRunning {
		m.upgradeOffer.hidden = true
		return
	}
	if m.upgradeOffer.phase == offerFailed {
		m.upgradeOffer.phase = offerClosed
		m.upgradeOffer.kind = offerNone
		return
	}
	m.upgradeNotNow()
}

func (m *OS) upgradeNotNow() {
	m.upgradeOffer.phase = offerClosed
	m.upgradeOffer.gen++
	m.restartLater = true
}

func (m *OS) skipUpgradeVersion() {
	v := m.upgradeOffer.to
	m.upgradeOffer = upgradeOffer{gen: m.upgradeOffer.gen + 1}
	m.restartLater = true
	if v == "" {
		return
	}
	m.upgradeSkipped = v
	m.saveSidebarState()
	m.ShowNotification("tuios does not offer "+v+" again. A newer version shows the offer again.", "info", m.Settings.NotificationDuration)
}

func (m *OS) startUpgrade() tea.Cmd {
	o := &m.upgradeOffer
	m.SyncStateToDaemon()
	o.phase = offerRunning
	gen, bin := o.gen, o.binary
	return func() tea.Msg {
		//tuios:allow-exec the newest tuios installed here, run to upgrade the daemon to itself
		out, err := exec.Command(bin, "daemon", "upgrade", "--json", "--binary", bin).Output()
		var res upgradeRunResult
		_ = jsonx.Unmarshal([]byte(lastNonEmptyLine(string(out))), &res)
		return upgradeRunMsg{gen: gen, res: res, err: err, out: string(out)}
	}
}

func (m *OS) upgradeOfferReattached() {
	m.upgradeOffer = upgradeOffer{gen: m.upgradeOffer.gen + 1}
	m.restartLater = false
}

func (m *OS) upgradeOfferText() (title, text string) {
	o := &m.upgradeOffer
	switch {
	case o.phase == offerFailed:
		return "The upgrade did not finish", o.err + " " + o.fix
	case o.phase == offerRunning:
		return "Upgrading the daemon", "The daemon moves to " + o.to + ". Every pane keeps running. This window attaches again by itself."
	case o.kind == offerFollow:
		return "Restart this window?", "The daemon runs " + o.daemon + ". This window runs " + o.client +
			". Restart this window on " + o.daemon + ". It opens again in this terminal, and every pane keeps running."
	case o.phase == offerChecking:
		return "Upgrade the daemon?", "Checking what the upgrade moves..."
	case !o.check.Live:
		return "Upgrade the daemon?", "The daemon cannot move to " + o.to + " while it keeps these panes. Close them and try again. Or restart the daemon. A restart stops every program in every pane."
	}
	return "Upgrade the daemon?", "The daemon moves to " + o.to + " in place. Every pane keeps running."
}

type offerRow struct{ label, value string }

func (m *OS) upgradeOfferRows() []offerRow {
	o := &m.upgradeOffer
	if o.phase == offerRunning || o.phase == offerFailed {
		return nil
	}
	if o.kind == offerFollow {
		return []offerRow{{"This window", o.client}, {"Daemon", o.daemon}, {"Binary", o.binary}}
	}
	rows := []offerRow{{"From", o.daemon}, {"To", o.to}, {"Binary", o.binary}}
	if o.phase == offerAsk && o.check.Live {
		switch {
		case o.check.Checked:
			rows = append(rows, offerRow{"Panes", fmt.Sprintf("%d keep running", o.check.Panes)})
		default:
			rows = append(rows, offerRow{"Panes", "Not listed. If one cannot move, nothing changes."})
		}
	}
	return rows
}

func (m *OS) upgradeOfferList() (title string, items []string) {
	o := &m.upgradeOffer
	if o.phase != offerAsk || o.kind != offerUpgrade {
		return "", nil
	}
	if !o.check.Live {
		if len(o.check.Blocked) > 0 {
			n := len(o.check.Blocked)
			return fmt.Sprintf("%d %s on another machine", n, plural.Word(n, "pane runs", "panes run")), o.check.Blocked
		}
		return "The daemon cannot be upgraded now", []string{capitalFix(strings.TrimSuffix(o.check.Reason, "."))}
	}
	if n := len(o.check.CloseExited); n > 0 {
		return fmt.Sprintf("The upgrade closes %d exited %s on other machines", n, plural.Word(n, "pane", "panes")), o.check.CloseExited
	}
	return "", nil
}

const offerListMax = 6

func (m *OS) renderUpgradeOffer() (string, overlay.Geometry, []overlayRowHit) {
	o := &m.upgradeOffer
	pal := m.dialogUI(overlayKindUpgradeOffer)
	w := max(min(upgradeOfferWidth, m.modalRoomWidth()-4), 30)
	inner := w - 6
	title, text := m.upgradeOfferText()
	rows := m.upgradeOfferRows()
	listTitle, list := m.upgradeOfferList()
	if len(list) > offerListMax {
		more := len(list) - offerListMax + 1
		list = append(append([]string{}, list[:offerListMax-1]...), fmt.Sprintf("and %d more", more))
	}
	labelW := 0
	for _, r := range rows {
		labelW = max(labelW, ui.Width(r.label))
	}
	bodyH := len(rows)
	o.alert = kit.Alert{Tone: ui.Warning, Title: listTitle, Body: strings.Join(list, "\n")}
	alertH := 0
	if listTitle != "" {
		alertH = o.alert.Height(inner)
		if bodyH > 0 {
			bodyH++
		}
		bodyH += alertH
	}
	stepsH := 0
	if o.phase == offerRunning {
		o.steps.Items = []string{"Check", "Hand over", "Attach again"}
		o.steps.At = 1
		if m.droppedByUpgrade() || m.ReconnectingToDaemon() {
			o.steps.At = 2
		}
		stepsH = o.steps.Height()
		bodyH += stepsH
	}

	o.dlg.Title, o.dlg.Text, o.dlg.Width = title, text, w
	o.dlg.Actions = m.upgradeOfferButtons()
	o.dlg.BodyH = bodyH
	o.dlg.Body = func(f *ui.Frame, r kcell.Rect) {
		y := r.Y
		muted, ink := f.Style(ui.TextMuted, 0), f.Style(ui.TextInk, 0)
		for _, row := range rows {
			f.Text(r.X, y, row.label, muted, labelW)
			vx := r.X + labelW + 2
			val := row.value
			if row.label == "Binary" {
				val = cutLeft(val, max(r.W-labelW-2, 1))
			}
			f.TextCut(vx, y, val, ink, max(r.W-labelW-2, 1))
			y++
		}
		if alertH > 0 {
			if len(rows) > 0 {
				y++
			}
			o.alert.Draw(f, kcell.Rect{X: r.X, Y: y, W: r.W, H: alertH})
			y += alertH
		}
		if stepsH > 0 {
			o.steps.Draw(f, kcell.Rect{X: r.X, Y: y, W: r.W, H: stepsH})
		}
	}
	if !o.dlg.IsOpen() {
		o.dlg.Open(time.Now())
	}
	nline := 0
	if text != "" {
		nline = min(len(cellstr.Wrap(text, inner, cellstr.WrapOptions{})), 8)
	}
	h := 1 + 1 + 1 + bodyH + 2 + 1
	if nline > 0 {
		h += nline + 1
	}
	if bodyH == 0 {
		h--
	}
	edge := 0
	if pal.Depth == chromekit.Depth16 {
		edge = 1
	}
	fw, fh := w+2*edge, h+2
	f := m.kit.begin(overlayKindUpgradeOffer, fw, fh, pal, !m.Settings.NerdFontsOff() && !m.Settings.UseASCIIOnly)
	o.dlg.Hosted = true
	o.dlg.Draw(f, kcell.Rect{X: edge - 2, W: w + 4, H: fh})

	r := o.dlg.Rect()
	var hits []overlayRowHit
	by, bx := r.Y+r.H-2, r.X+r.W-3
	for i := len(o.dlg.Actions) - 1; i >= 0; i-- {
		bw := kit.ButtonWidth(o.dlg.Actions[i].Label)
		bx -= bw
		if pal.Wait {
			kit.Button(f, bx, by, o.dlg.Actions[i].Label, kit.Secondary, token.Disabled)
		}
		hits = append(hits, overlayRowHit{Rect: overlay.Rect{X0: bx, Y0: by, X1: bx + bw, Y1: by + 1}, Idx: i, Focus: i == o.dlg.Focus})
		bx -= 2
	}
	content := m.kit.end(overlayKindUpgradeOffer)
	geo := overlay.Geometry{Width: fw, Height: fh, BodyX: r.X + 3, BodyY: 1, InnerWidth: inner,
		TitleBar: overlay.Rect{X0: r.X, Y0: r.Y, X1: r.X + r.W, Y1: r.Y + 2}}
	return content, geo, hits
}

const dockUpgradeDotWidth = 2

type upgradeDotKey struct {
	canvas, warn [4]uint32
	ascii        bool
}

func (m *OS) dockUpgradeDot() string {
	pal := m.overlayUI()
	key := upgradeDotKey{canvas: rgbaKey(pal.Canvas), warn: rgbaKey(pal.Warn), ascii: chromekit.UseASCII() || m.Settings.UseASCIIOnly}
	o := &m.upgradeOffer
	if o.dot != "" && o.dotKey == key {
		return o.dot
	}
	glyph := "●"
	if key.ascii {
		glyph = "*"
	}
	o.dot, o.dotKey = overlay.Style(pal.Canvas).Foreground(pal.Warn).Render(" "+glyph), key
	return o.dot
}
