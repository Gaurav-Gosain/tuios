package tuie2e

import (
	"os"
	"path/filepath"
	"testing"

	"tuios.dev/shot"
)

// bubbleDropLogo is the art the splash-shot test draws: a 65-column,
// 12-row logo that fits the e2e screens.
const bubbleDropLogo = ` ▄▄▄▄▄▄▄▄▄▄▄▄                  ▄▄▄▄                    ▄▄▄▄▄▄▄▄
█▀          ▀█  ▄▄▄▄    ▄▄▄▄  █▀  ▀█     ▄▄▄▄▄▄      ▄█▀      ▀█▄
█  ▀▀▀▀▀▀    █ █▀  ▀█  █▀  ▀█ █▄  ▄█   ▄█▀    ▀█▄   █▀  ▄▀▀▀    █
█▄          ▄█ █ ▌  █  █ ▌  █  ▀▀▀▀   █▀  ▀▀     █  █      ▄▄▄▄█▀
 ▀▀▀█    █▀▀▀  █ ▌  █  █ ▌  █ ▄████▄ █▀  ▄ ▄▄    ▀█ █▄        ▀█▄
    █ ▌  █     █    █  █    █ █ ▌  █ █  ▀ █▀▀█    █  ▀█▄▄▄      █
    █ ▌  █     █    ▀██▀    █ █ ▌  █ █░░░░█  █░░░░█   ▄▄▄▄▀░░░░░█
    █░░░░█     █░░░░░░░░░░░░█ █░░░░█ █░░░░▀██▀░░░░█ ▄█▀░░░░░░░░▄█
    █▒▒▒▒█     █▒▒▒▒▒▒▒▒▒▒▒▒█ █▒▒▒▒█ █▄▒▒▒▒▒▒▒▒▒▒▄█ █▒▒▒▒▒▒▒▒▒▄█
    █▄▓▓▄█     ▀█▓▓▓▓▓▓▓▓▓▓█▀ █▄▓▓▄█  █▄▓▓▓▓▓▓▓▓▄█  ▀█▄▄▓▓▓▄▄█▀
     ▀▀▀▀       ▀█▄▄▓▓▓▓▄▄█▀   ▀▀▀▀    ▀█▄▄▓▓▄▄█▀     ▀▀▀▀▀▀▀
                  ▀▀▀▀▀▀▀▀               ▀▀▀▀▀▀`

// TestSplashBubbleDropLogoShot captures the splash with a custom
// welcome_logo as a PNG, for the feature request. It is a hand-run tool, not
// a gate: run it with TUIOS_E2E=1 and look at the PNG.
func TestSplashBubbleDropLogoShot(t *testing.T) {
	base := t.TempDir()
	cfgDir := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := "[appearance]\nwelcome_logo = '''" + bubbleDropLogo + "'''\n"
	if err := os.WriteFile(filepath.Join(cfgDir, "config.toml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}

	term := startIn(t, base, startOpts{})
	if err := term.WaitForText("▓▓▄▄", bootTimeout); err != nil {
		t.Fatalf("the splash never drew the custom logo: %v\n%s", err, term.Snapshot())
	}
	windowManagementMode(t, term)
	dir := os.Getenv("TUIOS_E2E_FRAMES")
	if dir == "" {
		dir = "/tmp"
	}
	savePNG(t, term.Screen(), shot.XTermPalette(), dir, "welcome-bubble-drop-logo")
}
