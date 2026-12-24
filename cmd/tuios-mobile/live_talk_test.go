//go:build mygo0

package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

// TestLiveConversationPictures joins a pane to a Claude Code conversation in
// which the person sent a picture and the Read tool gave back another. The
// tablet shows both.
func TestLiveConversationPictures(t *testing.T) {
	l := startLive(t, 820, 1180)
	window := l.newPane("painter", 0)
	other := image.NewRGBA(image.Rect(0, 0, 300, 120))
	purple := color.RGBA{190, 0, 230, 255}
	draw.Draw(other, other.Bounds(), image.NewUniform(purple), image.Point{}, draw.Src)
	var tool bytes.Buffer
	if err := png.Encode(&tool, other); err != nil {
		t.Fatal(err)
	}
	block := func(data []byte) map[string]any {
		return map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/png", "data": base64.StdEncoding.EncodeToString(data)}}
	}
	text := func(s string) map[string]any { return map[string]any{"type": "text", "text": s} }
	var file bytes.Buffer
	for i, m := range []map[string]any{
		{"role": "user", "content": []any{text("Make it look like this."), block(livePNG(t))}},
		{"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": "t1", "name": "Read", "input": map[string]any{"file_path": "/work/now.png"}}}},
		{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "t1", "content": []any{block(tool.Bytes())}}}},
		{"role": "assistant", "content": []any{text("Both pictures match now.")}},
	} {
		line, err := json.Marshal(map[string]any{"type": m["role"], "message": m, "uuid": string(rune('a' + i)), "timestamp": "2026-12-24T10:00:01Z"})
		if err != nil {
			t.Fatal(err)
		}
		file.Write(append(line, '\n'))
	}
	path := filepath.Join(l.base, "home", ".claude", "projects", "demo", "7c1d2e3f.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, file.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{"hook_event_name": "SessionStart", "session_id": "7c1d2e3f", "transcript_path": path, "source": "startup"})
	hook := exec.Command(os.Getenv("TUIOS_BIN"), "agent-hook", "claude-code", "--session", liveSession, "--window", window)
	hook.Env, hook.Stdin = l.env, strings.NewReader(string(payload))
	if out, err := hook.CombinedOutput(); err != nil {
		t.Fatalf("agent-hook: %v: %s", err, out)
	}
	l.app.SetTab(phone.TabAgents)
	name := ""
	l.until("the agent is listed", func() bool {
		for _, s := range l.tt.Texts() {
			if strings.HasPrefix(s, "painter") {
				name = s
			}
		}
		return name != ""
	})
	if err := l.tt.Click(name); err != nil {
		t.Fatal(err)
	}
	shows := func() bool {
		img, n := l.tt.Image(), 0
		for y := range img.Bounds().Dy() {
			for x := range img.Bounds().Dx() {
				if img.RGBAAt(x, y) == purple {
					n++
				}
			}
		}
		return n > 10000 && l.picture().whole()
	}
	ok := l.within(10*time.Second, shows)
	l.shot("talk")
	if !ok {
		t.Errorf("the pictures are not on the screen: %+v, %q", l.picture(), l.tt.Texts())
	}
}
