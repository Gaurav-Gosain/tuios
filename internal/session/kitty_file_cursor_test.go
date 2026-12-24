package session

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTextGoesUnderAPictureFile prints a PNG by its path, and then a word. The
// command does not give the size of the picture. The daemon's screen, which a
// client gets when it attaches, has the word at the bottom of the picture, where
// the terminal that drew it has it.
func TestTextGoesUnderAPictureFile(t *testing.T) {
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 30, 300))); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	pic, out := filepath.Join(dir, "picture.png"), filepath.Join(dir, "out")
	if err := os.WriteFile(pic, data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	line := fmt.Sprintf("\x1b_Ga=T,f=100,t=f,q=2;%s\x1b\\WORD", base64.StdEncoding.EncodeToString([]byte(pic)))
	if err := os.WriteFile(out, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	d, sp := startTestDaemon(t)
	if _, err := d.manager.CreateSession("work", &SessionConfig{}, 80, 24); err != nil {
		t.Fatal(err)
	}
	c := dialVerb(t, sp)
	cmd, _ := json.Marshal([]string{"sh", "-c", "cat " + out + "; exec sleep 60"})
	result(t, c.call(t, fmt.Sprintf(`{"id":1,"verb":"new-window","params":{"session":"work","name":"art","command":%s}}`, cmd)))
	row := -1
	waitFor(t, "the word on the screen", func() bool {
		b, _ := json.Marshal(result(t, c.call(t, `{"id":2,"verb":"capture-pane","params":{"session":"work","window":"art","source":"visible"}}`)))
		before, _, ok := strings.Cut(string(b), "WORD")
		row = strings.Count(before, "\\n")
		return ok
	})
	if row < 5 {
		t.Errorf("the word is in row %d, inside the picture", row)
	}
}
