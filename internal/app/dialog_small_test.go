package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/herdrplugin"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func helperAsk() session.PluginApprovalAsk {
	return session.PluginApprovalAsk{
		ID: "dev.helper", Name: "Helper", Version: "1.0.0", Trust: "t", Source: "folder /home/me/helper",
		Report: []herdrplugin.ReportLine{{Label: "network", Text: "Not declared. Its programs can use the network."}},
		Runs:   []string{"startup  bin/helper one", "startup  bin/helper two"}, Grants: []string{"read", "write", "admin"},
	}
}

func smallScreen(m *OS) string {
	m.MarkAllDirty()
	return ansi.Strip(string(m.composeView()))
}

// TestAPluginChangeCanBeReadInASmallWindow: the question that comes from a
// command shows its details, one page at a time, in a window of 40 by 12.
// After the last line, Down and Enter answer Yes.
func TestAPluginChangeCanBeReadInASmallWindow(t *testing.T) {
	for _, size := range [][2]int{{40, 12}, {36, 10}} {
		it := askItem("1", "crew", "w-1", "No", "Yes")
		it.Plugin = &session.PluginTrustAsk{Change: "install", PluginApprovalAsk: helperAsk()}
		m := newNarrowOS(t, size[0], size[1])
		m.SetInboxVerbCaller(func(string, map[string]any, time.Duration) (json.RawMessage, error) {
			return json.RawMessage(`{"applied":true}`), nil
		}, func() string { return "nonce" })
		m.upgradeConfirm = upgradeConfirmState{open: &it}
		first, seen := smallScreen(m), ""
		for range 60 {
			seen += squashedDialog(smallScreen(m))
			if m.upgradeConfirm.selected == 1 {
				break
			}
			m.UpgradeConfirmKey("down")
		}
		if m.upgradeConfirm.selected != 1 {
			t.Errorf("%v: Down never reached Yes\n%s", size, first)
			continue
		}
		for _, want := range []string{"bin/helperone", "bin/helpertwo", "/home/me/helper", "Admin:"} {
			if !strings.Contains(seen, want) {
				t.Errorf("%v: %q was never on the screen\n%s", size, want, first)
			}
		}
		if text := smallScreen(m); !strings.Contains(text, " No ") || !strings.Contains(text, "Yes") {
			t.Errorf("%v: the answers are not on the screen\n%s", size, text)
		}
	}
}

// TestPluginApprovalKeepsItsFieldInASmallWindow: the field where the person
// types the word is on the screen at each height. The details give way.
func TestPluginApprovalKeepsItsFieldInASmallWindow(t *testing.T) {
	for _, size := range [][2]int{{40, 12}, {40, 10}, {40, 9}, {32, 12}, {40, 8}} {
		for _, key := range []string{"", "up"} {
			m := newNarrowOS(t, size[0], size[1])
			ask := helperAsk()
			m.pluginApproval.open, m.pluginApproval.selected = &ask, pluginRowLater
			m.pluginApproval.typed = "adm"
			if key != "" {
				m.PluginApprovalKey(key, "")
				m.PluginApprovalKey("enter", "")
			}
			text := smallScreen(m)
			for _, want := range append([]string{"adm"}, pluginApprovalRows...) {
				if !strings.Contains(text, want) {
					t.Errorf("%v %s: no %q on the screen\n%s", size, key, want, text)
				}
			}
			if key != "" && size[1] > 8 && !strings.Contains(strings.Join(strings.Fields(strings.NewReplacer("│", " ", "┃", " ").Replace(text)), " "), m.pluginApproval.err) {
				t.Errorf("%v: the whole of %q is not on the screen\n%s", size, m.pluginApproval.err, text)
			}
		}
	}
}

// TestPluginApprovalNamesTheKeyThatShowsMore: while lines are out of sight,
// the dialog names Page Down at each width.
func TestPluginApprovalNamesTheKeyThatShowsMore(t *testing.T) {
	for _, width := range []int{60, 40, 36, 32} {
		m := newNarrowOS(t, width, 12)
		ask := helperAsk()
		m.pluginApproval.open, m.pluginApproval.selected = &ask, pluginRowLater
		text := smallScreen(m)
		if !strings.Contains(text, "pgdn more") || !strings.Contains(text, "esc ") {
			t.Errorf("%s: the hints do not name Page Down and Escape\n%s", fmt.Sprint(width), text)
		}
	}
}

func TestNarrowDockWarning(t *testing.T) {
	for _, message := range []string{"Folder is full", "The file already exists. Choose another name."} {
		m := newNarrowOS(t, 40, 12)
		m.ShowNotification(message, "warning", m.Settings.NotificationDuration)
		screen := smallScreen(m)
		if message == "Folder is full" {
			if !strings.Contains(screen, message) {
				t.Errorf("short warning was cut\n%s", screen)
			}
			continue
		}
		if !strings.Contains(screen, "more") {
			t.Errorf("no hint for the rest of the warning\n%s", screen)
		}
		m.clickVisibleNotification()
		if !strings.Contains(squashedDialog(smallScreen(m)), strings.ReplaceAll(message, " ", "")) {
			t.Error("the full warning did not open")
		}
	}
}
